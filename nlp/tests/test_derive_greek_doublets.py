from __future__ import annotations

import importlib.util
import json
import sqlite3
import sys
from pathlib import Path
from types import ModuleType

import pytest


def load_script() -> ModuleType:
    path = Path(__file__).parents[1] / "scripts" / "derive_greek_doublets.py"
    spec = importlib.util.spec_from_file_location("derive_greek_doublets", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def sense(gloss: str, *tags: str) -> dict:
    return {"Gloss": gloss, "Tags": list(tags)}


def build_index(path: Path) -> None:
    """Write the smallest index whose alternative forms exercise the table."""
    rows = [
        ("λέω", "VERB", [sense("to say")]),
        ("λέγω", "VERB", [sense("alternative form of λέω (léo)", "alt-of")]),
        ("χθεσ", "ADV", [sense("yesterday")]),
        ("χτεσ", "ADV", [sense("alternative form of χθες", "alt-of")]),
        ("γονέασ", "NOUN", [sense("parent")]),
        ("γονιόσ", "NOUN", [sense("alternative form of γονέας (gonéas)", "alt-of")]),
        ("φοβάμαι", "VERB", [sense("to fear")]),
        ("φοβούμαι", "VERB", [sense("alternative form of φοβάμαι", "alt-of")]),
        ("μιλάω", "VERB", [sense("to speak")]),
        ("μιλώ", "VERB", [sense("a more formal variant of μιλάω (miláo)")]),
        ("πηγαίνω", "VERB", [sense("to go")]),
        (
            "πάω",
            "VERB",
            [sense("alternative form of πηγαίνω (pigaíno)", "alt-of"), sense("to go")],
        ),
        ("σπίτι", "NOUN", [sense("house")]),
        ("σπιτάκι", "NOUN", [sense("diminutive of σπίτι (spíti)", "diminutive", "form-of")]),
        ("πλένω", "VERB", [sense("to wash")]),
        ("πλένομαι", "VERB", [sense("passive of πλένω (pléno)", "form-of", "passive")]),
        ("πλυθεί", "VERB", [sense("alternative form of πλένομαι", "alt-of")]),
        ("νερό", "NOUN", [sense("water")]),
        ("ύδωρ", "NOUN", [sense("water", "formal")]),
        ("άδειος", "ADJ", [sense("empty")]),
        ("άδεια", "NOUN", [sense("leave")]),
        ("άδειο", "ADJ", [sense("alternative form of άδειος", "alt-of")]),
        ("άδειο", "NOUN", [sense("alternative form of άδεια", "alt-of")]),
        ("καρότο", "NOUN", [sense("carrot")]),
        ("καρρότο", "NOUN", [sense("alternative form of καρότο", "alt-of")]),
        ("καροττό", "NOUN", [sense("alternative form of καρρότο", "alt-of")]),
        ("δύο θάλασσες", "NOUN", [sense("alternative form of θάλασσα", "alt-of")]),
    ]
    connection = sqlite3.connect(path)
    connection.execute(
        "create table entries (language text, lemma text, upos text, senses_json text)"
    )
    connection.executemany(
        "insert into entries values ('el', ?, ?, ?)",
        [(lemma, upos, json.dumps(senses, ensure_ascii=False)) for lemma, upos, senses in rows],
    )
    connection.commit()
    connection.close()


def derive(module: ModuleType, tmp_path: Path) -> dict[str, str]:
    build_index(tmp_path / "index.sqlite")
    return module.derive(module.read_entries(tmp_path / "index.sqlite"))


def test_alternative_forms_map_to_the_dictionary_main_headword(
    tmp_path: Path,
) -> None:
    doublets = derive(load_script(), tmp_path)

    assert doublets["λέγω"] == "λέω"
    assert doublets["χτεσ"] == "χθεσ"
    assert doublets["γονιόσ"] == "γονέασ"
    assert doublets["φοβούμαι"] == "φοβάμαι"


def test_reviewed_pairs_the_index_does_not_tag_alt_of_are_included(tmp_path: Path) -> None:
    """*μιλώ* glosses itself only as a variant; *πάω* carries its own senses."""
    doublets = derive(load_script(), tmp_path)

    assert doublets["μιλώ"] == "μιλάω"
    assert doublets["πάω"] == "πηγαίνω"


def test_a_diglossic_pair_with_its_own_senses_stays_separate(tmp_path: Path) -> None:
    doublets = derive(load_script(), tmp_path)

    assert "ύδωρ" not in doublets
    assert "νερό" not in doublets


def test_a_diminutive_keeps_its_own_headword(tmp_path: Path) -> None:
    assert "σπιτάκι" not in derive(load_script(), tmp_path)


def test_an_alternative_of_a_passive_follows_to_the_active(tmp_path: Path) -> None:
    """The doublet table agrees with the form table's passive hop (§1)."""
    assert derive(load_script(), tmp_path)["πλυθεί"] == "πλένω"


def test_a_multiword_variant_is_never_a_key(tmp_path: Path) -> None:
    assert "δύο θάλασσες" not in derive(load_script(), tmp_path)


def test_rows_naming_different_targets_are_skipped(tmp_path: Path) -> None:
    """The table is keyed by lemma alone, so an ambiguous reading is not folded."""
    assert "άδειο" not in derive(load_script(), tmp_path)


def test_a_chain_of_alternatives_resolves_to_the_final_headword(tmp_path: Path) -> None:
    doublets = derive(load_script(), tmp_path)

    assert doublets["καρρότο"] == "καρότο"
    assert doublets["καροττό"] == "καρότο"
    assert not set(doublets.values()) & set(doublets), "the table is idempotent"


def test_render_is_byte_reproducible_and_check_rejects_staleness(
    monkeypatch, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    output = tmp_path / "greek_doublets.json"
    build_index(index)
    argv = [
        "derive_greek_doublets.py",
        "--index",
        str(index),
        "--output",
        str(output),
    ]

    monkeypatch.chdir(tmp_path)
    monkeypatch.setattr(module, "repository_roots", lambda: (tmp_path.resolve(),))
    monkeypatch.setattr(sys, "argv", argv)
    assert module.main() == 0
    first = output.read_text(encoding="utf-8")
    document = json.loads(first)
    assert document["version"] == "greek-doublets/1"
    assert document["doublets"]["μιλώ"] == "μιλάω"

    monkeypatch.setattr(sys, "argv", [*argv, "--check"])
    assert module.main() == 0
    assert "is current" in capsys.readouterr().out

    output.write_text(first + " ", encoding="utf-8")
    assert module.main() == 1
    assert "is stale" in capsys.readouterr().err


def test_check_reports_a_missing_artifact(
    monkeypatch, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    output = tmp_path / "greek_doublets.json"
    build_index(index)
    monkeypatch.chdir(tmp_path)
    monkeypatch.setattr(module, "repository_roots", lambda: (tmp_path.resolve(),))
    monkeypatch.setattr(
        sys,
        "argv",
        ["derive_greek_doublets.py", "--index", str(index), "--output", str(output), "--check"],
    )

    assert module.main() == 1
    assert "is missing" in capsys.readouterr().err


def test_the_committed_table_carries_the_reviewed_seeds() -> None:
    """The ticket's seven pairs are in the artifact, and the diglossic pair is not."""
    artifact = json.loads(
        (
            Path(__file__).parents[2] / "internal" / "canonicalization" / "greek_doublets.json"
        ).read_text(encoding="utf-8")
    )
    doublets = artifact["doublets"]

    assert artifact["version"] == "greek-doublets/1"
    for variant, main in {
        "μιλώ": "μιλάω",
        "ρωτώ": "ρωτάω",
        "λέγω": "λέω",
        "χτεσ": "χθεσ",
        "φοβούμαι": "φοβάμαι",
        "λυπούμαι": "λυπάμαι",
        "γονιόσ": "γονέασ",
    }.items():
        assert doublets[variant] == main
    assert "ύδωρ" not in doublets
    assert "νερό" not in doublets
    assert not set(doublets.values()) & set(doublets), "the table is idempotent"


def test_the_committed_table_agrees_with_the_dictionary_lemma_repair() -> None:
    """Every headword both artifacts carry has the same main headword (§3)."""
    module = load_script()
    repair = json.loads(
        (Path(__file__).parents[1] / "greek_lemma_repair.json").read_text(encoding="utf-8")
    )
    doublets = json.loads(
        (
            Path(__file__).parents[2] / "internal" / "canonicalization" / "greek_doublets.json"
        ).read_text(encoding="utf-8")
    )["doublets"]

    forms: dict[str, set[str]] = {}
    for record in repair["forms"]:
        forms.setdefault(record["form"], set()).add(record["lemma"])
    disagreements = {
        variant: (main, forms[variant])
        for variant, main in doublets.items()
        if variant in forms and main not in forms[variant]
    }
    assert not disagreements, disagreements
    assert module.REVIEWED_ADDITIONS
