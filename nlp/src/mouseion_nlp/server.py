"""Parent gRPC service for the Stanza analyzer.

The parent loads no models. Before listening it checks each configured language
in a short-lived model process, then keeps at most one model process for the
language being analysed and stops it after an idle limit. It imports neither
Stanza, PyTorch nor transformers.
"""

from __future__ import annotations

import contextlib
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
from collections.abc import Sequence
from concurrent import futures
from dataclasses import dataclass, field
from typing import NoReturn

import grpc
from mouseion.v1 import normalized_corpus_pb2, normalized_corpus_pb2_grpc

from .languages import LanguageDescriptor, configured_languages

MODEL_PROCESS_START_TIMEOUT_SECONDS = 300.0
MODEL_PROCESS_EXIT_WAIT_SECONDS = 5.0
_CHANNEL_POLL_SECONDS = 0.05
_IDLE_LIMIT_SETTING = "MOUSEION_NLP_IDLE_SECONDS"
_DEFAULT_IDLE_LIMIT_SECONDS = 300


def parse_idle_seconds(value: str | None) -> int:
    """Parse MOUSEION_NLP_IDLE_SECONDS; unset means 300 seconds."""
    if value is None:
        return _DEFAULT_IDLE_LIMIT_SECONDS
    stripped = value.strip()
    if re.fullmatch(r"[0-9]+", stripped) and int(stripped) > 0:
        return int(stripped)
    raise ValueError(f"{_IDLE_LIMIT_SETTING} must be a positive whole number, got {value!r}")


def _log_model_process(language: str, pid: int, *, reason: str | None = None) -> None:
    """Write the one start or stop line for a model process to stderr."""
    if reason is None:
        line = f"model process started for language '{language}' (pid {pid})"
    else:
        line = f"model process stopped for language '{language}' (pid {pid}): {reason}"
    print(line, file=sys.stderr, flush=True)


class ModelProcessError(RuntimeError):
    """A model process failed to start, load, or serve an analysis."""


class _AnalysisCancelledError(Exception):
    """The caller cancelled the analysis before it was forwarded."""


class _ShutdownRequestedError(Exception):
    """A shutdown signal interrupted the work in progress."""


@dataclass
class _AnalysisCall:
    """State shared between an Analyze handler and its cancellation callback."""

    lock: threading.Lock = field(default_factory=threading.Lock)
    completed: bool = False
    cancelled: bool = False
    process: _ModelProcess | None = None


@dataclass
class _ModelProcess:
    language: str
    popen: subprocess.Popen[bytes]
    channel: grpc.Channel
    stub: normalized_corpus_pb2_grpc.AnalyzerServiceStub
    socket_path: str
    stop_reason: str | None = None
    stop_lock: threading.Lock = field(default_factory=threading.Lock)

    @property
    def pid(self) -> int:
        return self.popen.pid


class _ParentAnalyzerServicer(normalized_corpus_pb2_grpc.AnalyzerServiceServicer):
    """Expose the parent's capability snapshot and serialized Analyze calls."""

    def __init__(self, parent: NlpServer) -> None:
        self._parent = parent

    def GetCapabilities(  # noqa: N802
        self,
        request: normalized_corpus_pb2.GetCapabilitiesRequest,  # noqa: ARG002
        context: grpc.ServicerContext,  # noqa: ARG002
    ) -> normalized_corpus_pb2.GetCapabilitiesResponse:
        return self._parent.capabilities()

    def Analyze(  # noqa: N802
        self,
        request: normalized_corpus_pb2.AnalyzeRequest,
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        return self._parent.analyze(request, context)


class NlpServer:
    """Small parent serving AnalyzerService while delegating models to one child."""

    def __init__(
        self,
        model_process_command: Sequence[str] | None = None,
        *,
        idle_limit_seconds: float | None = None,
    ) -> None:
        if idle_limit_seconds is None:
            idle_limit_seconds = parse_idle_seconds(os.environ.get(_IDLE_LIMIT_SETTING))
        self._idle_limit_seconds = float(idle_limit_seconds)
        self._command = (
            tuple(model_process_command)
            if model_process_command is not None
            else (sys.executable, "-m", "mouseion_nlp.model_process")
        )
        self._descriptors = configured_languages()
        self._configured_codes = {descriptor.language for descriptor in self._descriptors}
        self._analyze_lock = threading.Lock()
        self._process: _ModelProcess | None = None
        self._server: grpc.Server | None = None
        self._temp_dir: str | None = None
        self._socket_counter = 0
        self._stopped = False
        self._shutdown_event = threading.Event()
        self._last_analyze_end: float | None = None
        self._idle_stop_event = threading.Event()
        self._idle_wakeup = threading.Event()
        self._idle_thread: threading.Thread | None = None

    def start(self, address: str | None = None) -> int:
        """Check every language, then bind, listen and return the bound port."""
        bind_address = address or os.environ.get("MOUSEION_NLP_ADDR", "[::]:50051")
        self._temp_dir = tempfile.mkdtemp(prefix="mouseion-nlp-")
        try:
            self._run_startup_check()
            server = grpc.server(futures.ThreadPoolExecutor())
            normalized_corpus_pb2_grpc.add_AnalyzerServiceServicer_to_server(
                _ParentAnalyzerServicer(self), server
            )
            port = server.add_insecure_port(bind_address)
            if port == 0:
                raise RuntimeError(f"could not bind NLP gRPC server to {bind_address}")
            server.start()
            self._server = server
            self._idle_thread = threading.Thread(
                target=self._watch_idle,
                name="nlp-idle-watch",
                daemon=True,
            )
            self._idle_thread.start()
            display_address = bind_address
            if display_address.endswith(":0"):
                display_address = f"{bind_address[:-1]}{port}"
            print(f"mouseion NLP gRPC server listening on {display_address}", flush=True)
        except BaseException:
            self.stop()
            raise
        return port

    def stop(self) -> None:
        """Stop accepting calls, stop the model process and remove temporary files."""
        if self._stopped:
            return
        self._stopped = True
        self._shutdown_event.set()
        self._idle_stop_event.set()
        self._idle_wakeup.set()
        if self._server is not None:
            self._server.stop(grace=0)
        if self._process is not None:
            self._stop_process(self._process, "shutdown")
        watcher = self._idle_thread
        if watcher is not None and watcher is not threading.current_thread():
            watcher.join(timeout=1.0)
        if self._temp_dir is not None:
            shutil.rmtree(self._temp_dir, ignore_errors=True)
            self._temp_dir = None

    def wait_for_termination(self) -> None:
        """Block until the gRPC server stops or a shutdown signal is recorded."""
        server = self._server
        if server is None:
            return
        while not self._shutdown_event.is_set() and not self._stopped:
            if not server.wait_for_termination(timeout=0.1):
                return

    def _request_shutdown(self) -> None:
        """Record a signal's shutdown request; the main thread does the work."""
        self._shutdown_event.set()

    def capabilities(self) -> normalized_corpus_pb2.GetCapabilitiesResponse:
        """Answer from the startup check's snapshot without taking the analyze turn."""
        return normalized_corpus_pb2.GetCapabilitiesResponse(
            languages=[
                normalized_corpus_pb2.LanguageCapability(
                    language=descriptor.language,
                    display_name=descriptor.display_name,
                    model_version=descriptor.model_version,
                    supported_features=list(descriptor.supported_features),
                    ready=descriptor.ready,
                    normalization_profile=descriptor.normalization_profile,
                    normalization_version=descriptor.normalization_version,
                    native_tag_scheme=descriptor.native_tag_scheme,
                )
                for descriptor in self._descriptors
            ]
        )

    def analyze(
        self,
        request: normalized_corpus_pb2.AnalyzeRequest,
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        language = request.language.strip().lower()
        if language not in self._configured_codes:
            context.abort(
                grpc.StatusCode.FAILED_PRECONDITION,
                f"language '{language}' is not configured",
            )
            raise RuntimeError("context.abort returned")
        with self._analyze_lock:
            try:
                if not context.is_active():
                    self._abort_cancelled(context)
                call = self._begin_call(context)
                try:
                    process = self._ensure_process(language, call)
                except _AnalysisCancelledError:
                    self._complete_call(call)
                    self._abort_cancelled(context)
                except _ShutdownRequestedError:
                    self._complete_call(call)
                    context.abort(grpc.StatusCode.UNAVAILABLE, "server is shutting down")
                    raise RuntimeError("context.abort returned") from None
                except ModelProcessError as error:
                    if self._complete_call(call) or not context.is_active():
                        self._abort_cancelled(context)
                    context.abort(grpc.StatusCode.INTERNAL, f"analysis failed: {error}")
                    raise RuntimeError("context.abort returned") from error
                if self._call_cancelled(call) or not context.is_active():
                    self._stop_process(process, "cancelled")
                    self._complete_call(call)
                    self._abort_cancelled(context)
                forwarded = normalized_corpus_pb2.AnalyzeRequest()
                forwarded.CopyFrom(request)
                forwarded.language = language
                return self._forward_analysis(process, forwarded, call, context)
            finally:
                self._last_analyze_end = time.monotonic()
                self._idle_wakeup.set()

    def _idle_wait_timeout(self) -> float | None:
        process = self._process
        last_use = self._last_analyze_end
        if process is None or last_use is None:
            return None
        return max(last_use + self._idle_limit_seconds - time.monotonic(), 0.0)

    def _stop_if_idle(self) -> None:
        if self._idle_stop_event.is_set():
            return
        with self._analyze_lock:
            if self._idle_stop_event.is_set():
                return
            process = self._process
            if process is None:
                return
            if process.popen.poll() is not None:
                self._stop_process(process, None)
                return
            last_use = self._last_analyze_end
            if last_use is not None and time.monotonic() - last_use >= self._idle_limit_seconds:
                self._stop_process(process, "idle")

    def _watch_idle(self) -> None:
        while not self._idle_stop_event.is_set():
            timeout = self._idle_wait_timeout()
            if timeout is None:
                self._idle_wakeup.wait()
            else:
                self._idle_wakeup.wait(timeout=timeout)
            self._idle_wakeup.clear()
            self._stop_if_idle()

    def _begin_call(self, context: grpc.ServicerContext) -> _AnalysisCall:
        call = _AnalysisCall()
        context.add_callback(lambda: self._cancel_call(call))
        if call.cancelled or not context.is_active():
            self._complete_call(call)
            self._abort_cancelled(context)
        return call

    def _forward_analysis(
        self,
        process: _ModelProcess,
        forwarded: normalized_corpus_pb2.AnalyzeRequest,
        call: _AnalysisCall,
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        try:
            result = process.stub.Analyze(forwarded)
        except grpc.RpcError as error:
            cancelled = self._complete_call(call)
            self._handle_forwarded_error(process, error, cancelled, context)
        self._complete_call(call)
        return result

    def _handle_forwarded_error(
        self,
        process: _ModelProcess,
        error: grpc.RpcError,
        call_cancelled: bool,
        context: grpc.ServicerContext,
    ) -> NoReturn:
        if (
            not call_cancelled
            and error.code() == grpc.StatusCode.UNAVAILABLE
            and process.stop_reason is None
        ):
            if self._wait_for_exit(process, MODEL_PROCESS_EXIT_WAIT_SECONDS):
                returncode = process.popen.returncode
                self._stop_process(process, None)
                context.abort(
                    grpc.StatusCode.INTERNAL,
                    f"analysis failed: the model process for '{process.language}' "
                    f"exited with status {returncode}",
                )
                raise RuntimeError("context.abort returned") from error
            self._stop_process(process, "unavailable")
        context.abort(error.code(), error.details() or "")
        raise RuntimeError("context.abort returned") from error

    @staticmethod
    def _abort_cancelled(context: grpc.ServicerContext) -> NoReturn:
        context.abort(grpc.StatusCode.CANCELLED, "analysis cancelled")
        raise RuntimeError("context.abort returned")

    def _cancel_call(self, call: _AnalysisCall) -> None:
        with call.lock:
            if call.completed or call.cancelled:
                return
            call.cancelled = True
            process = call.process
        if process is not None:
            self._stop_process(process, "cancelled")

    @staticmethod
    def _complete_call(call: _AnalysisCall) -> bool:
        with call.lock:
            call.completed = True
            call.process = None
            return call.cancelled

    @staticmethod
    def _call_cancelled(call: _AnalysisCall) -> bool:
        with call.lock:
            return call.cancelled

    @staticmethod
    def _attach_process_to_call(call: _AnalysisCall | None, process: _ModelProcess) -> bool:
        if call is None:
            return True
        with call.lock:
            if call.cancelled or call.completed:
                return False
            call.process = process
            return True

    def _run_startup_check(self) -> None:
        for descriptor in self._descriptors:
            if self._shutdown_event.is_set():
                raise _ShutdownRequestedError
            language = descriptor.language
            try:
                process = self._start_process(language)
                response = process.stub.GetCapabilities(
                    normalized_corpus_pb2.GetCapabilitiesRequest()
                )
                capability = next(item for item in response.languages if item.language == language)
                self._apply_capability(descriptor, capability)
            except _ShutdownRequestedError:
                raise
            except Exception as error:  # noqa: BLE001 - one broken language must not hide the others
                print(
                    f"failed startup check for language '{language}': {error}",
                    file=sys.stderr,
                    flush=True,
                )
                self._mark_not_ready(descriptor)
            finally:
                if self._process is not None:
                    self._stop_process(self._process, "startup check")

    @staticmethod
    def _apply_capability(
        descriptor: LanguageDescriptor,
        capability: normalized_corpus_pb2.LanguageCapability,
    ) -> None:
        descriptor.model_version = capability.model_version
        descriptor.normalization_profile = capability.normalization_profile
        descriptor.normalization_version = capability.normalization_version
        descriptor.native_tag_scheme = capability.native_tag_scheme
        descriptor.ready = capability.ready

    @staticmethod
    def _mark_not_ready(descriptor: LanguageDescriptor) -> None:
        descriptor.model_version = ""
        descriptor.normalization_profile = ""
        descriptor.normalization_version = ""
        descriptor.native_tag_scheme = ""
        descriptor.ready = False

    def _next_socket_path(self) -> str:
        if self._temp_dir is None:
            raise RuntimeError("model process temp directory is not created")
        self._socket_counter += 1
        return os.path.join(self._temp_dir, f"{self._socket_counter}.sock")

    def _start_process(self, language: str, call: _AnalysisCall | None = None) -> _ModelProcess:
        if self._shutdown_event.is_set():
            raise _ShutdownRequestedError
        if call is not None and self._call_cancelled(call):
            raise _AnalysisCancelledError
        socket_path = self._next_socket_path()
        command = [*self._command, socket_path, language]
        try:
            popen = subprocess.Popen(command, stdin=subprocess.PIPE)  # noqa: S603
        except OSError as error:
            raise ModelProcessError(
                f"the model process for '{language}' could not start: {error}"
            ) from error
        _log_model_process(language, popen.pid)
        channel = grpc.insecure_channel(
            f"unix:{socket_path}",
            options=[
                ("grpc.max_receive_message_length", -1),
                ("grpc.max_send_message_length", -1),
            ],
        )
        process = _ModelProcess(
            language=language,
            popen=popen,
            channel=channel,
            stub=normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel),
            socket_path=socket_path,
        )
        self._process = process
        try:
            if not self._attach_process_to_call(call, process):
                self._stop_process(process, "cancelled")
                raise _AnalysisCancelledError
            self._wait_until_ready(process)
        except (ModelProcessError, _AnalysisCancelledError, _ShutdownRequestedError):
            raise
        except Exception as error:
            self._stop_process(process, "not ready")
            raise ModelProcessError(
                f"the model process for '{language}' could not start: {error}"
            ) from error
        return process

    def _wait_until_ready(self, process: _ModelProcess) -> None:
        ready = grpc.channel_ready_future(process.channel)
        start_limit = MODEL_PROCESS_START_TIMEOUT_SECONDS
        deadline = time.monotonic() + start_limit
        while True:
            if self._shutdown_event.is_set():
                self._stop_process(process, "shutdown")
                raise _ShutdownRequestedError
            returncode = process.popen.poll()
            if returncode is not None:
                self._stop_process(process, None)
                if process.stop_reason == "cancelled":
                    raise _AnalysisCancelledError
                raise ModelProcessError(
                    f"the model process for '{process.language}' could not load its models "
                    f"(exit status {returncode})"
                )
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                self._stop_process(process, "not ready")
                raise ModelProcessError(
                    f"the model process for '{process.language}' was not ready after "
                    f"{start_limit:g} seconds"
                )
            try:
                ready.result(timeout=min(_CHANNEL_POLL_SECONDS, remaining))
                return
            except grpc.FutureTimeoutError:
                continue

    @staticmethod
    def _wait_for_exit(process: _ModelProcess, timeout: float) -> bool:
        try:
            process.popen.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            return False
        return True

    def _ensure_process(self, language: str, call: _AnalysisCall | None = None) -> _ModelProcess:
        process = self._process
        if process is not None:
            if process.popen.poll() is not None:
                self._stop_process(process, None)
                process = None
            elif process.language != language:
                self._stop_process(process, "language switch")
                process = None
        if process is None:
            process = self._start_process(language, call)
        elif not self._attach_process_to_call(call, process):
            self._stop_process(process, "cancelled")
            raise _AnalysisCancelledError
        return process

    def _stop_process(self, process: _ModelProcess, reason: str | None) -> None:
        with process.stop_lock:
            if process.stop_reason is not None:
                return
            if reason is not None and self._shutdown_event.is_set():
                reason = "shutdown"
            popen = process.popen
            if reason is None:
                if popen.returncode is None:
                    popen.poll()
                reason = f"exit status {popen.returncode}"
            process.stop_reason = reason
            if popen.poll() is None:
                popen.terminate()
                try:
                    popen.wait(timeout=MODEL_PROCESS_EXIT_WAIT_SECONDS)
                except subprocess.TimeoutExpired:
                    popen.kill()
                    popen.wait()
            else:
                popen.wait()
            if popen.stdin is not None:
                with contextlib.suppress(OSError):
                    popen.stdin.close()
            process.channel.close()
            with contextlib.suppress(FileNotFoundError):
                os.unlink(process.socket_path)
            _log_model_process(process.language, process.pid, reason=reason)
            if self._process is process:
                self._process = None


def serve(
    address: str | None = None,
    *,
    model_process_command: Sequence[str] | None = None,
    idle_limit_seconds: float | None = None,
) -> NoReturn:
    """Serve until terminated, using MOUSEION_NLP_ADDR when set."""
    nlp_server = NlpServer(
        model_process_command=model_process_command,
        idle_limit_seconds=idle_limit_seconds,
    )

    def request_shutdown(_signum: int, _frame: object) -> None:
        nlp_server._request_shutdown()

    previous_handlers = {
        signal_number: signal.signal(signal_number, request_shutdown)
        for signal_number in (signal.SIGTERM, signal.SIGINT)
    }
    try:
        try:
            nlp_server.start(address)
        except _ShutdownRequestedError:
            raise SystemExit(0) from None
        nlp_server.wait_for_termination()
        if nlp_server._shutdown_event.is_set():
            raise SystemExit(0)
    finally:
        nlp_server.stop()
        for signal_number, previous in previous_handlers.items():
            signal.signal(signal_number, previous)
    raise RuntimeError("gRPC server stopped unexpectedly")


if __name__ == "__main__":
    serve()
