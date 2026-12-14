from __future__ import annotations

import importlib.util
import json
import sqlite3
import sys
from pathlib import Path
from types import ModuleType

import pytest


def load_script() -> ModuleType:
    path = Path(__file__).parents[1] / "scripts" / "derive_greek_mediopassive_headwords.py"
    spec = importlib.util.spec_from_file_location("derive_greek_mediopassive_headwords", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def sense(gloss: str, *tags: str) -> dict:
    return {"Gloss": gloss, "Tags": list(tags)}


def build_index(path: Path) -> None:
    rows = [
        ("βρίσκω", "VERB", [sense("to find, discover, locate")]),
        ("βρίσκομαι", "VERB", [sense("to be located"), sense("to meet, get together")]),
        ("χάνω", "VERB", [sense("to lose")]),
        ("χάνομαι", "VERB", [sense("to vanish, disappear"), sense("to perish")]),
        ("παντρεύω", "VERB", [sense("to marry off")]),
        ("παντρεύομαι", "VERB", [sense("to marry, wed")]),
        ("δυσκολεύω", "VERB", [sense("to hamper, inconvenience")]),
        ("δυσκολεύομαι", "VERB", [sense("to find it difficult")]),
        ("χαίρω", "VERB", [sense("to be happy, be glad")]),
        ("χαίρομαι", "VERB", [sense("to enjoy")]),
        ("μεταφράζω", "VERB", [sense("to translate")]),
        ("μεταφράζομαι", "VERB", [sense("to be translated")]),
        ("ντύνω", "VERB", [sense("to dress someone")]),
        ("ντύνομαι", "VERB", [sense("to dress oneself")]),
        ("λέω", "VERB", [sense("to say")]),
        ("λέγω", "VERB", [sense("alternative form of λέω", "alt-of")]),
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


def test_each_reviewed_headword_derives_its_active_and_evidence(tmp_path: Path) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    build_index(index)

    records = module.derive(module.lemma_repair_generator().read_entries(index))
    table = {row["active"]: row["headword"] for row in records}

    assert table == {
        "βρίσκω": "βρίσκομαι",
        "χάνω": "χάνομαι",
        "παντρεύω": "παντρεύομαι",
        "δυσκολεύω": "δυσκολεύομαι",
        "χαίρω": "χαίρομαι",
    }
    for row in records:
        assert row["headword_glosses"]
        assert row["active_glosses"]
        assert row["headword_glosses"] != row["active_glosses"]


def test_a_headword_without_its_own_senses_is_refused(tmp_path: Path) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    build_index(index)
    entries = module.lemma_repair_generator().read_entries(index)
    entries["χάνομαι"] = [("VERB", [sense("passive of χάνω", "form-of")])]

    with pytest.raises(SystemExit, match="no VERB headword with senses of its own"):
        module.derive(entries)


def test_a_compositional_headword_is_never_a_full_lemma(tmp_path: Path) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    build_index(index)
    entries = module.lemma_repair_generator().read_entries(index)

    with pytest.raises(SystemExit, match="compositional"):
        module.record(entries, "ντύνομαι")


def test_an_active_without_differing_senses_is_refused(tmp_path: Path) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    build_index(index)
    entries = module.lemma_repair_generator().read_entries(index)
    entries["χάνομαι"] = [("VERB", [s | {"Gloss": "to lose"} for s in entries["χάνω"][0][1]])]

    with pytest.raises(SystemExit, match="do not carry differing senses"):
        module.derive(entries)


def test_render_is_byte_reproducible_and_check_rejects_staleness(
    monkeypatch, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    output = tmp_path / "greek_mediopassive_headwords.json"
    build_index(index)

    monkeypatch.setattr(module, "lemma_repair_generator", _fake_generator(index))
    argv = [
        "derive_greek_mediopassive_headwords.py",
        "--index",
        str(index),
        "--output",
        str(output),
    ]
    monkeypatch.setattr(sys, "argv", argv)
    assert module.main() == 0
    first = output.read_text(encoding="utf-8")
    document = json.loads(first)
    assert document["version"] == "greek-mediopassive-headwords/1"
    assert document["headwords"]
    assert {row["headword"] for row in document["headwords"]} == {
        "βρίσκομαι",
        "χάνομαι",
        "παντρεύομαι",
        "δυσκολεύομαι",
        "χαίρομαι",
    }

    monkeypatch.setattr(sys, "argv", [*argv, "--check"])
    assert module.main() == 0
    assert "is current" in capsys.readouterr().out

    output.write_text(first + " ", encoding="utf-8")
    assert module.main() == 1
    assert "is stale" in capsys.readouterr().err


def _fake_generator(index: Path):
    """Return an index helper that confines every path and reads the test index."""
    helper = load_script().lemma_repair_generator()

    class Fake:
        def repository_roots(self):
            return (index.parent.resolve(),)

        def confined(self, path, _flag, _roots):
            return path

        def read_entries(self, _path):
            return helper.read_entries(index)

    return lambda: Fake()
