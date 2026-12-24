"""Test-only model process serving StubProducer through mouseion_nlp.model_process."""

from __future__ import annotations

import json
import os
import signal
import sys
import time

from mouseion_nlp import model_process


def _comma_list(name: str) -> set[str]:
    return {item.strip() for item in os.environ.get(name, "").split(",") if item.strip()}


def _install_request_log() -> None:
    path = os.environ.get("STUB_ANALYZE_REQUEST_FILE")
    if not path:
        return
    original = model_process.AnalyzerServicer.Analyze

    def logging_analyze(self, request, context):
        source = request.source_document
        record = {
            "language": request.language,
            "document_text": request.document_text,
            "source_document": {
                "id": source.id,
                "source_identifier": source.source_identifier,
                "title": source.title,
            },
        }
        with open(path, "a", encoding="utf-8") as log:
            log.write(json.dumps(record) + "\n")
        return original(self, request, context)

    model_process.AnalyzerServicer.Analyze = logging_analyze


def _install_get_capabilities_block(language: str) -> None:
    block_file = os.environ.get("STUB_GET_CAPABILITIES_BLOCK_FILE")
    if not block_file:
        return
    blocked = _comma_list("STUB_GET_CAPABILITIES_BLOCK_LANGUAGES")
    if blocked and language not in blocked:
        return
    start_file = os.environ.get("STUB_GET_CAPABILITIES_START_FILE")
    original = model_process.AnalyzerServicer.GetCapabilities

    def blocking_get_capabilities(self, request, context):
        if start_file:
            with open(start_file, "a", encoding="utf-8") as log:
                log.write(f"{os.getpid()} {language}\n")
        while os.path.exists(block_file):
            time.sleep(0.05)
        return original(self, request, context)

    model_process.AnalyzerServicer.GetCapabilities = blocking_get_capabilities


def _install_unavailable_analyze() -> None:
    delay = float(os.environ.get("STUB_ANALYZE_UNAVAILABLE_DELAY_SECONDS", "") or "0")
    if delay <= 0:
        return
    start_file = os.environ.get("STUB_ANALYZE_UNAVAILABLE_START_FILE")

    def unavailable_analyze(self, request, context):
        if start_file:
            with open(start_file, "a", encoding="utf-8") as log:
                log.write(f"{os.getpid()}\n")
        time.sleep(delay)
        context.abort(model_process.grpc.StatusCode.UNAVAILABLE, "stub unavailable")
        raise RuntimeError("context.abort returned")

    model_process.AnalyzerServicer.Analyze = unavailable_analyze


def _install_delayed_sigterm() -> None:
    delay = float(os.environ.get("STUB_SIGTERM_DELAY_SECONDS", "") or "0")
    marker = os.environ.get("STUB_SIGTERM_MARKER_FILE")
    if delay <= 0 and not marker:
        return

    def handle_sigterm(_signum, _frame):
        if marker:
            with open(marker, "a", encoding="utf-8") as log:
                log.write(f"{os.getpid()}\n")
        if delay > 0:
            time.sleep(delay)
        os._exit(0)

    signal.signal(signal.SIGTERM, handle_sigterm)


def main(argv: list[str] | None = None) -> int:
    args = sys.argv[1:] if argv is None else argv
    if len(args) != 2:
        print(
            "usage: stub_model_process.py <socket_path> <language>",
            file=sys.stderr,
            flush=True,
        )
        return 2
    socket_path, language = args
    model_process.arm_eof_exit()
    from stub_producer import StubProducer

    _install_request_log()
    _install_get_capabilities_block(language)
    _install_unavailable_analyze()
    _install_delayed_sigterm()
    return model_process.serve(socket_path, language, StubProducer())


if __name__ == "__main__":
    sys.exit(main())
