from __future__ import annotations

import importlib.util
import sqlite3
import stat
import sys
from pathlib import Path

import pytest


def load_script():
    path = Path(__file__).parents[1] / "scripts" / "render_dictionary_attribution.py"
    spec = importlib.util.spec_from_file_location("render_dictionary_attribution", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


PIN = "56061ca127f4a2844980baffc5f2b6d1332897b3"
ALL_METADATA = {
    "index_format": "14",
    "provider_version": "dump=2026-12-25;extraction=2026-12-26;wiktextract=abc123",
    "license": "Wiktionary-derived data: CC BY-SA 4.0 / GFDL",
    "source": "Kaikki.org Wiktextract enwiktionary JSONL",
    "attribution": "Wiktionary contributors; CC BY-SA 4.0 / GFDL",
    "dump_date": "2026-12-25",
    "extraction_date": "2026-12-26",
    "wiktextract_commit": "abc123",
    "source_sha256": "deadbeef",
    "lsj_pin": PIN,
    "ls_pin": PIN,
}


def write_index(
    path: Path,
    metadata: dict[str, str],
    *,
    omit: frozenset[str] = frozenset(),
) -> Path:
    connection = sqlite3.connect(path)
    connection.executescript(
        """
        CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
        CREATE TABLE entries (
            language TEXT NOT NULL,
            lemma TEXT NOT NULL,
            upos TEXT NOT NULL,
            senses_json TEXT NOT NULL,
            gender TEXT NOT NULL,
            article TEXT NOT NULL,
            plural TEXT NOT NULL,
            ipa TEXT NOT NULL,
            principal_parts TEXT NOT NULL,
            h_status TEXT NOT NULL
        );
        CREATE TABLE greek_entries (
            headword TEXT NOT NULL,
            upos TEXT NOT NULL,
            etymology_number TEXT NOT NULL,
            senses_json TEXT NOT NULL
        );
        CREATE TABLE lsj_entries (
            entry_id TEXT NOT NULL,
            headword TEXT NOT NULL,
            senses_json TEXT NOT NULL,
            subordinate INTEGER NOT NULL
        );
        CREATE TABLE ls_entries (
            entry_id TEXT NOT NULL,
            headword TEXT NOT NULL,
            orth TEXT NOT NULL,
            senses_json TEXT NOT NULL,
            homograph INTEGER NOT NULL
        );
        """
    )
    connection.executemany("INSERT INTO metadata VALUES (?, ?)", metadata.items())
    if "entries" not in omit:
        connection.execute(
            "INSERT INTO entries VALUES ('de', 'haus', 'NOUN', '[]', '', '', '', '', '', '')"
        )
    if "greek_entries" not in omit:
        connection.execute("INSERT INTO greek_entries VALUES ('λόγος', 'NOUN', '', '[]')")
    if "lsj_entries" not in omit:
        connection.execute("INSERT INTO lsj_entries VALUES ('n1', 'λόγος', '[]', 0)")
    if "ls_entries" not in omit:
        connection.execute("INSERT INTO ls_entries VALUES ('n1', 'dico', 'dīco', '[]', 0)")
    connection.commit()
    connection.close()
    return path


def line_set(text: str) -> set[str]:
    return {line.strip() for line in text.splitlines()}


def test_attribution_names_every_source_attribution_and_pin(tmp_path: Path) -> None:
    module = load_script()
    index = write_index(tmp_path / "dictionary.sqlite", dict(ALL_METADATA))
    output = tmp_path / "ATTRIBUTION"

    assert module.main(["--index", str(index), "--output", str(output)]) == 0

    text = output.read_text(encoding="utf-8")
    lines = line_set(text)
    for source in ("wiktionary", "lsj", "lewis-short"):
        assert f"Source: {source}" in lines
    assert (
        "Attribution: Wiktionary contributors; CC BY-SA 4.0 / GFDL; "
        "extracted by Wiktextract and published by Kaikki.org; "
        "derived data remains share-alike"
    ) in lines
    assert "Pinned source: Kaikki.org Wiktextract enwiktionary JSONL" in lines
    assert "2026-12-25" in text
    assert "2026-12-26" in text
    assert "abc123" in text
    assert "deadbeef" in text
    assert f"PerseusDL/lexica@{PIN}" in text
    assert text.count(f"PerseusDL/lexica@{PIN}") == 2
    assert "CC BY-SA 4.0" in text
    assert "GFDL 1.3" in text
    assert stat.S_IMODE(output.stat().st_mode) == 0o644


def test_attribution_omits_sources_not_in_the_index(tmp_path: Path) -> None:
    module = load_script()
    metadata = {
        key: value for key, value in ALL_METADATA.items() if key not in {"lsj_pin", "ls_pin"}
    }
    index = write_index(
        tmp_path / "dictionary.sqlite",
        metadata,
        omit=frozenset({"greek_entries", "lsj_entries", "ls_entries"}),
    )
    output = tmp_path / "ATTRIBUTION"

    assert module.main(["--index", str(index), "--output", str(output)]) == 0

    lines = line_set(output.read_text(encoding="utf-8"))
    assert "Source: wiktionary" in lines
    assert "Source: lsj" not in lines
    assert "Source: lewis-short" not in lines


def test_check_fails_when_a_source_present_in_the_index_has_no_line(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = write_index(tmp_path / "dictionary.sqlite", dict(ALL_METADATA))
    attribution = tmp_path / "ATTRIBUTION"
    assert module.main(["--index", str(index), "--output", str(attribution)]) == 0
    assert module.main(["--index", str(index), "--check", str(attribution)]) == 0

    missing = tmp_path / "ATTRIBUTION.missing"
    missing.write_text(
        attribution.read_text(encoding="utf-8").replace("Source: lsj\n", ""),
        encoding="utf-8",
    )
    assert module.main(["--index", str(index), "--check", str(missing)]) == 1
    assert "Source: lsj" in capsys.readouterr().err


def test_generation_fails_when_the_index_has_a_source_without_a_notice(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    metadata = dict(ALL_METADATA)
    metadata["future_pin"] = "1234"
    index = write_index(tmp_path / "dictionary.sqlite", metadata)
    output = tmp_path / "ATTRIBUTION"

    assert module.main(["--index", str(index), "--output", str(output)]) == 1
    assert not output.exists()
    assert "future" in capsys.readouterr().err


def test_generation_fails_when_a_present_source_has_no_pin(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    metadata = dict(ALL_METADATA)
    del metadata["lsj_pin"]
    index = write_index(tmp_path / "dictionary.sqlite", metadata)
    output = tmp_path / "ATTRIBUTION"

    assert module.main(["--index", str(index), "--output", str(output)]) == 1
    assert not output.exists()
    assert "lsj_pin" in capsys.readouterr().err


def test_missing_index_fails_clearly(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    module = load_script()
    output = tmp_path / "ATTRIBUTION"

    assert module.main(["--index", str(tmp_path / "missing.sqlite"), "--output", str(output)]) == 1
    assert not output.exists()
    assert "missing.sqlite" in capsys.readouterr().err
