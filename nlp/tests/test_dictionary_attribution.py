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
PERSEUS_CREDIT = (
    "Text provided under a CC BY-SA license by Perseus Digital Library, "
    "http://www.perseus.tufts.edu, with funding from "
    "The National Endowment for the Humanities."
)
PERSEUS_ACCESS_URL = "https://github.com/PerseusDL/lexica/"
MODIFICATIONS_LINE = (
    "Modifications: any modifications are offered to Perseus Digital Library at "
    "https://github.com/PerseusDL/lexica/issues"
)
AVAILABILITY_LINE = "Availability statement: left intact (reproduced unchanged above)"
LSJ_FILE_HEADER = (
    "File header: A Greek-English Lexicon (Machine readable text); "
    "Henry George Liddell and Robert Scott; revised and augmented by "
    "Sir Henry Stuart Jones with Roderick McKenzie; Clarendon Press, Oxford, 1940; "
    "ISBN 0198642261"
)
LEWIS_SHORT_FILE_HEADER = (
    "File header: A Latin Dictionary (founded on Andrews' edition of Freund's "
    "Latin dictionary); Charlton T. Lewis and Charles Short; Clarendon Press, Oxford, 1879; "
    "ISBN 0198642016"
)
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


def line_count(text: str, expected: str) -> int:
    return sum(1 for line in text.splitlines() if line.strip() == expected)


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
    assert "Dump date: 2026-12-25" in lines
    assert "Extraction date: 2026-12-26" in lines
    assert "Wiktextract commit: abc123" in lines
    assert "Source SHA-256: deadbeef" in lines
    pinned_line = f"Pinned revision: PerseusDL/lexica@{PIN}"
    assert pinned_line in lines
    assert line_count(text, pinned_line) == 2
    assert PERSEUS_CREDIT in lines
    assert line_count(text, PERSEUS_CREDIT) == 2
    assert f"Data accessed from {PERSEUS_ACCESS_URL} 2026-12-26." in lines
    assert line_count(text, f"Data accessed from {PERSEUS_ACCESS_URL} 2026-12-26.") == 2
    assert AVAILABILITY_LINE in lines
    assert line_count(text, AVAILABILITY_LINE) == 2
    assert MODIFICATIONS_LINE in lines
    assert line_count(text, MODIFICATIONS_LINE) == 2
    assert LSJ_FILE_HEADER in lines
    assert LEWIS_SHORT_FILE_HEADER in lines
    assert "Licence: CC BY-SA 4.0" in lines
    assert "Licence: CC BY-SA 4.0 or GFDL 1.3 (Wikimedia Terms of Use §7)" in lines
    assert "Licence text: licenses/CC-BY-SA-4.0.txt" in lines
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


@pytest.mark.parametrize(
    ("metadata", "expected"),
    [
        (
            {
                "extraction_date": "2026-12-26",
                "generated_at": "2026-12-27",
                "dump_date": "2026-12-25",
                "lsj_pin": PIN,
                "ls_pin": PIN,
            },
            "2026-12-26",
        ),
        (
            {
                "generated_at": "2026-12-27",
                "dump_date": "2026-12-25",
                "lsj_pin": PIN,
                "ls_pin": PIN,
            },
            "2026-12-27",
        ),
        ({"dump_date": "2026-12-25", "lsj_pin": PIN, "ls_pin": PIN}, "2026-12-25"),
    ],
)
def test_access_date_comes_from_index_metadata(
    tmp_path: Path, metadata: dict[str, str], expected: str
) -> None:
    module = load_script()
    index = write_index(tmp_path / "dictionary.sqlite", metadata)
    output = tmp_path / "ATTRIBUTION"

    assert module.main(["--index", str(index), "--output", str(output)]) == 0

    lines = line_set(output.read_text(encoding="utf-8"))
    assert f"Data accessed from {PERSEUS_ACCESS_URL} {expected}." in lines


def test_rejects_directory_index(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    module = load_script()
    index = tmp_path / "index-dir"
    index.mkdir()
    output = tmp_path / "ATTRIBUTION"

    assert module.main(["--index", str(index), "--output", str(output)]) == 1
    assert not output.exists()
    assert "regular file" in capsys.readouterr().err


def test_rejects_symlink_index(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    module = load_script()
    real = write_index(tmp_path / "dictionary.sqlite", dict(ALL_METADATA))
    link = tmp_path / "dictionary-link.sqlite"
    link.symlink_to(real)
    output = tmp_path / "ATTRIBUTION"

    assert module.main(["--index", str(link), "--output", str(output)]) == 1
    assert not output.exists()
    assert "symlink" in capsys.readouterr().err


def test_rejects_parent_traversal_output(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = write_index(tmp_path / "dictionary.sqlite", dict(ALL_METADATA))
    output = tmp_path / "sub" / ".." / "ATTRIBUTION"

    assert module.main(["--index", str(index), "--output", str(output)]) == 1
    assert ".." in capsys.readouterr().err


def test_rejects_directory_or_symlink_output(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = write_index(tmp_path / "dictionary.sqlite", dict(ALL_METADATA))

    directory = tmp_path / "output-dir"
    directory.mkdir()
    assert module.main(["--index", str(index), "--output", str(directory)]) == 1
    assert "regular file" in capsys.readouterr().err

    target = tmp_path / "target"
    target.write_text("original", encoding="utf-8")
    link = tmp_path / "output-link"
    link.symlink_to(target)
    assert module.main(["--index", str(index), "--output", str(link)]) == 1
    assert "symlink" in capsys.readouterr().err
    assert target.read_text(encoding="utf-8") == "original"


def test_rejects_directory_or_symlink_check(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = write_index(tmp_path / "dictionary.sqlite", dict(ALL_METADATA))
    attribution = tmp_path / "ATTRIBUTION"
    assert module.main(["--index", str(index), "--output", str(attribution)]) == 0

    directory = tmp_path / "check-dir"
    directory.mkdir()
    assert module.main(["--index", str(index), "--check", str(directory)]) == 1
    assert "regular file" in capsys.readouterr().err

    link = tmp_path / "ATTRIBUTION-link"
    link.symlink_to(attribution)
    assert module.main(["--index", str(index), "--check", str(link)]) == 1
    assert "symlink" in capsys.readouterr().err
