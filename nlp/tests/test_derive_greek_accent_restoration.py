"""The generated Greek accent-restoration artifact (ADR 0188 §6, D10)."""

from __future__ import annotations

import importlib.util
import json
import sys
from pathlib import Path
from types import ModuleType

import pytest


def load_script() -> ModuleType:
    path = Path(__file__).parents[1] / "scripts" / "derive_greek_accent_restoration.py"
    spec = importlib.util.spec_from_file_location("derive_greek_accent_restoration", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def entries(*lemmas: str) -> dict[str, list[tuple[str, list[dict]]]]:
    return {lemma: [("NOUN", [{"Gloss": "sense"}])] for lemma in lemmas}


def test_only_a_unique_accented_form_is_restored() -> None:
    module = load_script()

    mapping = module.derive(entries("είναι", "πότε", "ποτέ", "που", "πού", "και", "χώρα"))

    assert mapping["ειναι"] == "είναι"
    assert mapping["χωρα"] == "χώρα"
    assert "ποτε" not in mapping
    assert "που" not in mapping
    assert mapping["και"] == "και"


def test_a_polytonic_headword_folds_before_uniqueness() -> None:
    module = load_script()

    mapping = module.derive(entries("ιστορία", "ἱστορία"))

    assert mapping["ιστορια"] == "ιστορία"


def test_a_polytonic_only_headword_restores_the_monotonic_form() -> None:
    module = load_script()

    mapping = module.derive(entries("ὕδωρ"))

    assert mapping["υδωρ"] == "ύδωρ"


def test_a_multiword_or_non_word_lemma_is_left_out() -> None:
    module = load_script()

    mapping = module.derive(entries("είναι", "εί ναι", "εί1"))

    assert mapping == {"ειναι": "είναι"}


def test_render_is_byte_reproducible_and_check_rejects_staleness(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    output = tmp_path / "greek_accent_restoration.json"
    entries = {"είναι": [("AUX", [{"Gloss": "to be"}])], "χώρα": [("NOUN", [{"Gloss": "country"}])]}
    argv = ["derive_greek_accent_restoration.py", "--output", str(output)]

    monkeypatch.chdir(tmp_path)
    monkeypatch.setattr(module, "repository_roots", lambda: (tmp_path.resolve(),))
    monkeypatch.setattr(module, "read_entries", lambda _index: entries)
    monkeypatch.setattr(sys, "argv", argv)
    assert module.main() == 0
    first = output.read_text(encoding="utf-8")
    document = json.loads(first)
    assert document["version"] == module.ARTIFACT_VERSION
    assert document["restorations"] == {"ειναι": "είναι", "χωρα": "χώρα"}

    monkeypatch.setattr(sys, "argv", [*argv, "--check"])
    assert module.main() == 0
    assert "is current" in capsys.readouterr().out

    output.write_text(first + " ", encoding="utf-8")
    assert module.main() == 1
    assert "is stale" in capsys.readouterr().err


def test_a_path_outside_both_checkouts_is_rejected(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    module = load_script()
    monkeypatch.chdir(tmp_path)
    monkeypatch.setattr(module, "repository_roots", lambda: (tmp_path.resolve(),))
    monkeypatch.setattr(
        sys,
        "argv",
        ["derive_greek_accent_restoration.py", "--index", "../index.sqlite?mode=rwc"],
    )

    with pytest.raises(SystemExit, match=r"--index .* resolves outside this repository"):
        module.main()


def test_repository_roots_names_this_checkout() -> None:
    module = load_script()

    assert Path(__file__).resolve().parents[2] in module.repository_roots()
