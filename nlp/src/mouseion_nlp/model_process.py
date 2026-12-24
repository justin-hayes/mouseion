"""Single-language gRPC model process for the Stanza analyzer.

The parent service (:mod:`mouseion_nlp.server`) starts one of these processes,
configured for one language, over a Unix socket in a private temporary
directory. It loads its language before listening and exits when its standard
input reaches end of file, so no model process outlives the parent.
"""

from __future__ import annotations

import contextlib
import os
import sys
import threading
from collections.abc import Callable, Sequence
from concurrent import futures
from dataclasses import dataclass
from typing import TYPE_CHECKING, cast

# Offline mode must be on before Stanza imports transformers and huggingface_hub,
# which read it once at import time. Keep this import above them.
from . import offline  # isort: skip  # noqa: F401
import grpc
from mouseion.v1 import normalized_corpus_pb2, normalized_corpus_pb2_grpc

from .languages import LanguageDescriptor, describe_language

if TYPE_CHECKING:
    from .producer import Producer, SourceDocument


@dataclass(frozen=True)
class _RequestDocument:
    """Request source-document fields the producer reads from an analysis."""

    id: str = "document"
    source_identifier: str = ""
    title: str = ""
    chapter: str = ""
    section: str = ""


def _capability(descriptor: LanguageDescriptor) -> normalized_corpus_pb2.LanguageCapability:
    return normalized_corpus_pb2.LanguageCapability(
        language=descriptor.language,
        display_name=descriptor.display_name,
        model_version=descriptor.model_version,
        supported_features=list(descriptor.supported_features),
        ready=descriptor.ready,
        normalization_profile=descriptor.normalization_profile,
        normalization_version=descriptor.normalization_version,
        native_tag_scheme=descriptor.native_tag_scheme,
    )


class AnalyzerServicer(normalized_corpus_pb2_grpc.AnalyzerServiceServicer):
    """Adapt gRPC analyzer requests to one warm Producer for one language."""

    def __init__(self, producer: Producer, language: str) -> None:
        self._producer = producer
        self._language = language
        self._descriptor = describe_language(language)

    def warmup(self) -> None:
        """Load the Stanza pipeline and fill the language's capability."""
        self._producer.warmup(self._language)
        self._descriptor.model_version = self._producer.model_version(self._language)
        (
            self._descriptor.normalization_profile,
            self._descriptor.normalization_version,
        ) = self._producer.normalization_identity(self._language)
        self._descriptor.native_tag_scheme = self._producer.native_tag_scheme(self._language)
        self._descriptor.ready = True

    def GetCapabilities(  # noqa: N802
        self,
        request: normalized_corpus_pb2.GetCapabilitiesRequest,  # noqa: ARG002
        context: grpc.ServicerContext,  # noqa: ARG002
    ) -> normalized_corpus_pb2.GetCapabilitiesResponse:
        return normalized_corpus_pb2.GetCapabilitiesResponse(
            languages=[_capability(self._descriptor)]
        )

    def Analyze(  # noqa: N802
        self,
        request: normalized_corpus_pb2.AnalyzeRequest,
        context: grpc.ServicerContext,
    ) -> normalized_corpus_pb2.NormalizedCorpus:
        source = request.source_document
        document = cast(
            "SourceDocument",
            _RequestDocument(
                id=source.id,
                source_identifier=source.source_identifier,
                title=source.title,
            ),
        )
        try:
            return self._producer.analyze(request.document_text, self._language, document)
        except Exception as error:
            context.abort(grpc.StatusCode.INTERNAL, f"analysis failed: {error}")
            # abort never returns at runtime; grpc has no stubs, so its
            # ServicerContext is Any here and mypy cannot see that.
            raise


def create_server(producer: Producer, language: str) -> grpc.Server:
    """Create one language's analyzer server without warming or listening."""
    servicer = AnalyzerServicer(producer, language)
    server = grpc.server(futures.ThreadPoolExecutor())
    normalized_corpus_pb2_grpc.add_AnalyzerServiceServicer_to_server(servicer, server)
    server._servicer = servicer  # keep a reference for warmup
    return server


_hard_eof_watchdog_armed = False


def _watch_stdin_for_exit(on_eof: Callable[[], None]) -> threading.Thread:
    """Call ``on_eof`` from a daemon thread when stdin reaches end of file."""

    def watch() -> None:
        try:
            fd = sys.stdin.fileno()
        except (AttributeError, OSError, ValueError):
            with contextlib.suppress(OSError, ValueError):
                sys.stdin.buffer.read()
        else:
            with contextlib.suppress(OSError):
                while os.read(fd, 4096):
                    pass
        on_eof()

    thread = threading.Thread(target=watch, name="model-process-eof-watch", daemon=True)
    thread.start()
    return thread


def arm_eof_exit(on_eof: Callable[[], None] | None = None) -> threading.Event:
    """Exit promptly when the parent closes this process's stdin pipe.

    Armed before constructing a producer or warming a model so a parent killed
    during a slow load or analysis does not leave the child behind. The hard
    exit skips waiting for gRPC executor workers, which cannot be interrupted.
    Tests pass ``on_eof`` to observe the trigger without exiting pytest.
    """
    global _hard_eof_watchdog_armed  # records the process-wide watchdog flag
    if on_eof is None:
        _hard_eof_watchdog_armed = True
    eof = threading.Event()

    def exit_on_eof() -> None:
        eof.set()
        if on_eof is None:
            os._exit(0)
        else:
            on_eof()

    _watch_stdin_for_exit(exit_on_eof)
    return eof


def serve(socket_path: str, language: str, producer: Producer) -> int:
    """Load the language, listen on the Unix socket, and serve until stdin closes."""
    server = create_server(producer, language)
    try:
        server._servicer.warmup()
    except Exception as error:  # noqa: BLE001 - the process reports any load failure
        print(
            f"failed to warm Stanza pipeline for language '{language}': {error}",
            file=sys.stderr,
            flush=True,
        )
        return 1
    if server.add_insecure_port(f"unix:{socket_path}") == 0:
        print(f"could not bind model process socket {socket_path}", file=sys.stderr, flush=True)
        return 1
    server.start()
    if _hard_eof_watchdog_armed:
        # The armed watchdog exits the process on EOF; serve until it does.
        threading.Event().wait()
    eof = threading.Event()
    _watch_stdin_for_exit(eof.set)
    eof.wait()
    server.stop(grace=0).wait()
    return 0


def main(argv: Sequence[str] | None = None) -> int:
    """Run the model process for a socket path and language from the command line."""
    args = list(sys.argv[1:] if argv is None else argv)
    if len(args) != 2:
        print(
            "usage: python -m mouseion_nlp.model_process <socket_path> <language>",
            file=sys.stderr,
            flush=True,
        )
        return 2
    socket_path, language = args
    arm_eof_exit()
    from .producer import Producer

    return serve(socket_path, language, Producer())


if __name__ == "__main__":
    sys.exit(main())
