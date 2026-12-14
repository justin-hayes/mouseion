from __future__ import annotations

import importlib.util
import json
import sqlite3
import subprocess
import sys
from pathlib import Path
from types import ModuleType

import pytest


def load_script() -> ModuleType:
    path = Path(__file__).parents[1] / "scripts" / "derive_greek_lemma_repair.py"
    spec = importlib.util.spec_from_file_location("derive_greek_lemma_repair", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def sense(gloss: str, *tags: str) -> dict:
    return {"Gloss": gloss, "Tags": list(tags)}


def build_index(path: Path) -> None:
    """Write the smallest index whose form-of/alt-of graph exercises the table."""
    rows = [
        ("βλέπω", "VERB", [sense("to see")]),
        ("είδα", "VERB", [sense("first-person singular simple past of βλέπω (vlépo)", "form-of")]),
        ("μαθαίνω", "VERB", [sense("to learn")]),
        ("μάθει", "VERB", [sense("active nonfinite form of μαθαίνω (mathaíno)")]),
        ("βιβλίο", "NOUN", [sense("book")]),
        ("βιβλία", "NOUN", [sense("nominative plural of βιβλίο (vivlío)", "form-of")]),
        ("σπίτι", "NOUN", [sense("house")]),
        ("σπιτάκι", "NOUN", [sense("diminutive of σπίτι (spíti)", "diminutive", "form-of")]),
        ("πλένω", "VERB", [sense("to wash")]),
        ("πλένομαι", "VERB", [sense("passive of πλένω (pléno)", "form-of", "passive")]),
        ("πλύθηκα", "VERB", [sense("first-person singular simple past of πλένομαι", "form-of")]),
        ("φοβάμαι", "VERB", [sense("to fear")]),
        ("φοβάσαι", "VERB", [sense("second-person singular present of φοβάμαι", "form-of")]),
        ("λέω", "VERB", [sense("to say")]),
        ("λέγω", "VERB", [sense("alternative form of λέω (léo)", "alt-of")]),
        ("πηγαίνω", "VERB", [sense("to go")]),
        ("πάω", "VERB", [sense("alternative form of πηγαίνω (pigaíno)", "alt-of")]),
        ("πάμε", "VERB", [sense("first-person plural present of πάω (páo)", "form-of")]),
        ("ντύνω", "VERB", [sense("to dress someone")]),
        ("ντύνομαι", "VERB", [sense("to dress oneself")]),
        ("ντύθηκα", "VERB", [sense("first-person singular simple past of ντύνομαι", "form-of")]),
        ("γιαγιά", "NOUN", [sense("grandmother")]),
        ("ίντερνετ", "NOUN", [sense("internet")]),
        ("χθεσ", "ADV", [sense("yesterday")]),
        ("χτεσ", "ADV", [sense("alternative form of χθες", "alt-of")]),
        ("σπάνιο", "ADJ", [sense("rare")]),
        ("σπάνια", "ADJ", [sense("neuter plural of σπάνιο (spánio)", "form-of")]),
        ("φτωχόσ", "ADJ", [sense("poor")]),
        (
            "φτωχοί",
            "ADJ",
            [sense("nominative masculine plural of φτωχός", "form-of", "masculine", "plural")],
        ),
        ("φτωχοί", "NOUN", [sense("the poor", "masculine", "plural")]),
        (
            "φτωχούσ",
            "NOUN",
            [sense("accusative masculine plural of φτωχοί", "form-of", "masculine", "plural")],
        ),
        ("μερικοί", "PRON", [sense("some")]),
        (
            "μερικοί",
            "ADJ",
            [sense("nominative masculine plural of μερικός", "form-of", "masculine", "plural")],
        ),
        ("μερικέσ", "PRON", [sense("feminine plural of μερικοί", "form-of")]),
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


def build_frequency(path: Path) -> None:
    forms = [
        "βλέπω",
        "είδα",
        "μαθαίνω",
        "μάθει",
        "βιβλίο",
        "βιβλία",
        "σπίτι",
        "σπιτάκι",
        "πλένω",
        "πλένομαι",
        "πλύθηκα",
        "φοβάμαι",
        "φοβάσαι",
        "λέω",
        "λέγω",
        "πηγαίνω",
        "πάω",
        "πάμε",
        "ντύνω",
        "ντύνομαι",
        "ντύθηκα",
        "γιαγιά",
        "ίντερνετ",
        "χθεσ",
        "χτεσ",
        "φτωχούσ",
        "μερικέσ",
    ]
    path.write_text("".join(f"{form}\t4.0\n" for form in forms), encoding="utf-8")


def derive(module: ModuleType, tmp_path: Path):
    index = tmp_path / "index.sqlite"
    frequency = tmp_path / "el.txt"
    build_index(index)
    build_frequency(frequency)
    return module.derive(module.read_entries(index), module.read_frequency(frequency))


def test_form_of_rows_map_to_the_unique_headword(monkeypatch, tmp_path: Path) -> None:
    module = load_script()

    forms, _headwords, _surface = derive(module, tmp_path)
    table = {(row["form"], row["upos"]): row["lemma"] for row in forms}

    assert table[("είδα", "VERB")] == "βλέπω"
    # The index describes this relation in the gloss without the form-of tag.
    assert table[("μάθει", "VERB")] == "μαθαίνω"
    assert table[("βιβλία", "NOUN")] == "βιβλίο"
    assert table[("φοβάσαι", "VERB")] == "φοβάμαι"
    assert table[("χτεσ", "ADV")] == "χθεσ"


def test_diminutive_relations_keep_their_own_headword(monkeypatch, tmp_path: Path) -> None:
    module = load_script()

    forms, _headwords, _surface = derive(module, tmp_path)

    assert not any(row["form"] == "σπιτάκι" for row in forms)


def test_a_nominalised_masculine_plural_is_not_a_noun_target(monkeypatch, tmp_path: Path) -> None:
    """ADR 0188 §7: *φτωχούς* NOUN never becomes the nominalised *φτωχοί*."""
    module = load_script()

    forms, headwords, _surface = derive(module, tmp_path)
    table = {(row["form"], row["upos"]): row["lemma"] for row in forms}

    assert ("φτωχούσ", "NOUN") not in table
    # The nominalised row stays an ordinary-sense headword the analyzer keeps.
    assert "φτωχοί" in headwords["NOUN"]
    # Another POS of a masculine-plural lemma is still a target.
    assert table[("μερικέσ", "PRON")] == "μερικοί"


def test_a_passive_of_entry_is_followed_to_its_active(monkeypatch, tmp_path: Path) -> None:
    module = load_script()

    forms, _headwords, _surface = derive(module, tmp_path)
    table = {(row["form"], row["upos"]): row["lemma"] for row in forms}

    assert table[("πλύθηκα", "VERB")] == "πλένω"
    # ADR 0188 §1 calls the dictionary's own-sense ντύνομαι compositional.
    assert table[("ντύθηκα", "VERB")] == "ντύνω"


def test_a_form_the_study_table_cannot_study_is_not_in_the_table(
    monkeypatch, tmp_path: Path
) -> None:
    module = load_script()

    forms, _headwords, _surface = derive(module, tmp_path)

    assert not any(row["form"] == "σπάνια" for row in forms)


def test_headword_evidence_separates_ordinary_rows_from_surface_headwords(
    monkeypatch, tmp_path: Path
) -> None:
    module = load_script()

    _forms, headwords, surface = derive(module, tmp_path)
    headword_rows = {(lemma, upos) for upos, lemmas in headwords.items() for lemma in lemmas}
    surface_rows = {(lemma, upos) for upos, lemmas in surface.items() for lemma in lemmas}

    # An alt-of row is not a form-of entry, so the repair keeps its lemma.
    assert ("λέγω", "VERB") in headword_rows
    assert ("λέγω", "VERB") not in surface_rows
    # A form-of-only row is absent, so its lemma is repaired.
    assert ("βιβλία", "NOUN") not in headword_rows
    # A surface headword has an ordinary sense in exactly one POS.
    assert ("γιαγιά", "NOUN") in surface_rows
    assert ("πλένομαι", "VERB") not in surface_rows


def test_render_is_byte_reproducible_and_check_rejects_staleness(
    monkeypatch, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    module = load_script()
    index = tmp_path / "index.sqlite"
    frequency = tmp_path / "el.txt"
    output = tmp_path / "greek_lemma_repair.json"
    build_index(index)
    build_frequency(frequency)
    argv = [
        "derive_greek_lemma_repair.py",
        "--index",
        str(index),
        "--frequency",
        str(frequency),
        "--output",
        str(output),
    ]

    monkeypatch.chdir(tmp_path)
    monkeypatch.setattr(module, "repository_roots", lambda: (tmp_path.resolve(),))
    monkeypatch.setattr(sys, "argv", argv)
    assert module.main() == 0
    first = output.read_text(encoding="utf-8")
    document = json.loads(first)
    assert document["version"] == 1
    assert document["forms"]
    assert document["headwords"]["VERB"]
    assert document["surface_headwords"]["NOUN"]

    monkeypatch.setattr(sys, "argv", [*argv, "--check"])
    assert module.main() == 0
    assert "is current" in capsys.readouterr().out

    output.write_text(first + " ", encoding="utf-8")
    assert module.main() == 1
    assert "is stale" in capsys.readouterr().err


def two_checkouts(tmp_path: Path) -> tuple[Path, Path]:
    worktree = tmp_path / "worktree"
    main = tmp_path / "main"
    worktree.mkdir()
    main.mkdir()
    return worktree.resolve(), main.resolve()


def test_a_path_inside_the_main_checkout_is_accepted_from_a_worktree(
    monkeypatch, tmp_path: Path
) -> None:
    module = load_script()
    worktree, main = two_checkouts(tmp_path)
    index = main / "dictionary" / "dictionary-index.sqlite"
    monkeypatch.chdir(worktree)

    resolved = module.confined(index, "--index", (worktree, main))

    assert resolved == index
    assert module.confined(Path("nlp/out.json"), "--output", (worktree, main)) == (
        worktree / "nlp" / "out.json"
    )


def test_a_path_outside_both_checkouts_is_rejected(monkeypatch, tmp_path: Path) -> None:
    module = load_script()
    worktree, main = two_checkouts(tmp_path)
    monkeypatch.chdir(worktree)
    monkeypatch.setattr(module, "repository_roots", lambda: (worktree, main))
    monkeypatch.setattr(
        sys, "argv", ["derive_greek_lemma_repair.py", "--index", "../index.sqlite?mode=rwc"]
    )

    with pytest.raises(SystemExit, match=r"--index .* resolves outside this repository"):
        module.main()


def test_a_symlink_out_of_the_checkouts_is_rejected(monkeypatch, tmp_path: Path) -> None:
    module = load_script()
    worktree, main = two_checkouts(tmp_path)
    outside = tmp_path / "outside.sqlite"
    outside.write_bytes(b"")
    link = worktree / "index.sqlite"
    link.symlink_to(outside)
    monkeypatch.chdir(worktree)

    with pytest.raises(SystemExit, match=r"--index .* resolves outside this repository"):
        module.confined(Path("index.sqlite"), "--index", (worktree, main))


def test_repository_roots_names_this_checkout() -> None:
    module = load_script()

    roots = module.repository_roots()

    assert Path(__file__).resolve().parents[2] in roots


def test_repository_roots_adds_the_main_checkout_of_a_worktree(monkeypatch, tmp_path: Path) -> None:
    module = load_script()
    derivation = importlib.import_module("greek_derivation")
    worktree, main = two_checkouts(tmp_path)
    completed = subprocess.CompletedProcess(
        [], 0, stdout=f"{worktree}\n{main / '.git'}\n", stderr=""
    )
    monkeypatch.setattr(derivation.subprocess, "run", lambda *_args, **_kwargs: completed)

    assert module.repository_roots() == (worktree, main)


def test_repository_roots_fails_outside_a_repository(monkeypatch, tmp_path: Path) -> None:
    module = load_script()
    monkeypatch.chdir(tmp_path)
    monkeypatch.delenv("GIT_DIR", raising=False)
    monkeypatch.setenv("GIT_CEILING_DIRECTORIES", str(tmp_path.parent))

    with pytest.raises(SystemExit, match="cannot find this repository's checkouts"):
        module.repository_roots()


def test_repository_roots_fails_without_git(monkeypatch) -> None:
    load_script()
    derivation = importlib.import_module("greek_derivation")
    monkeypatch.setattr(derivation.shutil, "which", lambda _name: None)

    with pytest.raises(SystemExit, match="git is not on PATH"):
        derivation.repository_roots()


def test_a_missing_index_is_reported(tmp_path: Path) -> None:
    module = load_script()

    with pytest.raises(SystemExit, match="not a file"):
        module.read_entries(tmp_path / "missing.sqlite")
