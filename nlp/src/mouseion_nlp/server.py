"""Parent gRPC service for the Stanza analyzer.

The parent loads no models. It listens first, exposes the standard gRPC health
service, checks each configured language in a short-lived model process, and
reports readiness once that check finishes. It keeps at most one model process
for the language being analysed and stops it after an idle limit. It imports
neither Stanza, PyTorch nor transformers.
"""

from __future__ import annotations

import contextlib
import os
import queue
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
from collections.abc import Callable, Sequence
from concurrent import futures
from dataclasses import dataclass, field
from typing import Any, NoReturn

import grpc
from grpc_health.v1 import health, health_pb2, health_pb2_grpc
from mouseion.v1 import normalized_corpus_pb2, normalized_corpus_pb2_grpc

from .languages import LanguageDescriptor, configured_languages, language_capability

MODEL_PROCESS_START_TIMEOUT_SECONDS = 300.0
MODEL_PROCESS_EXIT_WAIT_SECONDS = 5.0
_CHANNEL_POLL_SECONDS = 0.05
_DEAD_PROCESS_POLL_SECONDS = 0.05
_IDLE_LIMIT_SETTING = "MOUSEION_NLP_IDLE_SECONDS"
_DEFAULT_IDLE_LIMIT_SECONDS = 300
_IDLE_WAIT_CAP_SECONDS = 60.0
_TEMP_DIR_PREFIX = "mouseion-nlp-"
_UNIX_SOCKET_PATH_LIMIT = 107
_ABORT_RETURNED = "context.abort returned"
_REASON_NOT_READY = "not ready"
_OVERALL_HEALTH_SERVICE = ""
_ANALYZER_SERVICE_NAME = "mouseion.v1.AnalyzerService"
_SERVICE_STARTING_MESSAGE = "NLP service is starting"


def parse_idle_seconds(value: str | None) -> int:
    """Parse MOUSEION_NLP_IDLE_SECONDS; unset means 300 seconds."""
    if value is None:
        return _DEFAULT_IDLE_LIMIT_SECONDS
    stripped = value.strip()
    if stripped.isascii() and stripped.isdigit():
        try:
            seconds = int(stripped)
        except ValueError:
            seconds = 0
        if seconds > 0:
            return seconds
    raise ValueError(f"{_IDLE_LIMIT_SETTING} must be a positive whole number, got {value!r}")


def _socket_path_fits(path: str) -> bool:
    return len(os.fsencode(path)) <= _UNIX_SOCKET_PATH_LIMIT


def _temp_dir_fits(path: str) -> bool:
    return _socket_path_fits(os.path.join(path, "99999999.sock"))


def _fallback_temp_roots() -> tuple[str, ...]:
    """Return a short private root to try when TMPDIR is too long."""
    home = os.path.expanduser("~")
    if home and os.path.isabs(home) and os.path.isdir(home):
        return (home,)
    return ()


def _model_process_log_line(language: str, pid: int, *, reason: str | None = None) -> str:
    if reason is None:
        return f"model process started for language '{language}' (pid {pid})"
    return f"model process stopped for language '{language}' (pid {pid}): {reason}"


class ModelProcessError(RuntimeError):
    """A model process failed to start, load, or serve an analysis."""


class _AnalysisCancelledError(Exception):
    """The caller cancelled the analysis before it was forwarded."""


class _ShutdownRequestedError(Exception):
    """A shutdown signal interrupted the work in progress."""


class _RpcExecutor(futures.Executor):
    """Run every RPC handler in its own daemon thread.

    Queued Analyze handlers block while they wait for the analysis turn. A
    bounded pool can fill with them and starve GetCapabilities, so each RPC
    gets its own thread.
    """

    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._threads: set[threading.Thread] = set()
        self._shutdown = False

    def submit(self, fn: Callable[..., Any], /, *args: Any, **kwargs: Any) -> futures.Future[Any]:
        future: futures.Future[Any] = futures.Future()
        with self._lock:
            if self._shutdown:
                raise RuntimeError("cannot schedule new futures after shutdown")
            thread = threading.Thread(
                target=self._run,
                args=(future, fn, args, kwargs),
                name="nlp-rpc-handler",
                daemon=True,
            )
            self._threads.add(thread)
        thread.start()
        return future

    def _run(
        self,
        future: futures.Future[Any],
        fn: Callable[..., Any],
        args: tuple[Any, ...],
        kwargs: dict[str, Any],
    ) -> None:
        if not future.set_running_or_notify_cancel():
            return
        try:
            result = fn(*args, **kwargs)
        except Exception as exc:  # noqa: BLE001 - hand any handler failure to gRPC
            future.set_exception(exc)
        except BaseException as exc:
            future.set_exception(exc)
            raise
        else:
            future.set_result(result)
        finally:
            with self._lock:
                self._threads.discard(threading.current_thread())

    def shutdown(self, wait: bool = True, *, cancel_futures: bool = False) -> None:
        del cancel_futures  # accepted for the Executor protocol; no queued futures
        with self._lock:
            self._shutdown = True
            threads = list(self._threads)
        if wait:
            for thread in threads:
                thread.join()


@dataclass
class _AnalysisCall:
    """State shared between an Analyze handler and its cancellation callback."""

    lock: threading.Lock = field(default_factory=threading.Lock)
    completed: bool = False
    normal_completion: bool = False
    cancelled: bool = False
    process: _ModelProcess | None = None
    stop_claimed: bool = False
    stop_started: bool = False
    stop_done: threading.Event = field(default_factory=threading.Event)

    def attach(self, process: _ModelProcess) -> bool:
        with self.lock:
            if self.completed or self.cancelled:
                return False
            self.process = process
            return True

    def cancel(self) -> _ModelProcess | None:
        with self.lock:
            if self.completed or self.cancelled:
                return None
            self.cancelled = True
            if self.process is None or self.stop_claimed:
                return None
            self.stop_claimed = True
            return self.process

    def begin_cancel_stop(self) -> bool:
        with self.lock:
            if self.normal_completion:
                return False
            self.stop_claimed = True
            self.stop_started = True
            return True

    def finish_cancel_stop(self) -> None:
        self.stop_done.set()

    def complete(self, *, normal: bool) -> bool:
        """Record handler completion; return whether to wait for a cancel stop."""
        with self.lock:
            self.completed = True
            self.normal_completion = normal
            self.process = None
            if not self.cancelled:
                return False
            if normal:
                return self.stop_started
            return self.stop_claimed

    def is_cancelled(self) -> bool:
        with self.lock:
            return self.cancelled

    def wait_for_cancel_stop(self) -> None:
        with self.lock:
            wait = self.stop_claimed
        if wait:
            self.stop_done.wait()


@dataclass
class _ModelProcess:
    language: str
    popen: subprocess.Popen[bytes]
    socket_path: str
    start_limit: float
    start_deadline: float
    channel: grpc.Channel | None = None
    stub: normalized_corpus_pb2_grpc.AnalyzerServiceStub | None = None
    stop_guard: threading.Lock = field(default_factory=threading.Lock)
    stop_reason: str | None = None

    @property
    def pid(self) -> int:
        return self.popen.pid

    def analyzer_stub(self) -> normalized_corpus_pb2_grpc.AnalyzerServiceStub:
        if self.stub is None:
            raise RuntimeError("model process channel is not initialized")
        return self.stub

    def poll(self) -> int | None:
        with self.stop_guard:
            return self.popen.poll()

    def wait_for_exit(self, timeout: float) -> bool:
        deadline = time.monotonic() + timeout
        while self.poll() is None:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                return False
            time.sleep(min(0.01, remaining))
        return True


class _HealthCheckContext:
    """Minimal ServicerContext for reading HealthServicer status without an RPC."""

    code: grpc.StatusCode | None = None

    def set_code(self, code: grpc.StatusCode) -> None:
        self.code = code


class _ParentAnalyzerServicer(normalized_corpus_pb2_grpc.AnalyzerServiceServicer):
    """Expose the parent's capability snapshot and serialized Analyze calls."""

    def __init__(self, parent: NlpServer) -> None:
        self._parent = parent

    def _require_ready(self, context: grpc.ServicerContext) -> None:
        if self._parent.is_ready():
            return
        context.abort(grpc.StatusCode.UNAVAILABLE, _SERVICE_STARTING_MESSAGE)
        raise RuntimeError(_ABORT_RETURNED)

    def GetCapabilities(  # noqa: N802
        self,
        request: normalized_corpus_pb2.GetCapabilitiesRequest,  # noqa: ARG002
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.GetCapabilitiesResponse:
        self._require_ready(context)
        return self._parent.capabilities()

    def Analyze(  # noqa: N802
        self,
        request: normalized_corpus_pb2.AnalyzeRequest,
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        self._require_ready(context)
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
        self._idle_limit_seconds = idle_limit_seconds
        self._command = (
            tuple(model_process_command)
            if model_process_command is not None
            else (sys.executable, "-m", "mouseion_nlp.model_process")
        )
        self._descriptors = configured_languages()
        self._configured_codes = {descriptor.language for descriptor in self._descriptors}
        self._analyze_lock = threading.Lock()
        self._state_lock = threading.Lock()
        self._spawn_lock = threading.Lock()
        self._stop_lock = threading.Lock()
        self._log_lock = threading.Lock()
        self._stop_worker_lock = threading.Lock()
        self._process: _ModelProcess | None = None
        self._server: grpc.Server | None = None
        self._temp_dir: str | None = None
        self._log_buffer: list[str] | None = None
        self._socket_counter = 0
        self._stopped = False
        self._shutdown_requested = False
        self._last_analyze_end: float | None = None
        self._idle_stop_event = threading.Event()
        self._idle_wakeup = threading.Event()
        self._idle_thread: threading.Thread | None = None
        self._stop_queue: queue.Queue[tuple[_AnalysisCall, _ModelProcess]] = queue.Queue()
        self._stop_worker: threading.Thread | None = None
        self._ready = threading.Event()
        self._health: health.HealthServicer | None = None

    def start(self, address: str | None = None) -> int:
        """Bind and listen, check every language, and return the bound port."""
        bind_address = address or os.environ.get("MOUSEION_NLP_ADDR", "[::]:50051")
        self._temp_dir = self._create_temp_dir()
        with self._log_lock:
            self._log_buffer = []
        try:
            health_servicer = health.HealthServicer()
            self._health = health_servicer
            self._set_health_status(_OVERALL_HEALTH_SERVICE, health_pb2.HealthCheckResponse.SERVING)
            self._set_health_status(
                _ANALYZER_SERVICE_NAME, health_pb2.HealthCheckResponse.NOT_SERVING
            )
            server = grpc.server(thread_pool=_RpcExecutor())
            normalized_corpus_pb2_grpc.add_AnalyzerServiceServicer_to_server(
                _ParentAnalyzerServicer(self), server
            )
            health_pb2_grpc.add_HealthServicer_to_server(health_servicer, server)
            port = server.add_insecure_port(bind_address)
            if port == 0:
                raise RuntimeError(f"could not bind NLP gRPC server to {bind_address}")
            server.start()
            self._server = server
            display_address = bind_address
            if display_address.endswith(":0"):
                display_address = f"{bind_address[:-1]}{port}"
            print(f"mouseion NLP gRPC server listening on {display_address}", flush=True)
            self._flush_startup_logs()
            self._run_startup_check()
            self._publish_readiness()
            self._idle_thread = threading.Thread(
                target=self._watch_idle,
                name="nlp-idle-watch",
                daemon=True,
            )
            self._idle_thread.start()
        except BaseException:
            self.stop()
            raise
        return port

    def _publish_readiness(self) -> None:
        """Publish readiness unless a shutdown request wins the race."""
        signals = {signal.SIGINT, signal.SIGTERM}
        previous_mask = signal.pthread_sigmask(signal.SIG_BLOCK, signals)
        try:
            with self._stop_lock:
                if self._stopped or self._shutdown_requested:
                    raise _ShutdownRequestedError
                self._ready.set()
                if self._stopped or self._shutdown_requested:
                    self._rollback_readiness()
                    raise _ShutdownRequestedError
                self._set_health_status(
                    _ANALYZER_SERVICE_NAME, health_pb2.HealthCheckResponse.SERVING
                )
        finally:
            # Deliver a shutdown signal that arrived during publication before
            # the readiness decision becomes final.
            signal.pthread_sigmask(signal.SIG_SETMASK, previous_mask)
        with self._stop_lock:
            if self._stopped or self._shutdown_requested:
                self._rollback_readiness()
                raise _ShutdownRequestedError

    def _rollback_readiness(self) -> None:
        """Withdraw readiness after shutdown was requested during publication."""
        self._ready.clear()
        self._set_health_status(_OVERALL_HEALTH_SERVICE, health_pb2.HealthCheckResponse.NOT_SERVING)
        self._set_health_status(_ANALYZER_SERVICE_NAME, health_pb2.HealthCheckResponse.NOT_SERVING)

    def stop(self) -> None:
        """Mark health not serving, stop calls and models, and remove temporary files."""
        with self._stop_lock:
            if self._stopped:
                return
            self._stopped = True
            self._shutdown_requested = True
            self._set_health_status(
                _OVERALL_HEALTH_SERVICE, health_pb2.HealthCheckResponse.NOT_SERVING
            )
            self._set_health_status(
                _ANALYZER_SERVICE_NAME, health_pb2.HealthCheckResponse.NOT_SERVING
            )
            self._idle_stop_event.set()
            self._idle_wakeup.set()
            self._flush_startup_logs()
            with self._state_lock:
                server = self._server
                self._server = None
            if server is not None:
                server.stop(grace=0)
            with self._spawn_lock:
                process = self._get_process()
                if process is not None:
                    self._stop_process(process, "shutdown")
            watcher = self._idle_thread
            if watcher is not None and watcher is not threading.current_thread():
                watcher.join(timeout=1.0)
            with self._state_lock:
                temp_dir = self._temp_dir
                self._temp_dir = None
            if temp_dir is not None:
                self._remove_temp_dir(temp_dir)

    def wait_for_termination(self) -> None:
        """Block until the gRPC server stops or a shutdown signal is recorded."""
        server = self._server
        if server is None:
            return
        while not self.shutdown_requested() and not self._stopped:
            if not server.wait_for_termination(timeout=0.1):
                return

    def _request_shutdown(self) -> None:
        """Record a signal's shutdown request; signal handlers must not take locks."""
        self._shutdown_requested = True

    def shutdown_requested(self) -> bool:
        """Return whether shutdown was requested by a signal or stop()."""
        return self._shutdown_requested

    def is_ready(self) -> bool:
        """Return whether the startup check has finished."""
        return self._ready.is_set()

    def health_status(self, service: str) -> int:
        """Return the standard health status recorded for a service."""
        health_servicer = self._health
        if health_servicer is None:
            return health_pb2.HealthCheckResponse.SERVICE_UNKNOWN
        response = health_servicer.Check(
            health_pb2.HealthCheckRequest(service=service),
            _HealthCheckContext(),
        )
        return int(response.status)

    def _set_health_status(self, service: str, status: int) -> None:
        health_servicer = self._health
        if health_servicer is None:
            return
        health_servicer.set(service, status)

    def _flush_startup_logs(self) -> None:
        with self._log_lock:
            lines = self._log_buffer
            self._log_buffer = None
            for line in lines or ():
                print(line, file=sys.stderr, flush=True)

    def _log_model_process(self, language: str, pid: int, *, reason: str | None = None) -> None:
        line = _model_process_log_line(language, pid, reason=reason)
        with self._log_lock:
            if self._log_buffer is not None:
                self._log_buffer.append(line)
                return
        print(line, file=sys.stderr, flush=True)

    def capabilities(self) -> normalized_corpus_pb2.GetCapabilitiesResponse:
        """Answer from the startup check's snapshot without taking the analyze turn."""
        return normalized_corpus_pb2.GetCapabilitiesResponse(
            languages=[language_capability(descriptor) for descriptor in self._descriptors]
        )

    def analyze(
        self,
        request: normalized_corpus_pb2.AnalyzeRequest,
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        language = request.language.strip().lower()
        with self._analyze_lock:
            try:
                if language not in self._configured_codes:
                    context.abort(
                        grpc.StatusCode.FAILED_PRECONDITION,
                        f"language '{language}' is not configured",
                    )
                    raise RuntimeError(_ABORT_RETURNED)
                if not context.is_active():
                    self._abort_cancelled(context)
                call = self._begin_call(context)
                return self._analyze_with_call(request, language, call, context)
            finally:
                self._last_analyze_end = time.monotonic()
                self._idle_wakeup.set()

    def _analyze_with_call(
        self,
        request: normalized_corpus_pb2.AnalyzeRequest,
        language: str,
        call: _AnalysisCall,
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        try:
            process = self._ensure_process(language, call)
        except _AnalysisCancelledError:
            self._complete_and_wait(call, normal=False)
            self._abort_cancelled(context)
        except _ShutdownRequestedError:
            self._complete_and_wait(call, normal=False)
            context.abort(grpc.StatusCode.UNAVAILABLE, "server is shutting down")
            raise RuntimeError(_ABORT_RETURNED) from None
        except ModelProcessError as error:
            pending = call.complete(normal=False)
            if pending:
                call.wait_for_cancel_stop()
            if call.is_cancelled() or not context.is_active():
                self._abort_cancelled(context)
            context.abort(grpc.StatusCode.INTERNAL, f"analysis failed: {error}")
            raise RuntimeError(_ABORT_RETURNED) from error
        if call.is_cancelled() or not context.is_active():
            self._cancel_call(call)
            self._complete_and_wait(call, normal=False)
            self._abort_cancelled(context)
        return self._forward_analysis(process, request, call, context)

    @staticmethod
    def _complete_and_wait(call: _AnalysisCall, *, normal: bool) -> None:
        if call.complete(normal=normal):
            call.wait_for_cancel_stop()

    def _idle_wait_timeout(self) -> float | None:
        process = self._get_process()
        last_use = self._last_analyze_end
        if process is None or last_use is None:
            return None
        elapsed = time.monotonic() - last_use
        if elapsed >= self._idle_limit_seconds:
            return 0.0
        if elapsed + _IDLE_WAIT_CAP_SECONDS < self._idle_limit_seconds:
            return _IDLE_WAIT_CAP_SECONDS
        return max(float(self._idle_limit_seconds - elapsed), 0.0)

    def _stop_if_idle(self) -> None:
        if self._idle_stop_event.is_set():
            return
        with self._analyze_lock:
            if self._idle_stop_event.is_set():
                return
            process = self._get_process()
            if process is None:
                return
            if process.poll() is not None:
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
        if call.is_cancelled() or not context.is_active():
            call.complete(normal=False)
            self._abort_cancelled(context)
        return call

    def _forward_analysis(
        self,
        process: _ModelProcess,
        request: normalized_corpus_pb2.AnalyzeRequest,
        call: _AnalysisCall,
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        try:
            result = process.analyzer_stub().Analyze(request)
        except grpc.RpcError as error:
            self._complete_and_wait(call, normal=False)
            self._handle_forwarded_error(process, error, call, context)
        self._complete_and_wait(call, normal=True)
        return result

    def _handle_forwarded_error(
        self,
        process: _ModelProcess,
        error: grpc.RpcError,
        call: _AnalysisCall,
        context: grpc.ServicerContext,
    ) -> NoReturn:
        if call.is_cancelled() or error.code() != grpc.StatusCode.UNAVAILABLE:
            context.abort(error.code(), error.details() or "")
            raise RuntimeError(_ABORT_RETURNED) from error
        exited = process.wait_for_exit(MODEL_PROCESS_EXIT_WAIT_SECONDS)
        reason = self._stop_process(process, None if exited else "unavailable")
        if reason.startswith("exit status "):
            returncode = process.popen.returncode
            context.abort(
                grpc.StatusCode.INTERNAL,
                f"analysis failed: the model process for '{process.language}' "
                f"exited with status {returncode}",
            )
            raise RuntimeError(_ABORT_RETURNED) from error
        context.abort(error.code(), error.details() or "")
        raise RuntimeError(_ABORT_RETURNED) from error

    @staticmethod
    def _abort_cancelled(context: grpc.ServicerContext) -> NoReturn:
        context.abort(grpc.StatusCode.CANCELLED, "analysis cancelled")
        raise RuntimeError(_ABORT_RETURNED)

    def _cancel_call(self, call: _AnalysisCall) -> None:
        process = call.cancel()
        if process is not None:
            self._enqueue_cancel_stop(call, process)

    def _enqueue_cancel_stop(self, call: _AnalysisCall, process: _ModelProcess) -> None:
        with self._stop_worker_lock:
            if self._stop_worker is None or not self._stop_worker.is_alive():
                self._stop_worker = threading.Thread(
                    target=self._stop_worker_loop,
                    name="nlp-cancel-stop",
                    daemon=True,
                )
                self._stop_worker.start()
            self._stop_queue.put((call, process))

    def _stop_worker_loop(self) -> None:
        while True:
            call, process = self._stop_queue.get()
            try:
                if call.begin_cancel_stop():
                    self._stop_process(process, "cancelled")
            except Exception as error:  # noqa: BLE001 - keep the stop worker alive
                print(
                    f"failed to stop model process (pid {process.pid}): {error}",
                    file=sys.stderr,
                    flush=True,
                )
            finally:
                call.finish_cancel_stop()

    def _get_process(self) -> _ModelProcess | None:
        with self._state_lock:
            return self._process

    def _publish_process(self, process: _ModelProcess) -> None:
        with self._state_lock:
            self._process = process

    def _clear_process(self, process: _ModelProcess) -> None:
        with self._state_lock:
            if self._process is process:
                self._process = None

    def _run_startup_check(self) -> None:
        for descriptor in self._descriptors:
            if self._shutdown_requested:
                raise _ShutdownRequestedError
            language = descriptor.language
            try:
                process = self._start_process(language)
                capability = self._get_startup_capability(process, language)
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
                active = self._get_process()
                if active is not None:
                    self._stop_process(active, "startup check")

    def _get_startup_capability(
        self,
        process: _ModelProcess,
        language: str,
    ) -> normalized_corpus_pb2.LanguageCapability:
        request = normalized_corpus_pb2.GetCapabilitiesRequest()
        future = process.analyzer_stub().GetCapabilities.future(request)
        try:
            response = self._wait_startup_rpc(process, future)
        except BaseException:
            future.cancel()
            raise
        return next(item for item in response.languages if item.language == language)

    def _wait_startup_rpc(
        self,
        process: _ModelProcess,
        future: grpc.Future,
    ) -> normalized_corpus_pb2.GetCapabilitiesResponse:
        while True:
            self._check_startup_interruption(process)
            remaining = process.start_deadline - time.monotonic()
            if remaining <= 0:
                self._raise_startup_timeout(process)
            try:
                return future.result(timeout=min(_CHANNEL_POLL_SECONDS, remaining))
            except grpc.FutureTimeoutError:
                continue
            except grpc.RpcError as error:
                self._raise_startup_rpc_failure(process, error)

    def _check_startup_interruption(self, process: _ModelProcess) -> None:
        if self._shutdown_requested:
            self._stop_process(process, "shutdown")
            raise _ShutdownRequestedError
        returncode = process.poll()
        if returncode is not None:
            reason = self._stop_process(process, None)
            self._raise_process_start_failure(process, reason, returncode)

    def _raise_startup_rpc_failure(self, process: _ModelProcess, error: grpc.RpcError) -> NoReturn:
        returncode = process.poll()
        if returncode is not None:
            reason = self._stop_process(process, None)
            self._raise_process_start_failure(process, reason, returncode)
        if self._shutdown_requested:
            self._stop_process(process, "shutdown")
            raise _ShutdownRequestedError from error
        raise error

    def _raise_startup_timeout(self, process: _ModelProcess) -> NoReturn:
        reason = self._stop_process(process, _REASON_NOT_READY)
        if reason == "cancelled":
            raise _AnalysisCancelledError
        if reason == "shutdown" or self._shutdown_requested:
            raise _ShutdownRequestedError
        if reason.startswith("exit status "):
            self._raise_process_start_failure(process, reason, process.popen.returncode)
        raise ModelProcessError(
            f"the model process for '{process.language}' was not ready after "
            f"{process.start_limit:g} seconds"
        )

    def _raise_process_start_failure(
        self,
        process: _ModelProcess,
        reason: str,
        returncode: int | None,
    ) -> NoReturn:
        if reason == "cancelled":
            raise _AnalysisCancelledError
        if reason == "shutdown" or self._shutdown_requested:
            raise _ShutdownRequestedError
        raise ModelProcessError(
            f"the model process for '{process.language}' could not load its models "
            f"(exit status {returncode})"
        )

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
        with self._state_lock:
            if self._temp_dir is None:
                raise RuntimeError("model process temp directory is not created")
            self._socket_counter += 1
            return os.path.join(self._temp_dir, f"{self._socket_counter}.sock")

    def _start_process(self, language: str, call: _AnalysisCall | None = None) -> _ModelProcess:
        if self._shutdown_requested:
            raise _ShutdownRequestedError
        if call is not None and call.is_cancelled():
            raise _AnalysisCancelledError
        with self._spawn_lock:
            if self._shutdown_requested:
                raise _ShutdownRequestedError
            if call is not None and call.is_cancelled():
                raise _AnalysisCancelledError
            return self._spawn_process(language, call)

    def _spawn_process(
        self,
        language: str,
        call: _AnalysisCall | None,
    ) -> _ModelProcess:
        socket_path = self._next_socket_path()
        if not _socket_path_fits(socket_path):
            raise ModelProcessError(
                f"the model process socket path for '{language}' is too long: {socket_path}"
            )
        start_limit = MODEL_PROCESS_START_TIMEOUT_SECONDS
        deadline = time.monotonic() + start_limit
        command = [*self._command, socket_path, language]
        try:
            popen = subprocess.Popen(command, stdin=subprocess.PIPE)  # noqa: S603
        except OSError as error:
            raise ModelProcessError(
                f"the model process for '{language}' could not start: {error}"
            ) from error
        process = _ModelProcess(
            language=language,
            popen=popen,
            socket_path=socket_path,
            start_limit=start_limit,
            start_deadline=deadline,
        )
        self._publish_process(process)
        try:
            self._log_model_process(language, popen.pid)
            channel = grpc.insecure_channel(
                f"unix:{socket_path}",
                options=[
                    ("grpc.max_receive_message_length", -1),
                    ("grpc.max_send_message_length", -1),
                ],
            )
            process.channel = channel
            process.stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            if call is not None and not call.attach(process):
                raise _AnalysisCancelledError
            self._wait_until_ready(process, channel, call)
        except _AnalysisCancelledError:
            self._stop_process(process, "cancelled")
            raise
        except _ShutdownRequestedError:
            self._stop_process(process, "shutdown")
            raise
        except ModelProcessError:
            self._stop_process(process, _REASON_NOT_READY)
            raise
        except Exception as error:
            self._stop_process(process, _REASON_NOT_READY)
            raise ModelProcessError(
                f"the model process for '{language}' could not start: {error}"
            ) from error
        except BaseException:
            self._stop_process(process, _REASON_NOT_READY)
            raise
        return process

    def _wait_until_ready(
        self,
        process: _ModelProcess,
        channel: grpc.Channel,
        call: _AnalysisCall | None,
    ) -> None:
        ready = grpc.channel_ready_future(channel)
        while True:
            self._check_startup_interruption(process)
            if call is not None and call.is_cancelled():
                call.wait_for_cancel_stop()
                raise _AnalysisCancelledError
            remaining = process.start_deadline - time.monotonic()
            if remaining <= 0:
                self._raise_startup_timeout(process)
            try:
                ready.result(timeout=min(_CHANNEL_POLL_SECONDS, remaining))
                break
            except grpc.FutureTimeoutError:
                continue
        self._check_startup_interruption(process)
        if call is not None and call.is_cancelled():
            call.wait_for_cancel_stop()
            raise _AnalysisCancelledError

    def _ensure_process(self, language: str, call: _AnalysisCall | None = None) -> _ModelProcess:
        process = self._get_process()
        if process is not None:
            if process.poll() is not None:
                self._stop_process(process, None)
                process = None
            elif process.language != language:
                self._stop_process(process, "language switch")
                process = None
        if process is None:
            return self._start_process(language, call)
        if call is not None and not call.attach(process):
            self._stop_process(process, "cancelled")
            raise _AnalysisCancelledError
        return process

    @staticmethod
    def _terminate_process(popen: subprocess.Popen[bytes]) -> None:
        popen.terminate()
        try:
            popen.wait(timeout=MODEL_PROCESS_EXIT_WAIT_SECONDS)
        except subprocess.TimeoutExpired:
            popen.kill()
            popen.wait()

    @staticmethod
    def _cleanup_process_files(process: _ModelProcess, popen: subprocess.Popen[bytes]) -> None:
        if popen.stdin is not None:
            with contextlib.suppress(OSError):  # child is reaped; only close the pipe
                popen.stdin.close()
        if process.channel is not None:
            process.channel.close()
        try:
            os.unlink(process.socket_path)
        except FileNotFoundError:
            return
        except OSError as error:
            print(
                f"failed to remove model process socket {process.socket_path}: {error}",
                file=sys.stderr,
                flush=True,
            )

    @staticmethod
    def _poll_for_exit_briefly(popen: subprocess.Popen[bytes]) -> int | None:
        deadline = time.monotonic() + _DEAD_PROCESS_POLL_SECONDS
        while True:
            returncode = popen.poll()
            if returncode is not None:
                return returncode
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                return None
            time.sleep(min(0.002, remaining))

    def _stop_process(self, process: _ModelProcess, reason: str | None) -> str:
        with process.stop_guard:
            if process.stop_reason is not None:
                return process.stop_reason
            popen = process.popen
            returncode = popen.poll()
            if returncode is None:
                returncode = self._poll_for_exit_briefly(popen)
            if returncode is not None:
                reason = f"exit status {returncode}"
            else:
                if reason is None:
                    reason = "unavailable"
                if self._shutdown_requested:
                    reason = "shutdown"
            process.stop_reason = reason
            if returncode is None:
                self._terminate_process(popen)
            else:
                popen.wait()
            self._cleanup_process_files(process, popen)
            self._log_model_process(process.language, process.pid, reason=reason)
            self._clear_process(process)
            return reason

    def _create_temp_dir(self) -> str:
        candidate = tempfile.mkdtemp(prefix=_TEMP_DIR_PREFIX)
        if _temp_dir_fits(candidate):
            return candidate
        self._remove_temp_dir(candidate)
        for root in _fallback_temp_roots():
            try:
                candidate = tempfile.mkdtemp(prefix=_TEMP_DIR_PREFIX, dir=root)
            except OSError:
                continue
            if _temp_dir_fits(candidate):
                return candidate
            self._remove_temp_dir(candidate)
        raise RuntimeError(
            "could not create a private temporary directory short enough for model process sockets"
        )

    @staticmethod
    def _remove_temp_dir(temp_dir: str) -> None:
        try:
            shutil.rmtree(temp_dir)
        except FileNotFoundError:
            return
        except OSError as error:
            print(
                f"failed to remove temporary directory {temp_dir}: {error}",
                file=sys.stderr,
                flush=True,
            )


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
        if nlp_server.shutdown_requested():
            raise SystemExit(0)
    finally:
        nlp_server.stop()
        for signal_number, previous in previous_handlers.items():
            signal.signal(signal_number, previous)
    raise RuntimeError("gRPC server stopped unexpectedly")


if __name__ == "__main__":
    serve()
