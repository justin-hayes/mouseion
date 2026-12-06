from __future__ import annotations

import importlib.util
import runpy
import sys
from pathlib import Path
from types import ModuleType

import pytest


def load_script() -> ModuleType:
    path = Path(__file__).parents[2] / "tools" / "generate-study-frequency.py"
    spec = importlib.util.spec_from_file_location("generate_study_frequency", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


class FakeWordfreq:
    """The one wordfreq call the generator makes, over fixed data."""

    def __init__(self, frequencies: dict[str, dict[str, float]]) -> None:
        self._frequencies = frequencies

    def get_frequency_dict(self, language: str, wordlist: str) -> dict[str, float]:
        assert wordlist in ("large", "small")
        return self._frequencies[language]


# One regular form per language, all well above the cutoff.
TABLES = {
    "de": {"Haus": 1e-2},
    "it": {"casa": 1e-2},
    "fr": {"maison": 1e-2},
    "el": {"σπίτι": 1e-2},
}


def prepare(module: ModuleType, monkeypatch, tmp_path: Path, version: str = "3.1.1") -> None:
    monkeypatch.setattr(module, "OUTPUT_DIR", tmp_path)
    monkeypatch.setitem(sys.modules, "wordfreq", FakeWordfreq(TABLES))
    monkeypatch.setattr(module.importlib.metadata, "version", lambda _name: version)


def test_fold_trims_lowercases_and_folds_final_sigma() -> None:
    module = load_script()

    assert module.fold("  Haus  ") == "haus"
    assert module.fold("λόγος") == "λόγοσ"
    assert module.fold("  ") == ""


def test_zipf_frequency_is_a_log10_per_billion_score() -> None:
    module = load_script()

    assert module.zipf_frequency(1e-9) == pytest.approx(0.0)
    assert module.zipf_frequency(1e-3) == pytest.approx(6.0)


def test_table_bytes_skips_forms_below_the_cutoff_and_merges_folded_forms(
    monkeypatch,
) -> None:
    module = load_script()
    frequencies = {
        "de": {
            "Haus": 1e-2,  # Zipf 7.0
            "haus": 1e-3,  # same folded form, lower score
            "Grenze": 1e-7,  # exactly at the Zipf 2.0 cutoff
            "selten": 1e-8,  # Zipf 1.0, below the cutoff
            "  ": 1e-2,  # folds away to nothing
        }
    }
    monkeypatch.setitem(sys.modules, "wordfreq", FakeWordfreq(frequencies))

    generated = module.table_bytes("de", "large")

    assert generated == b"grenze\t2.00\nhaus\t7.00\n"


def test_main_writes_every_table(monkeypatch, tmp_path: Path, capsys) -> None:
    module = load_script()
    prepare(module, monkeypatch, tmp_path)
    monkeypatch.setattr(sys, "argv", ["generate-study-frequency.py"])

    assert module.main() == 0

    assert (tmp_path / "de.txt").read_text(encoding="utf-8") == "haus\t7.00\n"
    assert (tmp_path / "el.txt").read_text(encoding="utf-8") == "σπίτι\t7.00\n"
    assert "wrote de.txt, it.txt, fr.txt, el.txt" in capsys.readouterr().out


def test_main_check_passes_when_the_tables_match(monkeypatch, tmp_path: Path) -> None:
    module = load_script()
    prepare(module, monkeypatch, tmp_path)
    monkeypatch.setattr(sys, "argv", ["generate-study-frequency.py"])
    assert module.main() == 0
    monkeypatch.setattr(sys, "argv", ["generate-study-frequency.py", "--check"])

    assert module.main() == 0


def test_main_check_fails_when_a_table_is_stale(monkeypatch, tmp_path: Path, capsys) -> None:
    module = load_script()
    prepare(module, monkeypatch, tmp_path)
    (tmp_path / "de.txt").write_text("haus\t1.00\n", encoding="utf-8")
    # it.txt, fr.txt and el.txt do not exist at all, which is stale too.
    monkeypatch.setattr(sys, "argv", ["generate-study-frequency.py", "--check"])

    assert module.main() == 1
    error = capsys.readouterr().err
    assert "committed Study frequency tables differ for: de, it, fr, el" in error
    assert "make study-frequency-tables" in error


def test_main_rejects_a_wordfreq_version_other_than_the_pin(
    monkeypatch, tmp_path: Path, capsys
) -> None:
    module = load_script()
    prepare(module, monkeypatch, tmp_path, version="3.0.0")
    monkeypatch.setattr(sys, "argv", ["generate-study-frequency.py"])

    assert module.main() == 1
    assert "wordfreq 3.1.1 is required; found 3.0.0" in capsys.readouterr().err
    assert not (tmp_path / "de.txt").exists()


def test_script_entry_point_exits_with_main_status(monkeypatch, tmp_path: Path, capsys) -> None:
    module = load_script()
    prepare(module, monkeypatch, tmp_path)
    # The real tables cannot match the fake data, so --check exits 1 without
    # writing; the script's own exit status reaches the shell.
    monkeypatch.setattr(sys, "argv", ["generate-study-frequency.py", "--check"])

    with pytest.raises(SystemExit) as exit:
        runpy.run_path(str(module.__file__), run_name="__main__")

    assert exit.value.code == 1
    assert "committed Study frequency tables differ" in capsys.readouterr().err
