from __future__ import annotations

import importlib.util
import json
import sqlite3
import sys
from pathlib import Path
from types import ModuleType

import pytest


def load_script() -> ModuleType:
    path = Path(__file__).parents[1] / "scripts" / "derive_greek_participle_headwords.py"
    spec = importlib.util.spec_from_file_location("derive_greek_participle_headwords", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def sense(gloss: str, *tags: str) -> dict:
    return {"Gloss": gloss, "Tags": list(tags)}


def build_index(path: Path) -> None:
    """Write the smallest index whose participle graph exercises the list."""
    rows = [
        ("κουράζω", "VERB", [sense("to tire")]),
        (
            "κουρασμένοσ",
            "VERB",
            [
                sense("tired, worn out", "masculine", "participle"),
                sense("having run out of ideas", "figuratively", "masculine", "participle"),
            ],
        ),
        (
            "κουρασμένη",
            "VERB",
            [sense("nominative feminine singular of κουρασμένος (kourasménos)", "form-of")],
        ),
        ("αγαπώ", "VERB", [sense("to love")]),
        ("αγαπημένοσ", "VERB", [sense("dear, loved, beloved", "masculine", "participle")]),
        (
            "αγαπημένη",
            "VERB",
            [sense("nominative feminine singular of αγαπημένος (agapiménos)", "form-of")],
        ),
        ("αγαπημένη", "NOUN", [sense("sweetheart", "feminine")]),
        ("μορφώνω", "VERB", [sense("to educate")]),
        (
            "μορφωμένοσ",
            "VERB",
            [
                sense(
                    "passive perfect participle of μορφώνω (morfóno): educated",
                    "form-of",
                    "participle",
                    "passive",
                    "perfect",
                )
            ],
        ),
        ("γράφω", "VERB", [sense("to write")]),
        ("γραμμένοσ", "ADJ", [sense("written, covered with writing", "masculine")]),
        (
            "γραμμένο",
            "ADJ",
            [sense("nominative neuter singular of γραμμένος (gramménos)", "form-of")],
        ),
        ("αγγίζω", "VERB", [sense("to touch")]),
        ("αγγιγμένοσ", "VERB", [sense("touched", "masculine", "participle")]),
        (
            "αγγισμένοσ",
            "VERB",
            [sense("alternative form of αγγιγμένος (angigménos)", "alt-of", "participle")],
        ),
        ("ενδεχόμενοσ", "VERB", [sense("potential, possible", "masculine", "participle")]),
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


def derive(module: ModuleType, tmp_path: Path) -> list[dict]:
    index = tmp_path / "index.sqlite"
    build_index(index)
    return module.derive(module.read_entries(index))


def records_by_headword(records: list[dict]) -> dict[str, dict]:
    return {record["headword"]: record for record in records}


def test_a_participle_headword_with_its_own_sense_is_listed(monkeypatch, tmp_path: Path) -> None:
    module = load_script()

    records = records_by_headword(derive(module, tmp_path))

    assert set(records) == {"αγγιγμένοσ", "αγαπημένοσ", "ενδεχόμενοσ", "κουρασμένοσ"}
    assert records["κουρασμένοσ"]["upos"] == "VERB"
    assert [row["gloss"] for row in records["κουρασμένοσ"]["senses"]] == [
        "tired, worn out",
        "having run out of ideas",
    ]


def test_a_form_of_only_participle_stays_with_its_verb(monkeypatch, tmp_path: Path) -> None:
    module = load_script()

    records = records_by_headword(derive(module, tmp_path))

    assert "μορφωμένοσ" not in records
    assert "γραμμένοσ" not in records, "a participle tag is required, not any adjective"


def test_an_alt_of_only_participle_is_not_an_own_sense(monkeypatch, tmp_path: Path) -> None:
    module = load_script()

    records = records_by_headword(derive(module, tmp_path))

    assert "αγγισμένοσ" not in records


def test_the_headword_covers_its_inflected_forms(monkeypatch, tmp_path: Path) -> None:
    module = load_script()

    records = records_by_headword(derive(module, tmp_path))

    assert records["κουρασμένοσ"]["forms"] == ["κουρασμένη", "κουρασμένοσ"]
    assert records["αγαπημένοσ"]["forms"] == ["αγαπημένη", "αγαπημένοσ"]


def test_a_form_naming_two_headwords_is_not_mapped(monkeypatch, tmp_path: Path) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    build_index(index)
    connection = sqlite3.connect(index)
    connection.execute(
        "insert into entries values ('el', ?, ?, ?)",
        (
            "διφορούμενη",
            "VERB",
            json.dumps(
                [
                    sense("feminine singular of κουρασμένος (kourasménos)", "form-of"),
                    sense("feminine singular of αγαπημένος (agapiménos)", "form-of"),
                ]
            ),
        ),
    )
    connection.commit()
    connection.close()

    records = records_by_headword(module.derive(module.read_entries(index)))

    assert "διφορούμενη" not in records["κουρασμένοσ"]["forms"]
    assert "διφορούμενη" not in records["αγαπημένοσ"]["forms"]


def test_render_is_byte_reproducible_and_check_rejects_staleness(
    monkeypatch, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    output = tmp_path / "greek_participle_headwords.json"
    build_index(index)
    argv = [
        "derive_greek_participle_headwords.py",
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
    assert document["version"] == "greek-participle-headwords/1"
    assert document["headwords"]

    monkeypatch.setattr(sys, "argv", [*argv, "--check"])
    assert module.main() == 0
    assert "is current" in capsys.readouterr().out

    output.write_text(first + " ", encoding="utf-8")
    assert module.main() == 1
    assert "is stale" in capsys.readouterr().err


def test_a_missing_index_is_reported(tmp_path: Path) -> None:
    module = load_script()

    with pytest.raises(SystemExit, match="not a file"):
        module.read_entries(tmp_path / "missing.sqlite")
