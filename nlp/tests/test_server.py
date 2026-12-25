import json
import os
import re
import select
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
from collections.abc import Iterator
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path
from unittest.mock import patch

import grpc
import pytest
from grpc_health.v1 import health_pb2, health_pb2_grpc
from mouseion.v1 import normalized_corpus_pb2, normalized_corpus_pb2_grpc

from mouseion_nlp.languages import configured_languages
from mouseion_nlp.server import (
    NlpServer,
    _AnalysisCall,
    _ShutdownRequestedError,
    parse_idle_seconds,
)

HERE = Path(__file__).resolve().parent
STUB_MODEL_PROCESS = HERE / "stub_model_process.py"
STUB_COMMAND = [sys.executable, str(STUB_MODEL_PROCESS)]
SUBPROCESS_RUNNER = (
    "import sys; from mouseion_nlp.server import serve; serve(model_process_command=sys.argv[1:])"
)
ANALYZER_SERVICE = "mouseion.v1.AnalyzerService"


@dataclass
class RunningParent:
    address: str
    channel: grpc.Channel
    stub: normalized_corpus_pb2_grpc.AnalyzerServiceStub
    health: health_pb2_grpc.HealthStub
    server: NlpServer | None = None
    process: subprocess.Popen[str] | None = None


@contextmanager
def running_parent(*, idle_limit_seconds: float | None = None) -> Iterator[RunningParent]:
    server = NlpServer(
        model_process_command=STUB_COMMAND,
        idle_limit_seconds=idle_limit_seconds,
    )
    port = server.start("127.0.0.1:0")
    address = f"127.0.0.1:{port}"
    channel = grpc.insecure_channel(address)
    try:
        yield RunningParent(
            address=address,
            channel=channel,
            stub=normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel),
            health=health_pb2_grpc.HealthStub(channel),
            server=server,
        )
    finally:
        channel.close()
        server.stop()


def _health_status(
    health: health_pb2_grpc.HealthStub,
    service: str,
    *,
    timeout: float = 5.0,
) -> int:
    response = health.Check(
        health_pb2.HealthCheckRequest(service=service),
        timeout=timeout,
    )
    return int(response.status)


def _wait_for_health_status(
    health: health_pb2_grpc.HealthStub,
    service: str,
    expected: int,
    *,
    timeout: float = 20.0,
) -> None:
    deadline = time.monotonic() + timeout
    last_error: grpc.RpcError | None = None
    while time.monotonic() < deadline:
        try:
            status = _health_status(health, service, timeout=1.0)
        except grpc.RpcError as error:
            last_error = error
        else:
            if status == expected:
                return
        time.sleep(0.02)
    raise AssertionError(
        f"health status for {service!r} never became {expected}; last error: {last_error}"
    )


def _read_listening_line(process: subprocess.Popen[str], timeout: float = 20.0) -> str:
    assert process.stdout is not None
    ready, _, _ = select.select([process.stdout], [], [], timeout)
    if not ready:
        process.kill()
        _, stderr = process.communicate(timeout=5)
        raise AssertionError(f"parent did not print its listening line: {stderr}")
    line = process.stdout.readline()
    if not line:
        _, stderr = process.communicate(timeout=5)
        raise AssertionError(f"parent exited before listening: {stderr}")
    line = line.rstrip("\n")
    assert line.startswith("mouseion NLP gRPC server listening on "), line
    return line


@contextmanager
def _parent_subprocess(tmpdir: Path) -> Iterator[subprocess.Popen[str]]:
    env = os.environ.copy()
    env["TMPDIR"] = str(tmpdir)
    env["MOUSEION_NLP_ADDR"] = "127.0.0.1:0"
    process = subprocess.Popen(  # noqa: S603 -- fixed argv
        [sys.executable, "-c", SUBPROCESS_RUNNER, *STUB_COMMAND],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
        env=env,
    )
    try:
        yield process
    finally:
        if process.poll() is None:
            process.kill()
        process.wait(timeout=5)
        if process.stdout is not None:
            process.stdout.close()
        if process.stderr is not None:
            process.stderr.close()


@contextmanager
def running_parent_subprocess(tmpdir: str) -> Iterator[RunningParent]:
    with _parent_subprocess(Path(tmpdir)) as process:
        line = _read_listening_line(process)
        address = line.removeprefix("mouseion NLP gRPC server listening on ").strip()
        channel = grpc.insecure_channel(address)
        health = health_pb2_grpc.HealthStub(channel)
        try:
            _wait_for_health_status(
                health,
                ANALYZER_SERVICE,
                health_pb2.HealthCheckResponse.SERVING,
            )
            yield RunningParent(
                address=address,
                channel=channel,
                stub=normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel),
                health=health,
                process=process,
            )
        finally:
            channel.close()


@contextmanager
def _starting_parent(tmp_path: Path, monkeypatch) -> Iterator[RunningParent]:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    start_file = tmp_path / "warmup-starts.log"
    block_file = tmp_path / "block-warmup"
    block_file.touch()
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(start_file))
    monkeypatch.setenv("STUB_WARMUP_BLOCK_FILE", str(block_file))
    with _parent_subprocess(tmpdir) as process:
        line = _read_listening_line(process)
        address = line.removeprefix("mouseion NLP gRPC server listening on ").strip()
        channel = grpc.insecure_channel(address)
        try:
            _wait_for_file_lines(start_file, 1, timeout=10.0)
            yield RunningParent(
                address=address,
                channel=channel,
                stub=normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel),
                health=health_pb2_grpc.HealthStub(channel),
                process=process,
            )
        finally:
            channel.close()


def _parent_temp_dir(tmpdir: Path) -> Path:
    temp_dirs = [path for path in tmpdir.iterdir() if path.name.startswith("mouseion-nlp-")]
    assert len(temp_dirs) == 1, temp_dirs
    return temp_dirs[0]


def _request(
    language: str = "de",
    text: str = "Goethe",
    doc_id: str = "document-1",
    source_identifier: str = "opds:1",
    title: str = "Faust",
) -> normalized_corpus_pb2.AnalyzeRequest:
    return normalized_corpus_pb2.AnalyzeRequest(
        language=language,
        document_text=text,
        source_document=normalized_corpus_pb2.SourceDocument(
            id=doc_id, source_identifier=source_identifier, title=title
        ),
    )


def _analyze(
    stub: normalized_corpus_pb2_grpc.AnalyzerServiceStub,
    *,
    language: str = "de",
    timeout: float = 20.0,
) -> normalized_corpus_pb2.NormalizedCorpus:
    return stub.Analyze(_request(language=language), timeout=timeout)


def _model_pid(corpus: normalized_corpus_pb2.NormalizedCorpus) -> int:
    return int(corpus.analysis.run_id)


def _process_has_exited(pid: int) -> bool:
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return True
    except PermissionError:
        return False
    try:
        stat = Path(f"/proc/{pid}/stat").read_text(encoding="utf-8")
    except FileNotFoundError:
        return True
    return stat.rsplit(")", 1)[1].split()[0] == "Z"


def _wait_until_exited(pid: int, timeout: float = 5.0) -> bool:
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if _process_has_exited(pid):
            return True
        time.sleep(0.02)
    return _process_has_exited(pid)


def _wait_for_file_marker(path: Path, marker: str, timeout: float = 5.0) -> None:
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if path.exists() and marker in path.read_text(encoding="utf-8"):
            return
        time.sleep(0.01)
    raise AssertionError(f"{path} never contained {marker!r}")


def _file_lines(path: Path) -> list[str]:
    if not path.exists():
        return []
    return path.read_text(encoding="utf-8").splitlines()


def _wait_for_file_lines(path: Path, count: int, timeout: float = 5.0) -> list[str]:
    deadline = time.monotonic() + timeout
    lines = _file_lines(path)
    while len(lines) < count and time.monotonic() < deadline:
        time.sleep(0.01)
        lines = _file_lines(path)
    if len(lines) < count:
        raise AssertionError(f"{path} never had {count} lines")
    return lines


def _wait_for_analyze_start(path: Path, timeout: float = 10.0) -> int:
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        for line in _file_lines(path):
            if line.startswith("start "):
                return int(line.split()[1])
        time.sleep(0.01)
    raise AssertionError(f"{path} never recorded an analyze start")


def _logged_stop_pids(logs: str, language: str, reason: str) -> list[int]:
    pattern = (
        rf"model process stopped for language '{re.escape(language)}' "
        rf"\(pid (\d+)\): {re.escape(reason)}"
    )
    return [int(pid) for pid in re.findall(pattern, logs)]


def test_parent_does_not_load_models() -> None:
    """A fresh interpreter importing the parent must not import the model stack."""
    script = "\n".join(
        [
            "import sys",
            "import mouseion_nlp.server",
            "leaked = [name for name in ('stanza', 'torch', 'transformers') if name in sys.modules]",
            "assert not leaked, leaked",
        ]
    )

    result = subprocess.run(  # noqa: S603 -- fixed argv, literal script
        [sys.executable, "-c", script], capture_output=True, text=True, check=False
    )

    assert result.returncode == 0, result.stderr


def test_health_reports_starting_before_the_check_finishes(monkeypatch, tmp_path) -> None:
    with _starting_parent(tmp_path, monkeypatch) as parent:
        assert _health_status(parent.health, "") == health_pb2.HealthCheckResponse.SERVING
        assert (
            _health_status(parent.health, ANALYZER_SERVICE)
            == health_pb2.HealthCheckResponse.NOT_SERVING
        )


def test_calls_before_readiness_return_unavailable(monkeypatch, tmp_path) -> None:
    with _starting_parent(tmp_path, monkeypatch) as parent:
        with pytest.raises(grpc.RpcError) as capabilities_error:
            parent.stub.GetCapabilities(normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0)
        with pytest.raises(grpc.RpcError) as analyze_error:
            _analyze(parent.stub, timeout=5.0)

    for error in (capabilities_error, analyze_error):
        assert error.value.code() == grpc.StatusCode.UNAVAILABLE
        assert error.value.details() == "NLP service is starting"


def test_ready_reports_serving_and_answers_calls(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent() as parent:
        assert _health_status(parent.health, "") == health_pb2.HealthCheckResponse.SERVING
        assert (
            _health_status(parent.health, ANALYZER_SERVICE)
            == health_pb2.HealthCheckResponse.SERVING
        )
        capabilities = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0
        )
        corpus = _analyze(parent.stub)

    assert [item.language for item in capabilities.languages] == ["de"]
    assert capabilities.languages[0].ready
    assert corpus.language == "de"


def test_failed_language_does_not_make_the_service_unready(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,el")
    monkeypatch.setenv("STUB_WARMUP_FAIL_LANGUAGES", "el")
    with running_parent() as parent:
        assert (
            _health_status(parent.health, ANALYZER_SERVICE)
            == health_pb2.HealthCheckResponse.SERVING
        )
        capabilities = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0
        )
        corpus = _analyze(parent.stub)

    items = {item.language: item for item in capabilities.languages}
    assert items["de"].ready
    assert not items["el"].ready
    assert corpus.language == "de"


def test_idle_model_process_stop_keeps_the_service_ready(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent(idle_limit_seconds=1.0) as parent:
        capsys.readouterr()
        pid = _model_pid(_analyze(parent.stub))
        assert _wait_until_exited(pid, timeout=5.0)
        deadline = time.monotonic() + 5.0
        logs = ""
        while _logged_stop_pids(logs, "de", "idle") != [pid] and time.monotonic() < deadline:
            logs += capsys.readouterr().err
            time.sleep(0.01)
        assert _health_status(parent.health, "") == health_pb2.HealthCheckResponse.SERVING
        assert (
            _health_status(parent.health, ANALYZER_SERVICE)
            == health_pb2.HealthCheckResponse.SERVING
        )
        capabilities = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0
        )

    assert _logged_stop_pids(logs, "de", "idle") == [pid]
    assert [item.language for item in capabilities.languages] == ["de"]
    assert capabilities.languages[0].ready


def test_shutdown_marks_health_not_serving_and_cleans_up(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    server = NlpServer(model_process_command=STUB_COMMAND, idle_limit_seconds=60)
    port = server.start("127.0.0.1:0")
    address = f"127.0.0.1:{port}"
    temp_dir = server._temp_dir
    assert temp_dir is not None
    channel = grpc.insecure_channel(address)
    try:
        stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
        health = health_pb2_grpc.HealthStub(channel)
        assert _health_status(health, "") == health_pb2.HealthCheckResponse.SERVING
        assert _health_status(health, ANALYZER_SERVICE) == health_pb2.HealthCheckResponse.SERVING
        pid = _model_pid(_analyze(stub))
        server.stop()
        assert server.health_status("") == health_pb2.HealthCheckResponse.NOT_SERVING
        assert server.health_status(ANALYZER_SERVICE) == health_pb2.HealthCheckResponse.NOT_SERVING
    finally:
        channel.close()
        server.stop()

    assert _wait_until_exited(pid, timeout=5.0)
    assert not Path(temp_dir).exists()


def test_shutdown_requested_during_startup_completion_keeps_health_not_serving(
    monkeypatch,
) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    server = NlpServer(model_process_command=STUB_COMMAND, idle_limit_seconds=60)
    requested = threading.Event()
    published_after_shutdown: list[int] = []
    original_set_health_status = server._set_health_status

    def record_health_status(service: str, status: int) -> None:
        if requested.is_set() and service == ANALYZER_SERVICE:
            published_after_shutdown.append(status)
        original_set_health_status(service, status)

    monkeypatch.setattr(server, "_set_health_status", record_health_status)

    class RequestShutdownOnReadiness(threading.Event):
        def set(self) -> None:
            super().set()
            requested.set()
            server._request_shutdown()

    server._ready = RequestShutdownOnReadiness()
    try:
        with pytest.raises(_ShutdownRequestedError):
            server.start("127.0.0.1:0")
    finally:
        server.stop()

    assert not server.is_ready()
    assert server.health_status("") == health_pb2.HealthCheckResponse.NOT_SERVING
    assert server.health_status(ANALYZER_SERVICE) == health_pb2.HealthCheckResponse.NOT_SERVING
    assert health_pb2.HealthCheckResponse.SERVING not in published_after_shutdown
    assert server._temp_dir is None


def test_startup_check_reports_each_language(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,el,it")
    monkeypatch.setenv("STUB_WARMUP_FAIL_LANGUAGES", "el")
    with running_parent() as parent:
        response = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0
        )
        logs = capsys.readouterr().err

    capabilities = {item.language: item for item in response.languages}
    assert list(capabilities) == ["de", "el", "it"]

    german = capabilities["de"]
    assert (german.display_name, german.model_version, german.ready) == (
        "German",
        "de-fixture-1",
        True,
    )
    assert (german.normalization_profile, german.normalization_version) == ("de-profile", "7")
    assert german.native_tag_scheme == "stts"
    assert german.supported_features == ["tokenize", "pos", "lemma", "depparse", "ner"]

    italian = capabilities["it"]
    assert (italian.display_name, italian.model_version, italian.ready) == (
        "Italian",
        "it-fixture-2",
        True,
    )
    assert (italian.normalization_profile, italian.normalization_version) == ("it-profile", "7")
    assert italian.native_tag_scheme == "isdt"

    greek = capabilities["el"]
    assert not greek.ready
    assert greek.display_name == "Greek"
    assert greek.supported_features == ["tokenize", "pos", "lemma", "depparse"]
    assert (
        greek.model_version,
        greek.normalization_profile,
        greek.normalization_version,
        greek.native_tag_scheme,
    ) == ("", "", "", "")

    pids = {
        int(match)
        for match in re.findall(
            r"model process (?:started|stopped) for language '[^']+' \(pid (\d+)\)", logs
        )
    }
    assert len(pids) == 3
    for pid in pids:
        assert _wait_until_exited(pid, timeout=2.0), f"model process {pid} remained"


def test_analyze_forwards_request_and_response(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent() as parent:
        corpus = parent.stub.Analyze(
            _request(
                language="de",
                text="Goethe",
                doc_id="document-1",
                source_identifier="opds:1",
                title="Faust",
            ),
            timeout=20.0,
        )

    assert corpus.schema_version == "1.1.0"
    assert corpus.language == "de"
    assert [sentence.text for sentence in corpus.sentences] == ["Goethe"]
    assert len(corpus.source_documents) == 1
    document = corpus.source_documents[0]
    assert (document.id, document.source_identifier, document.title) == (
        "document-1",
        "opds:1",
        "Faust",
    )
    assert _model_pid(corpus) > 0


def test_analyze_forwards_the_request_unchanged(monkeypatch, tmp_path) -> None:
    request_file = tmp_path / "analyze-requests.jsonl"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_REQUEST_FILE", str(request_file))
    request = _request(
        language=" DE ",
        text="Goethe",
        doc_id="document-1",
        source_identifier="opds:1",
        title="Faust",
    )
    with running_parent() as parent:
        corpus = parent.stub.Analyze(request, timeout=20.0)

    assert corpus.language == "de"
    lines = request_file.read_text(encoding="utf-8").splitlines()
    assert len(lines) == 1
    assert json.loads(lines[0]) == {
        "language": " DE ",
        "document_text": "Goethe",
        "source_document": {
            "id": "document-1",
            "source_identifier": "opds:1",
            "title": "Faust",
        },
    }


def test_analyze_forwards_a_response_over_four_mebibytes(monkeypatch) -> None:
    response_bytes = 5 * 1024 * 1024
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_RESPONSE_BYTES", str(response_bytes))
    with running_parent() as parent:
        options = [("grpc.max_receive_message_length", -1)]
        with grpc.insecure_channel(parent.address, options=options) as channel:
            stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            corpus = _analyze(stub, timeout=30.0)

    assert any(len(sentence.text) == response_bytes for sentence in corpus.sentences)


def test_analyze_forwards_the_analyzer_error(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_FAILURE", "model failed")
    with running_parent() as parent, pytest.raises(grpc.RpcError) as error:
        _analyze(parent.stub)

    assert error.value.code() == grpc.StatusCode.INTERNAL
    assert error.value.details() == "analysis failed: model failed"


def test_second_analysis_reuses_the_model_process(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent() as parent:
        first = _analyze(parent.stub)
        second = _analyze(parent.stub)
        assert _model_pid(first) == _model_pid(second)
        assert not _process_has_exited(_model_pid(second))


def test_language_switch_replaces_the_model_process(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,it")
    with running_parent() as parent:
        capsys.readouterr()
        first = _analyze(parent.stub, language="de")
        first_pid = _model_pid(first)
        second = _analyze(parent.stub, language="it")
        second_pid = _model_pid(second)
        logs = capsys.readouterr().err

    assert first_pid != second_pid
    assert _wait_until_exited(first_pid, timeout=5.0)
    stop_line = f"model process stopped for language 'de' (pid {first_pid}): language switch"
    start_line = f"model process started for language 'it' (pid {second_pid})"
    assert stop_line in logs
    assert start_line in logs
    assert logs.index(stop_line) < logs.index(start_line)


def test_concurrent_analyses_take_turns(monkeypatch, tmp_path) -> None:
    interval_file = tmp_path / "intervals.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "1.0")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    with running_parent() as parent, ThreadPoolExecutor(max_workers=2) as pool:
        first = pool.submit(_analyze, parent.stub)
        _wait_for_file_marker(interval_file, "start ")
        capabilities = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=1.0
        )
        assert [item.language for item in capabilities.languages] == ["de"]
        assert first.running()
        second = pool.submit(_analyze, parent.stub)
        first_result = first.result(timeout=15.0)
        second_result = second.result(timeout=15.0)

    assert _model_pid(first_result) == _model_pid(second_result)
    events = [line.split()[0] for line in interval_file.read_text(encoding="utf-8").splitlines()]
    assert events == ["start", "end", "start", "end"]


def test_a_process_that_died_between_calls_is_replaced(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent() as parent:
        first = _analyze(parent.stub)
        first_pid = _model_pid(first)
        os.kill(first_pid, signal.SIGKILL)
        assert _wait_until_exited(first_pid, timeout=5.0)
        time.sleep(0.1)
        second = _analyze(parent.stub)
        second_pid = _model_pid(second)
        assert second_pid != first_pid
        assert not _process_has_exited(second_pid)


def test_crash_during_analysis_fails_that_call_only(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_EXIT_CODE", "7")
    with running_parent() as parent:
        capsys.readouterr()
        with pytest.raises(grpc.RpcError) as error:
            _analyze(parent.stub)
        logs = capsys.readouterr().err
        monkeypatch.delenv("STUB_ANALYZE_EXIT_CODE")
        second = _analyze(parent.stub)
        second_pid = _model_pid(second)
        assert not _process_has_exited(second_pid)

    assert error.value.code() == grpc.StatusCode.INTERNAL
    assert error.value.details() == (
        "analysis failed: the model process for 'de' exited with status 7"
    )
    death_pids = _logged_stop_pids(logs, "de", "exit status 7")
    assert len(death_pids) == 1
    assert _wait_until_exited(death_pids[0], timeout=2.0)
    assert second_pid != death_pids[0]


def test_killed_model_process_reports_the_signal(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SIGNAL", str(signal.SIGKILL))
    with running_parent() as parent:
        capsys.readouterr()
        with pytest.raises(grpc.RpcError) as error:
            _analyze(parent.stub)
        logs = capsys.readouterr().err

    assert error.value.code() == grpc.StatusCode.INTERNAL
    assert error.value.details() == (
        "analysis failed: the model process for 'de' exited with status -9"
    )
    death_pids = _logged_stop_pids(logs, "de", "exit status -9")
    assert len(death_pids) == 1
    assert _wait_until_exited(death_pids[0], timeout=2.0)


def test_model_process_that_cannot_load_fails_the_call(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_WARMUP_FAIL_LANGUAGES", "de")
    with running_parent() as parent:
        before = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0
        )
        with pytest.raises(grpc.RpcError) as error:
            _analyze(parent.stub)
        after = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0
        )

    assert error.value.code() == grpc.StatusCode.INTERNAL
    assert error.value.details() == (
        "analysis failed: the model process for 'de' could not load its models (exit status 1)"
    )
    assert before.SerializeToString(deterministic=True) == after.SerializeToString(
        deterministic=True
    )


def test_model_process_that_never_becomes_ready_is_stopped(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_WARMUP_STUCK_LANGUAGES", "de")
    monkeypatch.setattr("mouseion_nlp.server.MODEL_PROCESS_START_TIMEOUT_SECONDS", 3.0)
    with running_parent() as parent:
        capsys.readouterr()
        with pytest.raises(grpc.RpcError) as error:
            _analyze(parent.stub)
        logs = capsys.readouterr().err

    assert error.value.code() == grpc.StatusCode.INTERNAL
    assert error.value.details() == (
        "analysis failed: the model process for 'de' was not ready after 3 seconds"
    )
    stopped = _logged_stop_pids(logs, "de", "not ready")
    assert len(stopped) == 1
    assert _wait_until_exited(stopped[0], timeout=2.0)


def test_startup_check_gives_up_on_a_stuck_language(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,it")
    monkeypatch.setenv("STUB_WARMUP_STUCK_LANGUAGES", "de")
    monkeypatch.setattr("mouseion_nlp.server.MODEL_PROCESS_START_TIMEOUT_SECONDS", 3.0)
    with running_parent() as parent:
        response = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0
        )
        logs = capsys.readouterr().err

    capabilities = {item.language: item for item in response.languages}
    assert list(capabilities) == ["de", "it"]
    german = capabilities["de"]
    assert not german.ready
    assert german.display_name == "German"
    assert (
        german.model_version,
        german.normalization_profile,
        german.normalization_version,
        german.native_tag_scheme,
    ) == ("", "", "", "")
    assert capabilities["it"].ready
    assert capabilities["it"].model_version == "it-fixture-2"
    stopped = _logged_stop_pids(logs, "de", "not ready")
    assert len(stopped) == 1
    assert _wait_until_exited(stopped[0], timeout=2.0)
    assert "model process started for language 'it'" in logs


def test_unconfigured_language_is_refused(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent() as parent:
        first = _analyze(parent.stub)
        first_pid = _model_pid(first)
        capsys.readouterr()
        with pytest.raises(grpc.RpcError) as error:
            _analyze(parent.stub, language=" XX ")
        logs = capsys.readouterr().err
        assert not _process_has_exited(first_pid)
        second = _analyze(parent.stub, language=" DE ")
        assert _model_pid(second) == first_pid
        assert second.language == "de"

    assert error.value.code() == grpc.StatusCode.FAILED_PRECONDITION
    assert error.value.details() == "language 'xx' is not configured"
    assert logs == ""


def test_crashed_analysis_is_not_retried(monkeypatch, tmp_path) -> None:
    counter_file = tmp_path / "analyze-requests.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_EXIT_CODE", "7")
    monkeypatch.setenv("STUB_ANALYZE_COUNTER_FILE", str(counter_file))
    with running_parent() as parent, pytest.raises(grpc.RpcError) as error:
        _analyze(parent.stub)

    assert error.value.code() == grpc.StatusCode.INTERNAL
    assert error.value.details() == (
        "analysis failed: the model process for 'de' exited with status 7"
    )
    assert len(counter_file.read_text(encoding="utf-8").splitlines()) == 1


def test_model_process_exits_with_a_killed_parent(tmp_path, monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent_subprocess(str(tmp_path)) as parent:
        response = _analyze(parent.stub)
        model_pid = _model_pid(response)
        assert not _process_has_exited(model_pid)
        try:
            assert parent.process is not None
            parent.process.kill()
            parent.process.wait(timeout=5)
            assert _wait_until_exited(model_pid, timeout=5.0)
        finally:
            if not _process_has_exited(model_pid):
                os.kill(model_pid, signal.SIGKILL)


@pytest.mark.parametrize(
    "signal_number", [signal.SIGTERM, signal.SIGINT], ids=["SIGTERM", "SIGINT"]
)
def test_signal_stops_the_parent_and_model_process(
    monkeypatch, tmp_path, signal_number: signal.Signals
) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent_subprocess(str(tmpdir)) as parent:
        model_pid = _model_pid(_analyze(parent.stub))
        temp_dir = _parent_temp_dir(tmpdir)
        assert not _process_has_exited(model_pid)
        assert parent.process is not None
        started = time.monotonic()
        parent.process.send_signal(signal_number)
        try:
            _stdout, stderr = parent.process.communicate(timeout=8.0)
        finally:
            if not _process_has_exited(model_pid):
                os.kill(model_pid, signal.SIGKILL)
        elapsed = time.monotonic() - started
        returncode = parent.process.returncode
        temp_dir_exists = temp_dir.exists()

    assert elapsed < 8.0
    assert returncode == 0
    assert _wait_until_exited(model_pid, timeout=5.0)
    assert not temp_dir_exists
    assert _logged_stop_pids(stderr, "de", "shutdown") == [model_pid]
    assert f"(pid {model_pid}): exit status" not in stderr
    assert f"(pid {model_pid}): cancelled" not in stderr


def test_sigterm_during_analysis_exits_promptly(monkeypatch, tmp_path) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    interval_file = tmp_path / "intervals.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "60")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    with running_parent_subprocess(str(tmpdir)) as parent:
        temp_dir = _parent_temp_dir(tmpdir)
        future = parent.stub.Analyze.future(_request(), timeout=60.0)
        model_pid = _wait_for_analyze_start(interval_file)
        assert not _process_has_exited(model_pid)
        assert parent.process is not None
        started = time.monotonic()
        parent.process.send_signal(signal.SIGTERM)
        try:
            with pytest.raises(grpc.RpcError):
                future.result(timeout=8.0)
            remaining = max(8.0 - (time.monotonic() - started), 0.1)
            _stdout, stderr = parent.process.communicate(timeout=remaining)
        finally:
            if not _process_has_exited(model_pid):
                os.kill(model_pid, signal.SIGKILL)
        elapsed = time.monotonic() - started
        returncode = parent.process.returncode
        temp_dir_exists = temp_dir.exists()

    assert elapsed < 8.0
    assert returncode == 0
    assert _wait_until_exited(model_pid, timeout=5.0)
    assert not temp_dir_exists
    assert _logged_stop_pids(stderr, "de", "shutdown") == [model_pid]
    assert f"(pid {model_pid}): exit status" not in stderr
    assert f"(pid {model_pid}): cancelled" not in stderr
    assert _logged_stop_pids(stderr, "de", "unavailable") == []


def test_sigterm_during_the_startup_check_exits_promptly(monkeypatch, tmp_path) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    start_file = tmp_path / "warmup-starts.log"
    block_file = tmp_path / "block-warmup"
    block_file.touch()
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,it")
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(start_file))
    monkeypatch.setenv("STUB_WARMUP_BLOCK_FILE", str(block_file))
    with _parent_subprocess(tmpdir) as process:
        lines = _wait_for_file_lines(start_file, 1, timeout=10.0)
        first_pid = int(lines[0])
        temp_dir = _parent_temp_dir(tmpdir)
        started = time.monotonic()
        process.send_signal(signal.SIGTERM)
        try:
            _stdout, stderr = process.communicate(timeout=8.0)
        finally:
            if not _process_has_exited(first_pid):
                os.kill(first_pid, signal.SIGKILL)
        elapsed = time.monotonic() - started
        returncode = process.returncode
        temp_dir_exists = temp_dir.exists()
        starts = _file_lines(start_file)

    assert elapsed < 8.0
    assert returncode == 0
    assert _wait_until_exited(first_pid, timeout=5.0)
    assert not temp_dir_exists
    assert starts == [str(first_pid)]
    assert "model process started for language 'it'" not in stderr
    assert _logged_stop_pids(stderr, "de", "shutdown") == [first_pid]
    assert _logged_stop_pids(stderr, "de", "startup check") == []


def test_cancelled_analysis_stops_the_model_process(monkeypatch, tmp_path, capsys) -> None:
    interval_file = tmp_path / "intervals.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "60")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    with running_parent() as parent:
        capsys.readouterr()
        future = parent.stub.Analyze.future(_request(), timeout=60.0)
        pid = _wait_for_analyze_start(interval_file)
        assert future.cancel()
        assert _wait_until_exited(pid, timeout=10.0)
    logs = capsys.readouterr().err

    assert _logged_stop_pids(logs, "de", "cancelled") == [pid]
    assert f"(pid {pid}): exit status" not in logs


def test_expired_deadline_stops_the_model_process(monkeypatch, tmp_path, capsys) -> None:
    interval_file = tmp_path / "intervals.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "60")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    with running_parent() as parent:
        capsys.readouterr()
        with pytest.raises(grpc.RpcError) as error:
            parent.stub.Analyze(_request(), timeout=2.0)
        pid = _wait_for_analyze_start(interval_file)
        assert _wait_until_exited(pid, timeout=10.0)
    logs = capsys.readouterr().err

    assert error.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
    assert _logged_stop_pids(logs, "de", "cancelled") == [pid]
    assert f"(pid {pid}): exit status" not in logs


def test_analysis_after_a_cancellation_succeeds(monkeypatch, tmp_path) -> None:
    interval_file = tmp_path / "intervals.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "60")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    with running_parent() as parent:
        future = parent.stub.Analyze.future(_request(), timeout=60.0)
        cancelled_pid = _wait_for_analyze_start(interval_file)
        assert future.cancel()
        monkeypatch.delenv("STUB_ANALYZE_SLEEP_SECONDS")
        started = time.monotonic()
        corpus = _analyze(parent.stub, timeout=15.0)
        elapsed = time.monotonic() - started
        new_pid = _model_pid(corpus)
        new_alive = not _process_has_exited(new_pid)
        cancelled_exited = _wait_until_exited(cancelled_pid, timeout=5.0)

    assert elapsed < 15.0
    assert new_pid != cancelled_pid
    assert new_alive
    assert cancelled_exited


def test_cancellation_while_starting_stops_the_model_process(monkeypatch, tmp_path, capsys) -> None:
    start_file = tmp_path / "warmup-starts.log"
    block_file = tmp_path / "block-warmup"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(start_file))
    monkeypatch.setenv("STUB_WARMUP_BLOCK_FILE", str(block_file))
    with running_parent() as parent:
        capsys.readouterr()
        block_file.touch()
        future = parent.stub.Analyze.future(_request(), timeout=60.0)
        lines = _wait_for_file_lines(start_file, 2, timeout=10.0)
        starting_pid = int(lines[-1])
        assert future.cancel()
        assert _wait_until_exited(starting_pid, timeout=10.0)
    logs = capsys.readouterr().err

    assert _logged_stop_pids(logs, "de", "cancelled") == [starting_pid]
    assert f"(pid {starting_pid}): exit status" not in logs


def test_cancellation_while_waiting_starts_nothing(monkeypatch, tmp_path, capsys) -> None:
    interval_file = tmp_path / "intervals.log"
    start_file = tmp_path / "warmup-starts.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,it")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "2.0")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(start_file))
    with running_parent() as parent, ThreadPoolExecutor(max_workers=1) as pool:
        capsys.readouterr()
        startup_processes = len(_file_lines(start_file))
        first = pool.submit(_analyze, parent.stub, language="de")
        first_pid = _wait_for_analyze_start(interval_file)
        second = parent.stub.Analyze.future(_request(language="it"), timeout=60.0)
        time.sleep(0.5)
        assert second.cancel()
        first_result = first.result(timeout=15.0)
        time.sleep(0.5)
        logs = capsys.readouterr().err
        starts = _file_lines(start_file)
        first_alive = not _process_has_exited(first_pid)

    assert _model_pid(first_result) == first_pid
    assert first_alive
    assert len(starts) == startup_processes + 1
    assert starts[-1] == str(first_pid)
    assert "model process started for language 'it'" not in logs
    assert _logged_stop_pids(logs, "de", "language switch") == []
    assert _logged_stop_pids(logs, "de", "cancelled") == []


def test_expired_deadline_while_waiting_starts_nothing(monkeypatch, tmp_path, capsys) -> None:
    interval_file = tmp_path / "intervals.log"
    start_file = tmp_path / "warmup-starts.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,it")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "2.0")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(start_file))
    with running_parent() as parent, ThreadPoolExecutor(max_workers=1) as pool:
        capsys.readouterr()
        startup_processes = len(_file_lines(start_file))
        first = pool.submit(_analyze, parent.stub, language="de")
        first_pid = _wait_for_analyze_start(interval_file)
        with pytest.raises(grpc.RpcError) as error:
            parent.stub.Analyze(_request(language="it"), timeout=0.5)
        first_result = first.result(timeout=15.0)
        time.sleep(0.5)
        logs = capsys.readouterr().err
        starts = _file_lines(start_file)
        first_alive = not _process_has_exited(first_pid)

    assert error.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
    assert _model_pid(first_result) == first_pid
    assert first_alive
    assert len(starts) == startup_processes + 1
    assert starts[-1] == str(first_pid)
    assert "model process started for language 'it'" not in logs
    assert _logged_stop_pids(logs, "de", "language switch") == []
    assert _logged_stop_pids(logs, "de", "cancelled") == []


def test_completed_analysis_keeps_the_model_process(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    server = NlpServer(model_process_command=STUB_COMMAND)
    port = server.start("127.0.0.1:0")
    address = f"127.0.0.1:{port}"
    try:
        capsys.readouterr()
        with grpc.insecure_channel(address) as channel:
            stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            first = _analyze(stub)
        first_pid = _model_pid(first)
        with grpc.insecure_channel(address) as channel:
            stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            second = _analyze(stub)
        second_pid = _model_pid(second)
        logs = capsys.readouterr().err
        assert first_pid == second_pid
        assert not _process_has_exited(second_pid)
        assert f"model process stopped for language 'de' (pid {first_pid})" not in logs
    finally:
        server.stop()


def test_idle_model_process_is_stopped_and_started_again(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent(idle_limit_seconds=1.0) as parent:
        capsys.readouterr()
        first = _analyze(parent.stub)
        first_pid = _model_pid(first)
        assert _wait_until_exited(first_pid, timeout=5.0)
        logs = ""
        deadline = time.monotonic() + 5.0
        while _logged_stop_pids(logs, "de", "idle") != [first_pid] and time.monotonic() < deadline:
            logs += capsys.readouterr().err
            time.sleep(0.01)
        second = _analyze(parent.stub)
        second_pid = _model_pid(second)
        second_logs = capsys.readouterr().err
        assert second_pid != first_pid
        assert not _process_has_exited(second_pid)

    assert _logged_stop_pids(logs, "de", "idle") == [first_pid]
    assert f"model process started for language 'de' (pid {second_pid})" in second_logs


def test_analysis_longer_than_the_idle_limit_is_not_stopped(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "1.0")
    with running_parent(idle_limit_seconds=0.4) as parent:
        capsys.readouterr()
        corpus = _analyze(parent.stub)
        pid = _model_pid(corpus)
        logs = capsys.readouterr().err
        alive = not _process_has_exited(pid)

    assert alive
    assert _logged_stop_pids(logs, "de", "idle") == []


def test_a_new_analysis_restarts_the_idle_limit(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent(idle_limit_seconds=1.0) as parent:
        first = _analyze(parent.stub)
        pid = _model_pid(first)
        time.sleep(0.6)
        second = _analyze(parent.stub)
        assert _model_pid(second) == pid
        time.sleep(0.6)
        alive = not _process_has_exited(pid)
        assert _wait_until_exited(pid, timeout=5.0)

    assert alive


def test_a_second_analysis_past_the_first_idle_deadline_keeps_the_model_process(
    monkeypatch, capsys
) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "0.8")
    with running_parent(idle_limit_seconds=1.0) as parent:
        capsys.readouterr()
        first = _analyze(parent.stub)
        pid = _model_pid(first)
        time.sleep(0.5)
        second = _analyze(parent.stub)
        assert _model_pid(second) == pid
        alive = not _process_has_exited(pid)
        logs = capsys.readouterr().err

    assert alive
    assert _logged_stop_pids(logs, "de", "idle") == []


def test_rejected_analysis_resets_the_idle_limit(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent(idle_limit_seconds=1.0) as parent:
        capsys.readouterr()
        first = _analyze(parent.stub)
        pid = _model_pid(first)
        time.sleep(0.65)
        with pytest.raises(grpc.RpcError) as error:
            _analyze(parent.stub, language=" XX ")
        time.sleep(0.65)
        alive = not _process_has_exited(pid)
        assert alive
        assert _wait_until_exited(pid, timeout=5.0)
        deadline = time.monotonic() + 5.0
        logs = ""
        while _logged_stop_pids(logs, "de", "idle") != [pid] and time.monotonic() < deadline:
            logs += capsys.readouterr().err
            time.sleep(0.01)

    assert error.value.code() == grpc.StatusCode.FAILED_PRECONDITION
    assert error.value.details() == "language 'xx' is not configured"
    assert _logged_stop_pids(logs, "de", "idle") == [pid]


def test_rejection_while_the_idle_timer_is_armed_keeps_the_model_process(
    monkeypatch, capsys
) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent(idle_limit_seconds=1.0) as parent:
        capsys.readouterr()
        first = _analyze(parent.stub)
        pid = _model_pid(first)
        time.sleep(0.8)
        with pytest.raises(grpc.RpcError):
            _analyze(parent.stub, language=" XX ")
        time.sleep(0.4)
        alive = not _process_has_exited(pid)
        assert alive
        assert _wait_until_exited(pid, timeout=5.0)
        deadline = time.monotonic() + 5.0
        logs = ""
        while _logged_stop_pids(logs, "de", "idle") != [pid] and time.monotonic() < deadline:
            logs += capsys.readouterr().err
            time.sleep(0.01)

    assert _logged_stop_pids(logs, "de", "idle") == [pid]


def test_capabilities_do_not_keep_the_model_process_alive(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent(idle_limit_seconds=0.5) as parent:
        capsys.readouterr()
        first = _analyze(parent.stub)
        pid = _model_pid(first)
        deadline = time.monotonic() + 5.0
        while time.monotonic() < deadline and not _process_has_exited(pid):
            parent.stub.GetCapabilities(normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=1.0)
            time.sleep(0.05)
        exited = _process_has_exited(pid)
        logs = ""
        while _logged_stop_pids(logs, "de", "idle") != [pid] and time.monotonic() < deadline:
            logs += capsys.readouterr().err
            time.sleep(0.01)

    assert exited
    assert _logged_stop_pids(logs, "de", "idle") == [pid]


@pytest.mark.parametrize(
    ("value", "expected"),
    [
        (None, 300),
        ("60", 60),
        (" 60 ", 60),
        ("10000000000", 10000000000),
        ("", None),
        ("   ", None),
        ("0", None),
        ("-1", None),
        ("1.5", None),
        ("5m", None),
        ("+60", None),
        ("9" * 5000, None),
    ],
)
def test_idle_seconds_setting(value: str | None, expected: int | None) -> None:
    if expected is not None:
        parsed = parse_idle_seconds(value)
        assert parsed == expected
        assert isinstance(parsed, int)
        return

    with pytest.raises(ValueError, match="MOUSEION_NLP_IDLE_SECONDS") as error:
        parse_idle_seconds(value)
    assert repr(value) in str(error.value)


def test_large_idle_limit_does_not_overflow_the_idle_watcher(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("MOUSEION_NLP_IDLE_SECONDS", "10000000000")
    server = NlpServer(model_process_command=STUB_COMMAND)
    port = server.start("127.0.0.1:0")
    address = f"127.0.0.1:{port}"
    try:
        with grpc.insecure_channel(address) as channel:
            stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            pid = _model_pid(_analyze(stub))
        time.sleep(0.2)
        watcher = server._idle_thread
        assert watcher is not None
        assert watcher.is_alive()
        assert not _process_has_exited(pid)
    finally:
        server.stop()
    logs = capsys.readouterr().err
    assert _logged_stop_pids(logs, "de", "idle") == []


def test_invalid_idle_seconds_stops_the_server_before_the_startup_check(
    monkeypatch, tmp_path
) -> None:
    start_file = tmp_path / "warmup-starts.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("MOUSEION_NLP_IDLE_SECONDS", "5m")
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(start_file))

    with pytest.raises(ValueError, match="MOUSEION_NLP_IDLE_SECONDS") as error:
        NlpServer(model_process_command=STUB_COMMAND)

    assert repr("5m") in str(error.value)
    assert not start_file.exists()


def test_explicit_idle_limit_bypasses_the_setting(monkeypatch) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("MOUSEION_NLP_IDLE_SECONDS", "5m")
    server = NlpServer(model_process_command=STUB_COMMAND, idle_limit_seconds=60)
    server.stop()


def test_named_entity_recognition_is_advertised_only_for_german_italian_and_french() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "de,it,fr,el"}, clear=True):
        descriptors = configured_languages()

    features = {descriptor.language: descriptor.supported_features for descriptor in descriptors}
    assert features == {
        "de": ("tokenize", "pos", "lemma", "depparse", "ner"),
        "it": ("tokenize", "pos", "lemma", "depparse", "ner"),
        "fr": ("tokenize", "pos", "lemma", "depparse", "ner"),
        "el": ("tokenize", "pos", "lemma", "depparse"),
    }


def test_configured_languages_supports_legacy_setting() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGE": "it"}, clear=True):
        assert [descriptor.language for descriptor in configured_languages()] == ["it"]


def test_configured_languages_defaults_to_german_when_the_setting_is_empty() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": ""}, clear=True):
        assert [descriptor.language for descriptor in configured_languages()] == ["de"]


def test_configured_languages_do_not_load_stanza() -> None:
    """Reading configured languages in a fresh interpreter must not load models."""
    script = "\n".join(
        [
            "import os",
            "import sys",
            "os.environ['MOUSEION_NLP_WARM_LANGUAGES'] = 'de,el,fr,it'",
            "from mouseion_nlp.languages import configured_languages",
            "assert [d.language for d in configured_languages()] == ['de', 'el', 'fr', 'it']",
            "leaked = [m for m in ('stanza', 'torch', 'transformers') if m in sys.modules]",
            "assert not leaked, leaked",
        ]
    )

    result = subprocess.run(  # noqa: S603 -- fixed argv, literal script
        [sys.executable, "-c", script], capture_output=True, text=True, check=False
    )

    assert result.returncode == 0, result.stderr


def test_configured_languages_name_the_supported_languages() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "de,el,fr,it,es"}, clear=True):
        descriptors = configured_languages()

    assert {descriptor.language: descriptor.display_name for descriptor in descriptors} == {
        "de": "German",
        "el": "Greek",
        "fr": "French",
        "it": "Italian",
        "es": "es",
    }


def test_killed_parent_during_blocked_warmup_stops_model_process(monkeypatch, tmp_path) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    start_file = tmp_path / "warmup-starts.log"
    block_file = tmp_path / "block-warmup"
    block_file.touch()
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(start_file))
    monkeypatch.setenv("STUB_WARMUP_BLOCK_FILE", str(block_file))
    with _parent_subprocess(tmpdir) as process:
        pid = int(_wait_for_file_lines(start_file, 1, timeout=10.0)[0])
        try:
            assert process.poll() is None
            process.kill()
            process.wait(timeout=5)
            assert _wait_until_exited(pid, timeout=5.0)
        finally:
            if not _process_has_exited(pid):
                os.kill(pid, signal.SIGKILL)


def test_killed_parent_during_analysis_stops_model_process(monkeypatch, tmp_path) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    interval_file = tmp_path / "intervals.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "60")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    with running_parent_subprocess(str(tmpdir)) as parent:
        future = parent.stub.Analyze.future(_request(), timeout=60.0)
        pid = _wait_for_analyze_start(interval_file)
        assert parent.process is not None
        try:
            assert not _process_has_exited(pid)
            parent.process.kill()
            parent.process.wait(timeout=5)
            assert _wait_until_exited(pid, timeout=5.0)
        finally:
            future.cancel()
            if not _process_has_exited(pid):
                os.kill(pid, signal.SIGKILL)


def test_listening_line_is_the_first_merged_output_line(monkeypatch, tmp_path) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    env = os.environ.copy()
    env["TMPDIR"] = str(tmpdir)
    env["MOUSEION_NLP_ADDR"] = "127.0.0.1:0"
    process = subprocess.Popen(  # noqa: S603 -- fixed argv
        [sys.executable, "-c", SUBPROCESS_RUNNER, *STUB_COMMAND],
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        env=env,
    )
    try:
        assert process.stdout is not None
        ready, _, _ = select.select([process.stdout], [], [], 20.0)
        if not ready:
            output, _ = process.communicate(timeout=5)
            raise AssertionError(f"parent printed no listening line: {output}")
        first_line = process.stdout.readline().rstrip("\n")
    finally:
        process.terminate()
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()
        if process.stdout is not None:
            process.stdout.close()
    assert first_line.startswith("mouseion NLP gRPC server listening on "), first_line


def test_startup_check_times_out_when_get_capabilities_stalls(
    monkeypatch, tmp_path, capsys
) -> None:
    block_file = tmp_path / "block-capabilities"
    block_file.touch()
    marker_file = tmp_path / "capabilities-starts.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,it")
    monkeypatch.setenv("STUB_GET_CAPABILITIES_BLOCK_FILE", str(block_file))
    monkeypatch.setenv("STUB_GET_CAPABILITIES_BLOCK_LANGUAGES", "de")
    monkeypatch.setenv("STUB_GET_CAPABILITIES_START_FILE", str(marker_file))
    monkeypatch.setattr("mouseion_nlp.server.MODEL_PROCESS_START_TIMEOUT_SECONDS", 1.5)
    with running_parent() as parent:
        response = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5.0
        )
        logs = capsys.readouterr().err

    capabilities = {item.language: item for item in response.languages}
    assert list(capabilities) == ["de", "it"]
    german = capabilities["de"]
    assert not german.ready
    assert (
        german.model_version,
        german.normalization_profile,
        german.normalization_version,
        german.native_tag_scheme,
    ) == ("", "", "", "")
    assert capabilities["it"].ready
    de_pid = int(marker_file.read_text(encoding="utf-8").splitlines()[0].split()[0])
    assert _logged_stop_pids(logs, "de", "not ready") == [de_pid]
    assert _wait_until_exited(de_pid, timeout=2.0)
    assert "model process started for language 'it'" in logs


def test_sigterm_during_startup_capability_check_exits_promptly(monkeypatch, tmp_path) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    block_file = tmp_path / "block-capabilities"
    block_file.touch()
    capability_file = tmp_path / "capabilities-starts.log"
    warmup_file = tmp_path / "warmup-starts.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de,it")
    monkeypatch.setenv("STUB_GET_CAPABILITIES_BLOCK_FILE", str(block_file))
    monkeypatch.setenv("STUB_GET_CAPABILITIES_BLOCK_LANGUAGES", "de")
    monkeypatch.setenv("STUB_GET_CAPABILITIES_START_FILE", str(capability_file))
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(warmup_file))
    with _parent_subprocess(tmpdir) as process:
        lines = _wait_for_file_lines(capability_file, 1, timeout=10.0)
        pid = int(lines[0].split()[0])
        temp_dir = _parent_temp_dir(tmpdir)
        started = time.monotonic()
        process.send_signal(signal.SIGTERM)
        try:
            _stdout, stderr = process.communicate(timeout=8.0)
        finally:
            if not _process_has_exited(pid):
                os.kill(pid, signal.SIGKILL)
        elapsed = time.monotonic() - started
        returncode = process.returncode
        temp_dir_exists = temp_dir.exists()

    assert elapsed < 8.0
    assert returncode == 0
    assert _wait_until_exited(pid, timeout=5.0)
    assert not temp_dir_exists
    assert _file_lines(warmup_file) == [str(pid)]
    assert _logged_stop_pids(stderr, "de", "shutdown") == [pid]
    assert _logged_stop_pids(stderr, "de", "startup check") == []


def test_stop_waits_for_a_spawn_in_progress_and_reaps_the_child(monkeypatch, tmp_path) -> None:
    created: list[Path] = []
    real_mkdtemp = tempfile.mkdtemp

    def fake_mkdtemp(prefix: str) -> str:
        path = Path(real_mkdtemp(prefix=prefix))
        created.append(path)
        return str(path)

    monkeypatch.setattr("mouseion_nlp.server.tempfile.mkdtemp", fake_mkdtemp)
    start_file = tmp_path / "warmup-starts.log"
    block_file = tmp_path / "block-warmup"
    block_file.touch()
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_WARMUP_START_FILE", str(start_file))
    monkeypatch.setenv("STUB_WARMUP_BLOCK_FILE", str(block_file))
    server = NlpServer(model_process_command=STUB_COMMAND, idle_limit_seconds=60)
    errors: list[BaseException] = []

    def run_start() -> None:
        try:
            server.start("127.0.0.1:0")
        except BaseException as error:  # noqa: BLE001 - shutdown interrupts startup
            errors.append(error)

    thread = threading.Thread(target=run_start, daemon=True)
    thread.start()
    pid: int | None = None
    try:
        pid = int(_wait_for_file_lines(start_file, 1, timeout=10.0)[0])
        started = time.monotonic()
        server.stop()
        elapsed = time.monotonic() - started
        thread.join(timeout=5.0)
        assert elapsed < 5.0
        assert not thread.is_alive()
        assert _wait_until_exited(pid, timeout=2.0)
        assert created
        assert not created[0].exists()
        assert len(errors) == 1
        assert type(errors[0]).__name__ == "_ShutdownRequestedError"
    finally:
        if pid is not None and not _process_has_exited(pid):
            os.kill(pid, signal.SIGKILL)
        if thread.is_alive():
            server.stop()


def test_long_tmpdir_falls_back_to_a_short_private_temp_root(monkeypatch, tmp_path) -> None:
    long_root = tmp_path / ("long-" + "x" * 60) / ("y" * 60)
    long_root.mkdir(parents=True)
    monkeypatch.setattr(tempfile, "tempdir", str(long_root))
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    with running_parent() as parent:
        assert parent.server is not None
        corpus = _analyze(parent.stub)
        pid = _model_pid(corpus)
        temp_dir = parent.server._temp_dir
        assert temp_dir is not None
        assert len(os.fsencode(os.path.join(temp_dir, "1.sock"))) <= 107
        assert not Path(temp_dir).is_relative_to(long_root)
        assert not _process_has_exited(pid)
    assert not Path(temp_dir).exists()
    assert list(long_root.iterdir()) == []


def test_temp_directory_cleanup_failure_is_logged(monkeypatch, capsys) -> None:
    created: list[Path] = []
    original_rmtree = shutil.rmtree
    real_mkdtemp = tempfile.mkdtemp

    def fake_mkdtemp(prefix: str) -> str:
        path = Path(real_mkdtemp(prefix=prefix))
        created.append(path)
        return str(path)

    monkeypatch.setattr("mouseion_nlp.server.tempfile.mkdtemp", fake_mkdtemp)
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    server = NlpServer(model_process_command=STUB_COMMAND, idle_limit_seconds=60)
    try:
        server.start("127.0.0.1:0")
        capsys.readouterr()

        def failing_rmtree(path: os.PathLike[str] | str) -> None:
            raise OSError(f"busy: {path}")

        monkeypatch.setattr("mouseion_nlp.server.shutil.rmtree", failing_rmtree)
        server.stop()
    finally:
        if created and created[0].exists():
            original_rmtree(created[0])
    stderr = capsys.readouterr().err
    assert f"failed to remove temporary directory {created[0]}:" in stderr


def test_get_capabilities_answers_while_many_analyze_calls_wait(monkeypatch, tmp_path) -> None:
    interval_file = tmp_path / "intervals.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "1.5")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    with running_parent() as parent:
        future_list = []
        try:
            future_list.append(parent.stub.Analyze.future(_request(), timeout=30.0))
            _wait_for_analyze_start(interval_file)
            for _ in range(40):
                future_list.append(parent.stub.Analyze.future(_request(), timeout=30.0))
            time.sleep(0.3)
            started = time.monotonic()
            response = parent.stub.GetCapabilities(
                normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=2.0
            )
            elapsed = time.monotonic() - started
        finally:
            for future in future_list:
                future.cancel()
        assert elapsed < 2.0
        assert [item.language for item in response.languages] == ["de"]


def test_get_capabilities_answers_while_cancelled_model_process_delays_termination(
    monkeypatch, tmp_path
) -> None:
    interval_file = tmp_path / "intervals.log"
    marker_file = tmp_path / "sigterm-received.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_SLEEP_SECONDS", "60")
    monkeypatch.setenv("STUB_ANALYZE_INTERVAL_FILE", str(interval_file))
    monkeypatch.setenv("STUB_SIGTERM_DELAY_SECONDS", "1.5")
    monkeypatch.setenv("STUB_SIGTERM_MARKER_FILE", str(marker_file))
    with running_parent() as parent:
        future = parent.stub.Analyze.future(_request(), timeout=60.0)
        pid = _wait_for_analyze_start(interval_file)
        assert future.cancel()
        _wait_for_file_lines(marker_file, 1, timeout=5.0)
        started = time.monotonic()
        response = parent.stub.GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=1.0
        )
        elapsed = time.monotonic() - started
        assert [item.language for item in response.languages] == ["de"]
        assert elapsed < 1.0
        assert _wait_until_exited(pid, timeout=5.0)


def test_successive_signals_during_teardown_exit_cleanly(monkeypatch, tmp_path) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    marker_file = tmp_path / "sigterm-received.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_SIGTERM_DELAY_SECONDS", "1.0")
    monkeypatch.setenv("STUB_SIGTERM_MARKER_FILE", str(marker_file))
    with running_parent_subprocess(str(tmpdir)) as parent:
        model_pid = _model_pid(_analyze(parent.stub))
        temp_dir = _parent_temp_dir(tmpdir)
        marker_file.unlink(missing_ok=True)
        assert parent.process is not None
        started = time.monotonic()
        parent.process.send_signal(signal.SIGTERM)
        _wait_for_file_lines(marker_file, 1, timeout=5.0)
        assert _file_lines(marker_file) == [str(model_pid)]
        parent.process.send_signal(signal.SIGINT)
        try:
            _stdout, stderr = parent.process.communicate(timeout=8.0)
        finally:
            if not _process_has_exited(model_pid):
                os.kill(model_pid, signal.SIGKILL)
        elapsed = time.monotonic() - started
        returncode = parent.process.returncode
        temp_dir_exists = temp_dir.exists()

    assert elapsed < 8.0
    assert returncode == 0
    assert _wait_until_exited(model_pid, timeout=5.0)
    assert not temp_dir_exists
    assert _logged_stop_pids(stderr, "de", "shutdown") == [model_pid]
    assert f"(pid {model_pid}): exit status" not in stderr


def test_sigterm_during_unavailable_wait_does_not_report_a_crash(monkeypatch, tmp_path) -> None:
    tmpdir = tmp_path / "tmpdir"
    tmpdir.mkdir()
    marker_file = tmp_path / "unavailable-starts.log"
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    monkeypatch.setenv("STUB_ANALYZE_UNAVAILABLE_DELAY_SECONDS", "0.2")
    monkeypatch.setenv("STUB_ANALYZE_UNAVAILABLE_START_FILE", str(marker_file))
    with running_parent_subprocess(str(tmpdir)) as parent:
        future = parent.stub.Analyze.future(_request(), timeout=15.0)
        pid = int(_wait_for_file_lines(marker_file, 1, timeout=10.0)[0])
        temp_dir = _parent_temp_dir(tmpdir)
        time.sleep(0.4)
        assert parent.process is not None
        started = time.monotonic()
        parent.process.send_signal(signal.SIGTERM)
        try:
            _stdout, stderr = parent.process.communicate(timeout=8.0)
        finally:
            if not _process_has_exited(pid):
                os.kill(pid, signal.SIGKILL)
        elapsed = time.monotonic() - started
        returncode = parent.process.returncode
        temp_dir_exists = temp_dir.exists()
        rpc_error = None
        try:
            future.result(timeout=5.0)
        except grpc.RpcError as error:
            rpc_error = error
        finally:
            future.cancel()

    assert elapsed < 4.0
    assert returncode == 0
    assert _wait_until_exited(pid, timeout=5.0)
    assert not temp_dir_exists
    assert rpc_error is not None
    assert rpc_error.code() != grpc.StatusCode.INTERNAL
    assert "exited with status" not in (rpc_error.details() or "")
    assert _logged_stop_pids(stderr, "de", "shutdown") == [pid]
    assert _logged_stop_pids(stderr, "de", "unavailable") == []
    assert f"(pid {pid}): exit status" not in stderr


def test_shutdown_logs_an_already_dead_model_process_as_exit_status(monkeypatch, capsys) -> None:
    monkeypatch.setenv("MOUSEION_NLP_WARM_LANGUAGES", "de")
    server = NlpServer(model_process_command=STUB_COMMAND, idle_limit_seconds=60)
    port = server.start("127.0.0.1:0")
    address = f"127.0.0.1:{port}"
    try:
        with grpc.insecure_channel(address) as channel:
            stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            pid = _model_pid(_analyze(stub))
        os.kill(pid, signal.SIGKILL)
        assert _wait_until_exited(pid, timeout=5.0)
        capsys.readouterr()
        server.stop()
    finally:
        server.stop()
    logs = capsys.readouterr().err
    assert _logged_stop_pids(logs, "de", "exit status -9") == [pid]
    assert _logged_stop_pids(logs, "de", "shutdown") == []


def test_cancel_and_completion_arbitration() -> None:
    process = object()

    completed_call = _AnalysisCall()
    assert completed_call.attach(process)  # type: ignore[arg-type]
    assert completed_call.cancel() is process
    assert completed_call.complete(normal=True) is False
    assert completed_call.begin_cancel_stop() is False

    failed_call = _AnalysisCall()
    assert failed_call.attach(process)  # type: ignore[arg-type]
    assert failed_call.cancel() is process
    assert failed_call.complete(normal=False) is True
    assert failed_call.begin_cancel_stop() is True
    failed_call.finish_cancel_stop()
    failed_call.wait_for_cancel_stop()
