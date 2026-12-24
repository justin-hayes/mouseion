"""Test-only producer served by the model-process stub.

The parent tests replace the model-process command with
``stub_model_process.py``, which serves this producer through
:mod:`mouseion_nlp.model_process` without loading Stanza. Behaviour is driven
by environment variables read in the child process:

- ``STUB_WARMUP_FAIL_LANGUAGES``: comma-separated codes whose warmup raises.
- ``STUB_WARMUP_STUCK_LANGUAGES``: comma-separated codes whose warmup never finishes.
- ``STUB_WARMUP_BLOCK_FILE``: block in warmup for every language while this path exists.
- ``STUB_WARMUP_START_FILE``: append one line with the PID at the start of warmup.
- ``STUB_WARMUP_SLEEP_SECONDS``: delay inside warmup (for a never-ready start).
- ``STUB_ANALYZE_SLEEP_SECONDS``: delay inside Analyze.
- ``STUB_ANALYZE_FAILURE``: error message whose exception aborts Analyze.
- ``STUB_ANALYZE_EXIT_CODE``: exit the child with this status during Analyze.
- ``STUB_ANALYZE_SIGNAL``: send this signal to the child during Analyze.
- ``STUB_ANALYZE_RESPONSE_BYTES``: add a sentence of this many bytes to responses.
- ``STUB_ANALYZE_COUNTER_FILE``: append one line per Analyze received.
- ``STUB_ANALYZE_INTERVAL_FILE``: append timed start/end lines around Analyze.
"""

from __future__ import annotations

import os
import time

from mouseion.v1 import normalized_corpus_pb2


def _comma_list(name: str) -> set[str]:
    return {item.strip() for item in os.environ.get(name, "").split(",") if item.strip()}


def _seconds(name: str) -> float:
    value = os.environ.get(name, "").strip()
    return float(value) if value else 0.0


def _append_line(path: str, line: str) -> None:
    with open(path, "a", encoding="utf-8") as log:
        log.write(line)


class StubProducer:
    """Deterministic producer fixture whose failures tests can switch on."""

    def model_version(self, language: str) -> str:
        return {
            "de": "de-fixture-1",
            "el": "el-fixture-accurate",
            "fr": "fr-fixture-combined",
            "it": "it-fixture-2",
        }.get(language, f"{language}-fixture")

    def normalization_identity(self, language: str) -> tuple[str, str]:
        return f"{language}-profile", "7"

    def native_tag_scheme(self, language: str) -> str:
        return {"de": "stts", "el": "gdt", "fr": "", "it": "isdt"}.get(language, "")

    def warmup(self, language: str) -> None:
        start_file = os.environ.get("STUB_WARMUP_START_FILE")
        if start_file:
            _append_line(start_file, f"{os.getpid()}\n")
        if language in _comma_list("STUB_WARMUP_FAIL_LANGUAGES"):
            raise RuntimeError(f"{language} model unavailable")
        if language in _comma_list("STUB_WARMUP_STUCK_LANGUAGES"):
            time.sleep(60)
        block_file = os.environ.get("STUB_WARMUP_BLOCK_FILE")
        if block_file and os.path.exists(block_file):
            time.sleep(60)
        sleep = _seconds("STUB_WARMUP_SLEEP_SECONDS")
        if sleep > 0:
            time.sleep(sleep)

    def analyze(self, text, language, document):
        counter_file = os.environ.get("STUB_ANALYZE_COUNTER_FILE")
        if counter_file:
            _append_line(counter_file, f"{os.getpid()}\n")
        interval_file = os.environ.get("STUB_ANALYZE_INTERVAL_FILE")
        if interval_file:
            _append_line(interval_file, f"start {os.getpid()} {time.monotonic()}\n")
        try:
            sleep = _seconds("STUB_ANALYZE_SLEEP_SECONDS")
            if sleep > 0:
                time.sleep(sleep)
            failure = os.environ.get("STUB_ANALYZE_FAILURE")
            if failure is not None:
                raise RuntimeError(failure)
            exit_code = os.environ.get("STUB_ANALYZE_EXIT_CODE")
            if exit_code is not None:
                os._exit(int(exit_code))
            signal_number = os.environ.get("STUB_ANALYZE_SIGNAL")
            if signal_number is not None:
                os.kill(os.getpid(), int(signal_number))
                time.sleep(1)
            sentences = [normalized_corpus_pb2.Sentence(text=text)] if text else []
            response_bytes = int(os.environ.get("STUB_ANALYZE_RESPONSE_BYTES", "") or "0")
            if response_bytes > 0:
                sentences.append(normalized_corpus_pb2.Sentence(text="x" * response_bytes))
            return normalized_corpus_pb2.NormalizedCorpus(
                schema_version="1.1.0",
                language=language,
                sentences=sentences,
                source_documents=[
                    normalized_corpus_pb2.SourceDocument(
                        id=document.id,
                        source_identifier=document.source_identifier,
                        title=document.title,
                    )
                ],
                analysis=normalized_corpus_pb2.AnalysisProvenance(run_id=str(os.getpid())),
            )
        finally:
            if interval_file:
                _append_line(interval_file, f"end {os.getpid()} {time.monotonic()}\n")
