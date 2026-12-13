from __future__ import annotations

import importlib.util
import json
import sys
from pathlib import Path

import pytest

from mouseion_nlp.producer import load_french_compound_headwords


def load_script():
    path = Path(__file__).parents[1] / "scripts" / "derive_french_compound_headwords.py"
    spec = importlib.util.spec_from_file_location("derive_french_compound_headwords", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def item(word: str, pos: str, senses: list[dict], forms: list[str] | None = None) -> dict:
    return {
        "word": word,
        "lang_code": "fr",
        "pos": pos,
        "senses": senses,
        "forms": [{"form": form, "tags": []} for form in forms or []],
    }


def test_is_compound_requires_an_internal_separator_and_no_whitespace() -> None:
    script = load_script()
    assert script.is_compound("rendez-vous")
    assert script.is_compound("presqu'île")
    assert not script.is_compound("aujourd'hui demain")
    assert not script.is_compound("-vous")
    assert not script.is_compound("vous-")
    assert not script.is_compound("vous")


def test_pick_upos_prefers_the_lexical_reading() -> None:
    script = load_script()
    assert script.pick_upos({"ADJ", "NOUN"}) == "NOUN"
    assert script.pick_upos({"VERB"}) == "VERB"
    assert script.pick_upos(set()) is None


def test_evidence_maps_a_dated_form_and_its_inflections_to_the_current_headword() -> None:
    script = load_script()
    evidence = script.CompoundEvidence()
    evidence.add(item("entrouvrir", "verb", [{"glosses": ["to half-open"]}]))
    evidence.add(
        item(
            "entr'ouvrir",
            "verb",
            [{"glosses": ["dated form of entrouvrir"], "alt_of": [{"word": "entrouvrir"}]}],
            forms=["entr'ouvrir", "entr'ouvrit", "avoir + past participle"],
        )
    )

    assert evidence.resolve("entr'ouvrir") == ("entrouvrir", "VERB")
    assert evidence.resolve("entr'ouvrit") is None, "forms are added by derive, not resolve"
    assert evidence.forms["entr'ouvrir"] == ["entr'ouvrir", "entr'ouvrit"]


def test_evidence_resolves_a_real_headword_over_its_form_of_reading() -> None:
    script = load_script()
    evidence = script.CompoundEvidence()
    evidence.add(item("rendez-vous", "noun", [{"glosses": ["date"]}]))
    evidence.add(
        item(
            "rendez-vous",
            "verb",
            [{"glosses": ["imperative of se rendre"], "form_of": [{"word": "se rendre"}]}],
        )
    )

    assert evidence.resolve("rendez-vous") == ("rendez-vous", "NOUN")


def test_evidence_skips_a_form_of_multiword_target() -> None:
    script = load_script()
    evidence = script.CompoundEvidence()
    evidence.add(
        item(
            "va-t'en",
            "verb",
            [{"glosses": ["go away"], "form_of": [{"word": "s'en aller"}]}],
        )
    )

    assert evidence.resolve("va-t'en") is None


def test_derive_writes_the_closed_artifact_from_a_dump(tmp_path: Path) -> None:
    dump = tmp_path / "dump.jsonl"
    dump.write_text(
        "\n".join(
            [
                json.dumps({"lang_code": "de", "word": "rendez-vous", "pos": "noun"}),
                json.dumps(item("entrouvrir", "verb", [{"glosses": ["to half-open"]}])),
                json.dumps(
                    item(
                        "entr'ouvrir",
                        "verb",
                        [
                            {
                                "glosses": ["dated form of entrouvrir"],
                                "alt_of": [{"word": "entrouvrir"}],
                            }
                        ],
                        forms=["entr'ouvrit"],
                    )
                ),
                json.dumps(
                    item(
                        "rendez-vous",
                        "noun",
                        [{"glosses": ["date"]}],
                        forms=["rendez-vous"],
                    )
                ),
            ]
        )
        + "\n",
        encoding="utf-8",
    )
    output = tmp_path / "french_compound_headwords.json"

    script = load_script()
    script.derive(dump, output, "abc", "2026-10-03")

    document = json.loads(output.read_text(encoding="utf-8"))
    assert document["version"] == "french-compound-headwords/1"
    assert document["headwords"] == {
        "entr'ouvrir": ["entrouvrir", "VERB"],
        "entr'ouvrit": ["entrouvrir", "VERB"],
        "rendez-vous": ["rendez-vous", "NOUN"],
    }
    assert load_french_compound_headwords(output) == {
        "entr'ouvrir": ("entrouvrir", "VERB"),
        "entr'ouvrit": ("entrouvrir", "VERB"),
        "rendez-vous": ("rendez-vous", "NOUN"),
    }


def test_committed_artifact_is_closed_and_has_the_reviewed_compounds() -> None:
    headwords = load_french_compound_headwords()

    assert headwords["rendez-vous"] == ("rendez-vous", "NOUN")
    assert headwords["presqu'île"] == ("presqu'île", "NOUN")
    assert headwords["entr'ouvrit"] == ("entrouvrir", "VERB")
    assert headwords["prud'hommes"] == ("prud'homme", "NOUN")
    assert "vas-y" not in headwords
    assert "a-t-elle" not in headwords


def test_loader_rejects_an_unfolded_surface(tmp_path: Path) -> None:
    artifact = tmp_path / "artifact.json"
    artifact.write_text(
        json.dumps(
            {
                "version": "french-compound-headwords/1",
                "headwords": {"Rendez-vous": ["rendez-vous", "NOUN"]},
            }
        ),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="malformed French compound headword"):
        load_french_compound_headwords(artifact)
