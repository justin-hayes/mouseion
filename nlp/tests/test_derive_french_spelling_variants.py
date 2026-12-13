from __future__ import annotations

import gzip
import importlib.util
import json
import sys
from pathlib import Path

import pytest

from mouseion_nlp.producer import load_french_spelling_variants


def load_script():
    path = Path(__file__).parents[1] / "scripts" / "derive_french_spelling_variants.py"
    spec = importlib.util.spec_from_file_location("derive_french_spelling_variants", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def item(
    word: str,
    pos: str,
    senses: list[dict],
    *,
    language: str = "fr",
) -> dict:
    return {"word": word, "lang_code": language, "pos": pos, "senses": senses}


def variant(gloss: str, **sense: object) -> dict:
    return {"glosses": [gloss], **sense}


def test_spelling_target_takes_the_first_written_headword() -> None:
    script = load_script()
    assert script.spelling_target("post-1990 spelling of événement") == "événement"
    assert script.spelling_target("Pre-1990 spelling of nénufar.") == "nénufar"
    assert script.spelling_target("nonstandard spelling of cœur") == "cœur"
    assert script.spelling_target("nonstandard spelling of sans (“without, -less”)") == "sans"
    assert (
        script.spelling_target("post-1990 spelling of punch (power, strength, energy)") == "punch"
    )
    assert script.spelling_target("fresh spelling of everywhere") is None


def test_spelling_variant_records_the_rule_it_names() -> None:
    script = load_script()
    variant = script.spelling_variant("Post-1990 spelling of événement")
    assert variant == script.SpellingVariant("événement", "post-1990")
    assert script.spelling_variant("fresh spelling of everywhere") is None


def test_folded_form_composes_and_casefolds() -> None:
    script = load_script()
    assert script.folded_form(" E\u0301ve\u0300nement ") == "évènement"
    assert script.folded_form("COEUR") == "coeur"


def test_evidence_keeps_only_pure_spelling_variants_with_a_main_headword() -> None:
    script = load_script()
    evidence = script.SpellingEvidence()
    # The real headword and its reviewed variant.
    evidence.add(item("oignon", "noun", [{"glosses": ["onion"]}]))
    evidence.add(item("ognon", "noun", [variant("post-1990 spelling of oignon")]))
    # A proper-noun homograph with a different case does not make ognon real.
    evidence.add(item("Ognon", "name", [{"glosses": ["a river in France"]}]))
    # A real noun sense keeps the word out even when another sense is a variant.
    evidence.add(
        item(
            "soir",
            "noun",
            [{"glosses": ["evening"]}],
        )
    )
    evidence.add(item("soir", "verb", [variant("post-1990 spelling of seoir")]))
    # A homographic inflected form does not keep the spelling variant out.
    evidence.add(item("boîte", "noun", [{"glosses": ["box"]}]))
    evidence.add(
        item(
            "boite",
            "noun",
            [variant("post-1990 spelling of boîte")],
        )
    )
    evidence.add(
        item(
            "boite",
            "verb",
            [{"glosses": ["inflection of boiter"], "form_of": [{"word": "boiter"}]}],
        )
    )
    # A numeric key never enters the table.
    evidence.add(item("sans", "prep", [{"glosses": ["without"]}]))
    evidence.add(
        item(
            "100",
            "prep",
            [variant("nonstandard spelling of sans"), {"alt_of": [{"word": "sans"}]}],
        )
    )
    # A target the dictionary does not hold as a word is not a headword.
    evidence.add(item("fantome", "noun", [variant("post-1990 spelling of fantôme")]))

    table, skipped = evidence.closed_table()

    assert table == {"boite": "boîte", "ognon": "oignon"}
    assert skipped >= 2, "soir, 100 and fantome are skipped"


def test_evidence_skips_a_word_whose_variant_senses_disagree() -> None:
    script = load_script()
    evidence = script.SpellingEvidence()
    evidence.add(item("cœur", "noun", [{"glosses": ["heart"]}]))
    evidence.add(item("mûre", "noun", [{"glosses": ["blackberry"]}]))
    evidence.add(
        item(
            "mure",
            "adj",
            [variant("post-1990 spelling of mûre"), variant("post-1990 spelling of mûrir")],
        )
    )

    table, skipped = evidence.closed_table()

    assert "mure" not in table
    assert skipped == 1


def test_evidence_keeps_adr_0187_scope_and_rejects_ae_and_contractions() -> None:
    script = load_script()
    evidence = script.SpellingEvidence()
    # An æ ligature is a different spelling tradition, not a §5 œ/oe variant.
    evidence.add(item("cæcum", "noun", [{"glosses": ["cecum"]}]))
    evidence.add(item("cécum", "noun", [variant("post-1990 spelling of cæcum")]))
    # A spoken contraction is not a 1990 rectification or an œ/oe variant.
    evidence.add(item("voilà", "adv", [{"glosses": ["there"]}]))
    evidence.add(item("v'la", "adv", [variant("nonstandard spelling of voilà")]))
    # An œ/oe variant is in scope even when glossed nonstandard.
    evidence.add(item("cœur", "noun", [{"glosses": ["heart"]}]))
    evidence.add(item("coeur", "noun", [variant("nonstandard spelling of cœur")]))

    table, skipped = evidence.closed_table()

    assert table == {"coeur": "cœur"}
    assert skipped == 2
    assert script.is_ligature_variant("trompe l'oeil", "trompe-l'œil"), (
        "an œ variant may also change a compound separator"
    )


def test_output_path_is_confined_to_the_repository(tmp_path: Path) -> None:
    script = load_script()

    assert script.confined_output_path(script.DEFAULT_OUTPUT) == script.DEFAULT_OUTPUT.resolve()
    with pytest.raises(ValueError, match="outside the repository"):
        script.confined_output_path(tmp_path / "french_spelling_variants.json")


def test_derive_writes_the_closed_artifact_from_a_dump(tmp_path: Path) -> None:
    dump = tmp_path / "dump.jsonl.gz"
    with gzip.open(dump, "wt", encoding="utf-8") as out:
        out.write(
            "\n".join(
                [
                    json.dumps(item("oignon", "noun", [{"glosses": ["onion"]}])),
                    json.dumps(item("ognon", "noun", [variant("post-1990 spelling of oignon")])),
                    json.dumps(item("event", "noun", [{"glosses": ["event"]}], language="en")),
                ]
            )
            + "\n"
        )
    output = tmp_path / "french_spelling_variants.json"

    script = load_script()
    script.derive(dump, output, "abc", "2026-12-10")

    document = json.loads(output.read_text(encoding="utf-8"))
    assert document["version"] == "french-spelling-variants/1"
    assert document["equivalences"] == {"ognon": "oignon"}
    assert "dump 2026-12-10" in document["source"]
    assert "sha256 abc" in document["source"]
    assert load_french_spelling_variants(output) == {"ognon": "oignon"}


def test_committed_artifact_is_closed_and_has_the_reviewed_variants() -> None:
    table = load_french_spelling_variants()

    assert table["évènement"] == "événement"
    assert table["ognon"] == "oignon"
    assert table["coeur"] == "cœur"
    assert table["nénuphar"] == "nénufar"
    assert table["maitre"] == "maître"
    assert table["aout"] == "août"
    assert "coexister" not in table
    assert "moelle" not in table
    assert "soir" not in table
    assert "100" not in table
    assert len(table) > 100, "the reviewed table covers the dictionary's variants"


def test_loader_rejects_a_malformed_artifact(tmp_path: Path) -> None:
    artifact = tmp_path / "artifact.json"
    artifact.write_text(
        json.dumps(
            {
                "version": "french-spelling-variants/1",
                "equivalences": {"Évènement": "événement"},
            }
        ),
        encoding="utf-8",
    )
    with pytest.raises(ValueError, match="malformed French spelling variant"):
        load_french_spelling_variants(artifact)


def test_loader_rejects_an_unknown_version_or_no_equivalences(tmp_path: Path) -> None:
    artifact = tmp_path / "artifact.json"
    artifact.write_text(json.dumps({"version": "other", "equivalences": {}}), encoding="utf-8")
    with pytest.raises(ValueError, match="unknown version"):
        load_french_spelling_variants(artifact)

    artifact.write_text(
        json.dumps({"version": "french-spelling-variants/1", "equivalences": {}}),
        encoding="utf-8",
    )
    with pytest.raises(ValueError, match="has no equivalences"):
        load_french_spelling_variants(artifact)
