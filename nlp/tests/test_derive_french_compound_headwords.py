from __future__ import annotations

import gzip
import hashlib
import importlib.util
import json
import runpy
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
    dump = tmp_path / "dump.jsonl.gz"
    with gzip.open(dump, "wt", encoding="utf-8") as out:
        out.write(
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
                    # A compound resolved to nothing is counted and left out.
                    json.dumps(
                        item(
                            "va-t'en",
                            "verb",
                            [{"glosses": ["go away"], "form_of": [{"word": "s'en aller"}]}],
                        )
                    ),
                ]
            )
            + "\n"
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


def test_loader_rejects_an_unknown_version_or_no_headwords(tmp_path: Path) -> None:
    artifact = tmp_path / "artifact.json"
    artifact.write_text(json.dumps({"version": "other", "headwords": {}}), encoding="utf-8")
    with pytest.raises(ValueError, match="unknown version"):
        load_french_compound_headwords(artifact)

    artifact.write_text(
        json.dumps({"version": "french-compound-headwords/1", "headwords": {}}),
        encoding="utf-8",
    )
    with pytest.raises(ValueError, match="has no headwords"):
        load_french_compound_headwords(artifact)


def test_loader_rejects_a_malformed_lemma_or_unknown_upos(tmp_path: Path) -> None:
    artifact = tmp_path / "artifact.json"
    artifact.write_text(
        json.dumps(
            {
                "version": "french-compound-headwords/1",
                "headwords": {"a-b": ["A-b", "NOUN"]},
            }
        ),
        encoding="utf-8",
    )
    with pytest.raises(ValueError, match="malformed French compound lemma"):
        load_french_compound_headwords(artifact)

    artifact.write_text(
        json.dumps(
            {
                "version": "french-compound-headwords/1",
                "headwords": {"a-b": ["a-b", "XYZ"]},
            }
        ),
        encoding="utf-8",
    )
    with pytest.raises(ValueError, match="unknown French compound UPOS"):
        load_french_compound_headwords(artifact)


def test_item_evidence_skips_a_malformed_sense() -> None:
    script = load_script()
    assert script.item_evidence({"senses": ["bad"]}) == (set(), [])


def test_evidence_skips_a_malformed_word_and_form() -> None:
    script = load_script()
    evidence = script.CompoundEvidence()
    evidence.add({"word": 3})
    evidence.add({"word": "   "})
    evidence.add(
        {
            "word": "a-b",
            "lang_code": "fr",
            "pos": "noun",
            "senses": [{"glosses": ["a real sense"]}],
            "forms": ["not-a-dict", {"form": 3}, {"form": "a-b"}],
        }
    )

    assert "a-b" in evidence.compounds
    assert evidence.forms["a-b"] == ["a-b"]


def test_evidence_stops_a_compound_alternative_cycle() -> None:
    script = load_script()
    evidence = script.CompoundEvidence()
    evidence.add(
        item(
            "a-b",
            "noun",
            [{"glosses": ["form"], "alt_of": [{"word": "a-b"}]}],
        )
    )

    assert evidence.resolve("a-b") is None


def test_evidence_resolves_a_compound_alternative_through_another_compound() -> None:
    script = load_script()
    evidence = script.CompoundEvidence()
    evidence.add(item("c-d", "noun", [{"glosses": ["a real sense"]}]))
    evidence.add(
        item(
            "a-b",
            "noun",
            [
                {
                    "glosses": ["form of c-d"],
                    "alt_of": [{"word": "x-y"}, {"word": "c-d"}],
                }
            ],
        )
    )

    assert evidence.resolve("a-b") == ("c-d", "NOUN")


def test_file_sha256_hashes_the_decompressed_dump(tmp_path: Path) -> None:
    script = load_script()
    dump = tmp_path / "dump.jsonl.gz"
    with gzip.open(dump, "wb") as out:
        out.write(b"raw wiktextract line\n")

    assert script.file_sha256(dump) == hashlib.sha256(b"raw wiktextract line\n").hexdigest()


def test_main_derives_from_the_gzipped_dump(monkeypatch, tmp_path: Path) -> None:
    script = load_script()
    dump = tmp_path / "dump.jsonl.gz"
    with gzip.open(dump, "wt", encoding="utf-8") as out:
        out.write(json.dumps(item("rendez-vous", "noun", [{"glosses": ["date"]}])) + "\n")
    output = tmp_path / "artifact.json"
    monkeypatch.setattr(
        sys,
        "argv",
        [
            "derive-french-compound-headwords",
            "--input",
            str(dump),
            "--output",
            str(output),
            "--source-sha256",
            "abc",
            "--dump-date",
            "2026-10-03",
        ],
    )

    assert script.main() == 0
    assert json.loads(output.read_text(encoding="utf-8"))["headwords"] == {
        "rendez-vous": ["rendez-vous", "NOUN"]
    }


def test_main_rejects_a_missing_dump(monkeypatch, tmp_path: Path) -> None:
    script = load_script()
    monkeypatch.setattr(
        sys,
        "argv",
        [
            "derive-french-compound-headwords",
            "--input",
            str(tmp_path / "missing.jsonl.gz"),
        ],
    )

    with pytest.raises(SystemExit):
        script.main()


def test_script_entry_point_exits_with_main_status(monkeypatch, tmp_path: Path) -> None:
    script = load_script()
    dump = tmp_path / "dump.jsonl.gz"
    with gzip.open(dump, "wt", encoding="utf-8") as out:
        out.write(json.dumps(item("rendez-vous", "noun", [{"glosses": ["date"]}])) + "\n")
    monkeypatch.setattr(
        sys,
        "argv",
        [
            "derive-french-compound-headwords",
            "--input",
            str(dump),
            "--output",
            str(tmp_path / "artifact.json"),
            "--source-sha256",
            "abc",
        ],
    )

    with pytest.raises(SystemExit) as exit:
        runpy.run_path(str(script.__file__), run_name="__main__")

    assert exit.value.code == 0
