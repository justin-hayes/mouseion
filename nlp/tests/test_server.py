import os
import subprocess
import sys
from unittest.mock import patch

import grpc
import pytest
from mouseion.v1 import normalized_corpus_pb2, normalized_corpus_pb2_grpc

from mouseion_nlp.server import (
    AnalyzerServicer,
    configured_languages,
    create_server,
    warm_configured_languages,
)


class StubProducer:
    def model_version(self, language):
        return {
            "de": "de-fixture-1",
            "el": "el-fixture-accurate",
            "fr": "fr-fixture-combined",
            "it": "it-fixture-2",
        }[language]

    def normalization_identity(self, language):
        return f"{language}-profile", "7"

    def native_tag_scheme(self, language):
        return {"de": "stts", "el": "gdt", "fr": "", "it": "isdt"}[language]

    def warmup(self, language):
        assert language in {"de", "el", "fr", "it"}

    def analyze(self, text, language, document):
        assert (text, language) == ("Goethe", "de")
        assert (document.id, document.source_identifier, document.title) == (
            "document-1",
            "opds:1",
            "Faust",
        )
        return normalized_corpus_pb2.NormalizedCorpus(
            schema_version="1.1.0",
            language=language,
            source_documents=[
                normalized_corpus_pb2.SourceDocument(id=document.id, title=document.title)
            ],
        )


def test_serving_import_turns_on_hugging_face_offline_mode_before_transformers_loads() -> None:
    """Importing the serving module must switch offline mode on before Stanza.

    ``huggingface_hub`` resolves its offline flag once, when it is imported, so
    setting the environment in ``serve()`` would be too late. A fresh process
    imports the serving module and then checks the flag huggingface_hub
    captured, which is True only if the environment was set first.
    """
    script = "\n".join(
        [
            "import os",
            "os.environ.pop('HF_HUB_OFFLINE', None)",
            "os.environ.pop('TRANSFORMERS_OFFLINE', None)",
            "import mouseion_nlp.server",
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
    serving module overrides the flag; provisioning imports ``languages``
    instead and keeps network access. A fresh process sets both flags to "0"
    before the import, then checks what huggingface_hub captured.
    """
    script = "\n".join(
        [
            "import os",
            "os.environ['HF_HUB_OFFLINE'] = '0'",
            "os.environ['TRANSFORMERS_OFFLINE'] = '0'",
            "import mouseion_nlp.server",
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
    server = create_server(StubProducer())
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
    finally:
        server.stop(None).wait()


def test_analyze_aborts_and_raises_when_the_producer_fails() -> None:
    class FailingProducer(StubProducer):
        def analyze(self, *_args, **_kwargs):
            raise RuntimeError("model failed")

    class FakeContext:
        def __init__(self) -> None:
            self.aborted = []

        def abort(self, code, details) -> None:
            self.aborted.append((code, details))

    servicer = AnalyzerServicer(FailingProducer())
    context = FakeContext()
    request = normalized_corpus_pb2.AnalyzeRequest(
        language="de",
        document_text="Goethe",
        source_document=normalized_corpus_pb2.SourceDocument(id="document-1"),
    )

    with pytest.raises(RuntimeError, match="model failed"):
        servicer.Analyze(request, context)  # type: ignore[arg-type]
    assert context.aborted == [(grpc.StatusCode.INTERNAL, "analysis failed: model failed")]


def test_grpc_server_reports_language_capabilities() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "it, de, it"}, clear=False):
        server = create_server(StubProducer())
    server._servicer.warmup("de")
    server._servicer.warmup("it")
    port = server.add_insecure_port("127.0.0.1:0")
    server.start()
    try:
        with grpc.insecure_channel(f"127.0.0.1:{port}") as channel:
            stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            response = stub.GetCapabilities(normalized_corpus_pb2.GetCapabilitiesRequest())
        assert [capability.language for capability in response.languages] == ["de", "it"]
        german, italian = response.languages
        assert (german.display_name, german.model_version, german.ready) == (
            "German",
            "de-fixture-1",
            True,
        )
        assert german.supported_features == ["tokenize", "pos", "lemma", "depparse", "ner"]
        assert (german.normalization_profile, german.normalization_version) == ("de-profile", "7")
        assert german.native_tag_scheme == "stts"
        assert italian.supported_features == ["tokenize", "pos", "lemma", "depparse", "ner"]
        assert italian.native_tag_scheme == "isdt"
        assert (italian.display_name, italian.model_version, italian.ready) == (
            "Italian",
            "it-fixture-2",
            True,
        )
    finally:
        server.stop(None).wait()


def test_french_language_reports_no_native_tag_scheme() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "fr"}, clear=True):
        servicer = AnalyzerServicer(StubProducer())
    servicer.warmup("fr")

    capability = servicer.GetCapabilities(None, None).languages[0]
    assert capability.native_tag_scheme == ""


def test_modern_greek_language_reports_the_gdt_native_tag_scheme() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "el"}, clear=True):
        servicer = AnalyzerServicer(StubProducer())
    servicer.warmup("el")

    capability = servicer.GetCapabilities(None, None).languages[0]
    assert capability.native_tag_scheme == "gdt"


def test_unready_language_reports_no_normalization_identity(capsys) -> None:
    class FailingProducer(StubProducer):
        def warmup(self, language):
            raise RuntimeError("model unavailable")

    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "de"}, clear=True):
        servicer = AnalyzerServicer(FailingProducer())
    warm_configured_languages(servicer)

    capability = servicer.GetCapabilities(None, None).languages[0]
    assert not capability.ready
    assert (capability.normalization_profile, capability.normalization_version) == ("", "")
    assert capability.native_tag_scheme == ""
    assert "model unavailable" in capsys.readouterr().err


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


def test_warmup_failure_does_not_mark_another_language_ready(capsys) -> None:
    class PartiallyFailingProducer(StubProducer):
        def warmup(self, language):
            if language == "de":
                raise RuntimeError("model unavailable")

    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "de,it"}, clear=True):
        servicer = AnalyzerServicer(PartiallyFailingProducer())
    warm_configured_languages(servicer)

    capabilities = servicer.GetCapabilities(None, None).languages
    assert [(item.language, item.ready) for item in capabilities] == [("de", False), ("it", True)]
    assert capabilities[0].model_version == ""
    assert capabilities[1].model_version == "it-fixture-2"
    assert (
        "failed to warm Stanza pipeline for language 'de': model unavailable"
        in capsys.readouterr().err
    )


def test_greek_capability_uses_public_features_and_accurate_model_version() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "el"}, clear=True):
        servicer = AnalyzerServicer(StubProducer())

    servicer.warmup("el")
    capability = servicer.GetCapabilities(None, None).languages[0]

    assert (capability.language, capability.display_name, capability.model_version) == (
        "el",
        "Greek",
        "el-fixture-accurate",
    )
    assert capability.supported_features == ["tokenize", "pos", "lemma", "depparse"]
    assert capability.ready


def test_greek_warmup_failure_preserves_other_ready_languages(capsys) -> None:
    class GreekFailingProducer(StubProducer):
        def warmup(self, language):
            if language == "el":
                raise RuntimeError("GreekBERT unavailable")
            super().warmup(language)

    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "de,el,it"}, clear=True):
        servicer = AnalyzerServicer(GreekFailingProducer())

    warm_configured_languages(servicer)
    capabilities = {
        capability.language: capability
        for capability in servicer.GetCapabilities(None, None).languages
    }

    assert capabilities["de"].ready
    assert not capabilities["el"].ready
    assert capabilities["it"].ready
    assert capabilities["el"].model_version == ""
    assert "GreekBERT unavailable" in capsys.readouterr().err


def test_french_capability_uses_public_features_and_combined_model_version() -> None:
    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "fr"}, clear=True):
        servicer = AnalyzerServicer(StubProducer())

    servicer.warmup("fr")
    capability = servicer.GetCapabilities(None, None).languages[0]

    assert (capability.language, capability.display_name, capability.model_version) == (
        "fr",
        "French",
        "fr-fixture-combined",
    )
    assert capability.supported_features == ["tokenize", "pos", "lemma", "depparse", "ner"]
    assert capability.ready


def test_french_warmup_failure_preserves_other_ready_languages(capsys) -> None:
    class FrenchFailingProducer(StubProducer):
        def warmup(self, language):
            if language == "fr":
                raise RuntimeError("French model unavailable")
            super().warmup(language)

    with patch.dict(os.environ, {"MOUSEION_NLP_WARM_LANGUAGES": "de,it,el,fr"}, clear=True):
        servicer = AnalyzerServicer(FrenchFailingProducer())

    warm_configured_languages(servicer)
    capabilities = {
        capability.language: capability
        for capability in servicer.GetCapabilities(None, None).languages
    }

    assert capabilities["de"].ready
    assert capabilities["it"].ready
    assert capabilities["el"].ready
    assert not capabilities["fr"].ready
    assert capabilities["fr"].model_version == ""
    assert "French model unavailable" in capsys.readouterr().err
