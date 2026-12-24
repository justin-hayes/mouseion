import io
import os
import subprocess
import sys
import threading
from pathlib import Path
from types import ModuleType, SimpleNamespace

import grpc
import pytest
from mouseion.v1 import normalized_corpus_pb2, normalized_corpus_pb2_grpc
from stub_producer import StubProducer

from mouseion_nlp import model_process


class FailingProducer(StubProducer):
    def analyze(self, *_args, **_kwargs):
        raise RuntimeError("model failed")


class FakeContext:
    def __init__(self) -> None:
        self.aborted = []

    def abort(self, code, details) -> None:
        self.aborted.append((code, details))


def test_serving_import_turns_on_hugging_face_offline_mode_before_transformers_loads() -> None:
    """Importing the model-process module must switch offline mode on before Stanza.

    ``huggingface_hub`` resolves its offline flag once, when it is imported, so
    setting the environment in ``serve()`` would be too late. A fresh process
    imports the module and then checks the flag huggingface_hub captured, which
    is True only if the environment was set first.
    """
    script = "\n".join(
        [
            "import os",
            "os.environ.pop('HF_HUB_OFFLINE', None)",
            "os.environ.pop('TRANSFORMERS_OFFLINE', None)",
            "import sys",
            "import mouseion_nlp.model_process",
            "leaked = [m for m in ('mouseion_nlp.producer', 'stanza', 'torch', 'transformers') if m in sys.modules]",
            "assert not leaked, leaked",
            "import huggingface_hub.constants",
            "assert os.environ['HF_HUB_OFFLINE'] == '1'",
            "assert os.environ['TRANSFORMERS_OFFLINE'] == '1'",
            "assert huggingface_hub.constants.HF_HUB_OFFLINE is True",
            "assert huggingface_hub.constants.is_offline_mode() is True",
        ]
    )

    result = subprocess.run(  # noqa: S603 -- fixed argv, literal script
        [sys.executable, "-c", script], capture_output=True, text=True, check=False
    )

    assert result.returncode == 0, result.stderr


def test_serving_import_forces_offline_mode_over_an_explicit_opt_out() -> None:
    """An explicit HF_HUB_OFFLINE=0 must not keep serving online.

    Serving loads only the provisioned cache (ADR 0073), so importing the
    model-process module overrides the flag; provisioning imports ``languages``
    instead and keeps network access. A fresh process sets both flags to "0"
    before the import, then checks what huggingface_hub captured.
    """
    script = "\n".join(
        [
            "import os",
            "os.environ['HF_HUB_OFFLINE'] = '0'",
            "os.environ['TRANSFORMERS_OFFLINE'] = '0'",
            "import mouseion_nlp.model_process",
            "import huggingface_hub.constants",
            "assert os.environ['HF_HUB_OFFLINE'] == '1'",
            "assert os.environ['TRANSFORMERS_OFFLINE'] == '1'",
            "assert huggingface_hub.constants.HF_HUB_OFFLINE is True",
            "assert huggingface_hub.constants.is_offline_mode() is True",
        ]
    )

    result = subprocess.run(  # noqa: S603 -- fixed argv, literal script
        [sys.executable, "-c", script], capture_output=True, text=True, check=False
    )

    assert result.returncode == 0, result.stderr


def test_grpc_server_serves_a_normalized_corpus() -> None:
    server = model_process.create_server(StubProducer(), "de")
    server._servicer.warmup()
    port = server.add_insecure_port("127.0.0.1:0")
    server.start()
    try:
        with grpc.insecure_channel(f"127.0.0.1:{port}") as channel:
            stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            corpus = stub.Analyze(
                normalized_corpus_pb2.AnalyzeRequest(
                    language="de",
                    document_text="Goethe",
                    source_document=normalized_corpus_pb2.SourceDocument(
                        id="document-1", source_identifier="opds:1", title="Faust"
                    ),
                )
            )
        assert corpus.schema_version == "1.1.0"
        assert corpus.source_documents[0].id == "document-1"
        assert corpus.source_documents[0].source_identifier == "opds:1"
        assert corpus.source_documents[0].title == "Faust"
        assert corpus.sentences[0].text == "Goethe"
        assert corpus.analysis.run_id == str(os.getpid())
    finally:
        server.stop(None).wait()


def test_analyze_aborts_and_raises_when_the_producer_fails() -> None:
    servicer = model_process.AnalyzerServicer(FailingProducer(), "de")
    context = FakeContext()
    request = normalized_corpus_pb2.AnalyzeRequest(
        language="de",
        document_text="Goethe",
        source_document=normalized_corpus_pb2.SourceDocument(id="document-1"),
    )

    with pytest.raises(RuntimeError, match="model failed"):
        servicer.Analyze(request, context)  # type: ignore[arg-type]
    assert context.aborted == [(grpc.StatusCode.INTERNAL, "analysis failed: model failed")]


def test_french_language_reports_no_native_tag_scheme() -> None:
    servicer = model_process.AnalyzerServicer(StubProducer(), "fr")
    servicer.warmup()

    capability = servicer.GetCapabilities(None, None).languages[0]
    assert capability.native_tag_scheme == ""


def test_modern_greek_language_reports_the_gdt_native_tag_scheme() -> None:
    servicer = model_process.AnalyzerServicer(StubProducer(), "el")
    servicer.warmup()

    capability = servicer.GetCapabilities(None, None).languages[0]
    assert capability.native_tag_scheme == "gdt"


def test_unready_language_reports_no_normalization_identity() -> None:
    class UnavailableProducer(StubProducer):
        def warmup(self, language):
            raise RuntimeError("model unavailable")

    servicer = model_process.AnalyzerServicer(UnavailableProducer(), "de")
    with pytest.raises(RuntimeError, match="model unavailable"):
        servicer.warmup()

    capability = servicer.GetCapabilities(None, None).languages[0]
    assert not capability.ready
    assert (capability.normalization_profile, capability.normalization_version) == ("", "")
    assert capability.native_tag_scheme == ""
    assert capability.model_version == ""


def test_greek_capability_uses_public_features_and_accurate_model_version() -> None:
    servicer = model_process.AnalyzerServicer(StubProducer(), "el")
    servicer.warmup()
    capability = servicer.GetCapabilities(None, None).languages[0]

    assert (capability.language, capability.display_name, capability.model_version) == (
        "el",
        "Greek",
        "el-fixture-accurate",
    )
    assert capability.supported_features == ["tokenize", "pos", "lemma", "depparse"]
    assert capability.ready


def test_french_capability_uses_public_features_and_combined_model_version() -> None:
    servicer = model_process.AnalyzerServicer(StubProducer(), "fr")
    servicer.warmup()
    capability = servicer.GetCapabilities(None, None).languages[0]

    assert (capability.language, capability.display_name, capability.model_version) == (
        "fr",
        "French",
        "fr-fixture-combined",
    )
    assert capability.supported_features == ["tokenize", "pos", "lemma", "depparse", "ner"]
    assert capability.ready


def test_model_process_exits_when_loading_fails(tmp_path, capsys) -> None:
    class UnavailableProducer(StubProducer):
        def warmup(self, language):
            raise RuntimeError("de model unavailable")

    assert model_process.serve(str(tmp_path / "in-process.sock"), "de", UnavailableProducer()) == 1
    assert "de model unavailable" in capsys.readouterr().err

    socket_path = tmp_path / "model.sock"
    env = os.environ.copy()
    env["STUB_WARMUP_FAIL_LANGUAGES"] = "de"
    process = subprocess.Popen(  # noqa: S603 -- fixed argv
        [
            sys.executable,
            str(Path(__file__).with_name("stub_model_process.py")),
            str(socket_path),
            "de",
        ],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
        env=env,
    )
    try:
        process.wait(timeout=10)
        _stdout, stderr = process.communicate(timeout=5)
    finally:
        if process.poll() is None:
            process.kill()
            process.wait()
        if process.stdin is not None:
            process.stdin.close()
    assert process.returncode == 1
    assert "de model unavailable" in stderr
    assert not socket_path.exists()


def test_eof_watchdog_calls_its_action_without_exiting_pytest(monkeypatch) -> None:
    calls = []
    seen = threading.Event()

    def action() -> None:
        calls.append("eof")
        seen.set()

    monkeypatch.setattr(sys, "stdin", SimpleNamespace(buffer=io.BytesIO(b"")))
    eof = model_process.arm_eof_exit(action)

    assert seen.wait(timeout=2.0)
    assert eof.is_set()
    assert calls == ["eof"]


def test_serve_stops_when_stdin_reaches_eof(tmp_path, monkeypatch) -> None:
    monkeypatch.setattr(sys, "stdin", SimpleNamespace(buffer=io.BytesIO(b"")))
    socket_path = tmp_path / "model.sock"

    assert model_process.serve(str(socket_path), "de", StubProducer()) == 0


def test_main_reports_usage_without_arguments(capsys) -> None:
    assert model_process.main([]) == 2
    assert "usage:" in capsys.readouterr().err


def test_main_loads_the_producer_and_serves(monkeypatch) -> None:
    order = []

    class FakeProducer:
        def __init__(self) -> None:
            order.append("producer")

    fake_producer = ModuleType("mouseion_nlp.producer")
    fake_producer.Producer = FakeProducer  # type: ignore[attr-defined]
    monkeypatch.setitem(sys.modules, "mouseion_nlp.producer", fake_producer)
    calls = []

    def fake_arm() -> None:
        order.append("armed")

    def fake_serve(socket_path, language, producer):
        calls.append((socket_path, language, producer))
        return 0

    monkeypatch.setattr(model_process, "arm_eof_exit", fake_arm)
    monkeypatch.setattr(model_process, "serve", fake_serve)

    assert model_process.main(["model.sock", "de"]) == 0
    assert order == ["armed", "producer"]
    assert [(socket_path, language) for socket_path, language, _ in calls] == [("model.sock", "de")]
    assert calls[0][2] is not None
