from __future__ import annotations

import gzip
import hashlib
import importlib.util
import io
import json
import os
import sqlite3
import stat
import subprocess
import sys
from datetime import date
from pathlib import Path
from xml.etree import ElementTree

import pytest


def load_script():
    path = Path(__file__).parents[1] / "scripts" / "derive_dictionary_index.py"
    spec = importlib.util.spec_from_file_location("derive_dictionary_index", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    # Register before exec: dataclasses resolves `from __future__ import
    # annotations` string annotations through sys.modules[cls.__module__].
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def test_script_runs_without_pythonpath():
    # `make dictionary-index` runs the script with no PYTHONPATH, so it must
    # find mouseion_nlp and the generated protobuf modules on its own.
    path = Path(__file__).parents[1] / "scripts" / "derive_dictionary_index.py"
    env = {key: value for key, value in os.environ.items() if key != "PYTHONPATH"}
    result = subprocess.run(  # noqa: S603 - fixed interpreter and script path
        [sys.executable, "-I", str(path), "--help"],
        capture_output=True,
        text=True,
        env=env,
        check=False,
    )
    assert result.returncode == 0, result.stderr


def test_fixture_derives_filtered_entries_and_metadata(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_fixture.jsonl",
        output,
        "dump-2026-09-14",
    )

    connection = sqlite3.connect(output)
    assert connection.execute(
        "SELECT value FROM metadata WHERE key = 'provider_version'"
    ).fetchone() == ("dump-2026-09-14",)
    assert connection.execute("SELECT value FROM metadata WHERE key = 'license'").fetchone() == (
        "Wiktionary-derived data: CC BY-SA 4.0 / GFDL",
    )
    assert connection.execute(
        "SELECT value FROM metadata WHERE key = 'attribution'"
    ).fetchone() == ("Wiktionary contributors; CC BY-SA 4.0 / GFDL",)
    assert connection.execute(
        "SELECT value FROM metadata WHERE key = 'index_format'"
    ).fetchone() == ("16",)
    row = connection.execute(
        "SELECT language, lemma, upos, senses_json, gender, article, plural FROM entries WHERE lemma = 'haus'"
    ).fetchone()
    assert row[:3] == ("de", "haus", "NOUN")
    assert json.loads(row[3])[0]["Gloss"] == "house"
    assert row[4:] == ("Neut", "das", "Häuser")
    assert connection.execute("SELECT count(*) FROM entries").fetchone() == (7,)
    assert connection.execute(
        "SELECT count(*) FROM entries WHERE lemma = 'unbekannt'"
    ).fetchone() == (0,)
    assert connection.execute("SELECT ipa FROM entries WHERE lemma = 'albero'").fetchone() == ("",)
    assert set(connection.execute("SELECT DISTINCT language FROM entries").fetchall()) == {
        ("de",),
        ("it",),
    }
    for (senses_json,) in connection.execute("SELECT senses_json FROM entries"):
        senses = json.loads(senses_json)
        assert senses
        assert all(sense["Gloss"].strip() for sense in senses)
    assert connection.execute(
        "SELECT upos, plural, senses_json FROM entries WHERE lemma IN ('aufstehen', 'gut') ORDER BY lemma"
    ).fetchall() == [
        (
            "VERB",
            "",
            '[{"Gloss":"to get up","Examples":[],"Topics":[],"Tags":[],"Phrase":"","Gender":"","Article":"","Plural":"","IPA":""}]',
        ),
        (
            "ADJ",
            "",
            '[{"Gloss":"good","Examples":[],"Topics":[],"Tags":[],"Phrase":"","Gender":"","Article":"","Plural":"","IPA":""}]',
        ),
    ]
    italian = connection.execute(
        "SELECT lemma, gender, article, plural FROM entries WHERE language = 'it' ORDER BY lemma"
    ).fetchall()
    assert italian == [
        ("albero", "Masc", "l'", "alberi"),
        ("casa", "Fem", "la", "case"),
        ("libro", "Masc", "il", "libri"),
        ("zaino", "Masc", "lo", "zaini"),
    ]
    connection.close()


def test_gzipped_dump_is_a_supported_input(tmp_path: Path):
    module = load_script()
    source = Path(__file__).parents[1] / "testdata" / "dictionary_fixture.jsonl"
    compressed = tmp_path / "kaikki.json.gz"
    with gzip.open(compressed, "wt", encoding="utf-8") as output:
        output.write(source.read_text(encoding="utf-8"))

    index = tmp_path / "dictionary.sqlite"
    module.derive(compressed, index, "dump-2026-09-14")

    connection = sqlite3.connect(index)
    assert connection.execute("SELECT count(*) FROM entries").fetchone() == (7,)
    connection.close()


def test_definite_plural_forms_fall_back_to_noun_gender(tmp_path: Path):
    module = load_script()
    source = tmp_path / "articles.jsonl"
    source.write_text(
        "\n".join(
            json.dumps(
                {
                    "word": word,
                    "lang_code": "de",
                    "pos": "noun",
                    "tags": [gender],
                    "senses": [{"glosses": [word]}],
                    "forms": [{"form": form, "tags": ["definite", "nominative", "plural"]}],
                }
            )
            for word, gender, form in [
                ("Gauner", "masculine", "Gauner"),
                ("Feigheit", "feminine", "Feigheiten"),
            ]
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert connection.execute("SELECT lemma, article FROM entries ORDER BY lemma").fetchall() == [
        ("feigheit", "die"),
        ("gauner", "der"),
    ]
    connection.close()


def test_ambiguous_gender_does_not_derive_an_article(tmp_path: Path):
    module = load_script()
    source = tmp_path / "ambiguous.jsonl"
    source.write_text(
        json.dumps(
            {
                "word": "λέξη",
                "lang_code": "el",
                "pos": "noun",
                "tags": ["masculine", "feminine"],
                "senses": [{"glosses": ["word"]}],
            },
            ensure_ascii=False,
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert connection.execute("SELECT gender, article FROM entries").fetchone() == ("", "")
    connection.close()


def test_valid_nominative_article_wins_across_colliding_source_records(tmp_path: Path):
    module = load_script()
    source = tmp_path / "colliding.jsonl"
    source.write_text(
        "\n".join(
            json.dumps(item, ensure_ascii=False)
            for item in [
                {
                    "word": "ΟΔΌΣ",
                    "lang_code": "el",
                    "pos": "noun",
                    "tags": ["masculine"],
                    "senses": [{"glosses": ["road"]}],
                },
                {
                    "word": "οδός",
                    "lang_code": "el",
                    "pos": "noun",
                    "tags": ["feminine"],
                    "senses": [{"glosses": ["way"]}],
                    "forms": [{"form": "η", "tags": ["definite", "nominative", "singular"]}],
                },
            ]
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert connection.execute("SELECT gender, article FROM entries").fetchone() == ("", "η")
    connection.close()


def test_captured_kaikki_forms_fall_back_to_noun_gender(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_article_forms.jsonl",
        output,
        "fixture-v1",
    )

    connection = sqlite3.connect(output)
    assert connection.execute("SELECT lemma, article FROM entries ORDER BY lemma").fetchall() == [
        ("feigheit", "die"),
        ("gauner", "der"),
    ]
    connection.close()


def test_captured_kaikki_ipa_is_normalized(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_article_forms.jsonl",
        output,
        "fixture-v1",
    )

    connection = sqlite3.connect(output)
    assert connection.execute("SELECT ipa FROM entries WHERE lemma = 'feigheit'").fetchone() == (
        "/ˈfaɪ̯kaɪ̯t/",
    )
    assert connection.execute("SELECT ipa FROM entries WHERE lemma = 'gauner'").fetchone() == (
        "/ˈɡaʊ̯nər/",
    )
    connection.close()


def test_derivation_normalizes_ipa_and_extracts_principal_parts(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_form_presentation.jsonl",
        output,
        "fixture-v1",
    )

    connection = sqlite3.connect(output)
    rows = {
        lemma: (ipa, principal_parts)
        for lemma, ipa, principal_parts in connection.execute(
            "SELECT lemma, ipa, principal_parts FROM entries"
        )
    }
    gehen_senses = json.loads(
        connection.execute("SELECT senses_json FROM entries WHERE lemma = 'gehen'").fetchone()[0]
    )
    connection.close()
    assert rows == {
        "gehen": ("/ˈɡeːən/", "geht · ging · gegangen"),
        "regnen": ("", ""),
        "wasser": ("/ˈvasɐ/", ""),
        "föhn": ("", ""),
        "andare": ("/anˈda.re/", ""),
    }
    assert gehen_senses[0]["IPA"] == "/ˈɡeːən/"


def test_derivation_extracts_italian_principal_parts_from_tagged_forms(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_italian_principal_parts.jsonl",
        output,
        "fixture-v1",
    )

    connection = sqlite3.connect(output)
    rows = dict(connection.execute("SELECT lemma, principal_parts FROM entries"))
    connection.close()
    assert rows == {
        "andare": "vado · andai · andato · essere",
        "passare": "passo · passai · passato · essere/avere",
        "prendere": "prendo · presi · preso · avere",
        "vedere": "vedo · vidi · visto · avere",
        "essere": "sono · fui · stato · essere",
        "venire": "vengo · venni · venuto · essere",
        "nostop": "",
        "sparire": "sparo · sparii · sparito",
        "rarità": "",
        "accadere": "",
    }


def test_derivation_extracts_french_verb_forms_from_tagged_forms(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_french_verb_forms.jsonl",
        output,
        "fixture-v1",
    )

    connection = sqlite3.connect(output)
    rows = dict(connection.execute("SELECT lemma, principal_parts FROM entries"))
    connection.close()
    assert rows == {
        "venir": "venu · être",
        "prendre": "pris · avoir",
        "passer": "passé · avoir/être",
        "vêtir": "vêtu · avoir",
        "bénir": "bénit · avoir",
        "falloir": "fallu · avoir",
        "férir": "",
        "gésir": "",
        "haïr": "",
    }


def test_italian_spelling_keeps_only_the_final_accent():
    module = load_script()

    assert module.italian_plain_spelling("andò") == "andò"
    assert module.italian_plain_spelling("poté") == "poté"
    assert module.italian_plain_spelling("sarò") == "sarò"
    assert module.italian_plain_spelling("vàdo") == "vado"
    assert module.italian_plain_spelling("andài") == "andai"
    assert module.italian_plain_spelling("prési") == "presi"
    assert module.italian_plain_spelling("hò") == "ho"


def test_downloader_uses_mouseion_cache_without_external_dependency(monkeypatch, tmp_path: Path):
    module = load_script()
    monkeypatch.setenv("XDG_CACHE_HOME", str(tmp_path))

    assert module.download_cache_path() == tmp_path / "mouseion" / "raw-wiktextract-data.jsonl.gz"


def test_derived_index_is_readable_by_the_nonroot_container(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_fixture.jsonl",
        output,
        "dump-2026-09-14",
    )

    assert stat.S_IMODE(output.stat().st_mode) == 0o644


def test_german_fixture_keys_match_runtime_lookup_keys(tmp_path: Path):
    module = load_script()
    fixture = Path(__file__).parents[1] / "testdata" / "german_normalization_parity.jsonl"
    output = tmp_path / "dictionary.sqlite"
    module.derive(fixture, output, "dump-2026-09-14")

    expected = {}
    for line in fixture.read_text(encoding="utf-8").splitlines():
        item = json.loads(line)
        expected[item["word"]] = item["runtime_lookup_key"]
        assert module.normalize("de", item["word"]) == item["runtime_lookup_key"]

    connection = sqlite3.connect(output)
    actual = dict(connection.execute("SELECT lemma, senses_json FROM entries").fetchall())
    connection.close()
    assert set(actual) == set(expected.values())


def test_french_normalization_matches_the_committed_parity_fixture():
    module = load_script()
    fixture = Path(__file__).parents[1] / "testdata" / "french_normalization_parity.jsonl"

    rows = 0
    for line in fixture.read_text(encoding="utf-8").splitlines():
        item = json.loads(line)
        rows += 1
        assert module.normalize("fr", item["raw"]) == item["canonical"]
    assert rows > 0
    # The same profile Go's runtime lookup applies, so a curly-apostrophe
    # lemma finds the ASCII-apostrophe entry.
    assert module.normalize("fr", "aujourd\u2019hui") == "aujourd'hui"


def test_french_fixture_derives_gender_h_status_plural_and_ipa(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_french_fixture.jsonl",
        output,
        "dump-2026-09-02",
    )

    connection = sqlite3.connect(output)
    rows = {
        (lemma, upos): (gender, plural, ipa, h_status, principal_parts)
        for lemma, upos, gender, plural, ipa, h_status, principal_parts in connection.execute(
            "SELECT lemma, upos, gender, plural, ipa, h_status, principal_parts FROM entries"
        )
    }
    connection.close()

    # Aspirated-h evidence is recorded, and the noun keeps its regular plural.
    assert rows[("hache", "NOUN")] == ("Fem", "haches", "/aʃ/", "aspirated", "")
    # A missing aspirated-h category is unknown, never mute; the head template
    # marks the noun invariable.
    assert rows[("héros", "NOUN")] == ("Masc", "invariable", "/e.ʁo/", "", "")
    assert rows[("prix", "NOUN")] == ("Masc", "invariable", "/pʁi/", "", "")
    # The optional schwa is preserved verbatim.
    assert rows[("souvenir", "NOUN")][2] == "/su.v(ə).niʁ/"
    # IPA tagged only with a non-European region is omitted.
    assert rows[("char", "NOUN")][2] == ""
    # A transcription carrying France among other regional tags is kept.
    assert rows[("timbre", "NOUN")][2] == "/tɛ̃bʁ/"
    # France and Europe tags are accepted; the first accepted transcription wins.
    assert rows[("café", "NOUN")][2] == "/ka.fe/"
    # No French principal parts, even where a German-shaped head expansion
    # would have matched.
    assert rows[("aller", "VERB")][4] == ""
    assert rows[("aller", "VERB")][2] == ""
    # Gender and aspirated-h evidence are recorded on NOUN rows only.
    assert rows[("rapide", "ADJ")][0] == ""
    assert rows[("héroïque", "ADJ")][3] == ""
    # The canonical lemma folds the typographic apostrophe.
    assert ("aujourd'hui", "ADV") in rows


def test_french_invariable_reads_head_template_expansions():
    module = load_script()

    # Non-mapping templates are skipped, and only a whole-word "invariable"
    # marker counts.
    assert module.french_invariable(
        {"head_templates": ["not a mapping", {"expansion": "prix m (invariable)"}]}
    )
    assert module.french_invariable(
        {"head_templates": [{"expansion": "héros m (invariable, feminine héroïne)"}]}
    )
    assert not module.french_invariable(
        {"head_templates": [{"expansion": "hache f (plural haches)"}]}
    )
    assert not module.french_invariable({"head_templates": [{"expansion": "invariables"}]})


def test_french_derivation_writes_no_form_of_tables(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        json.dumps(
            {
                "word": "voiles",
                "lang_code": "fr",
                "pos": "noun",
                "senses": [
                    {
                        "glosses": ["plural of voile"],
                        "tags": ["form-of", "plural"],
                        "form_of": [{"word": "voile"}],
                    }
                ],
            },
            ensure_ascii=False,
        )
        + "\n\n",
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert connection.execute(
        "SELECT value FROM metadata WHERE key = 'index_format'"
    ).fetchone() == ("16",)
    tables = {
        name
        for (name,) in connection.execute(
            "SELECT name FROM sqlite_master WHERE name LIKE 'french_%'"
        )
    }
    connection.close()

    assert tables == set()


def test_sound_ipa_skips_unusable_sounds():
    module = load_script()

    assert module.sound_ipa("not a mapping", "fr") == ""
    assert module.sound_ipa({"ipa": "   "}, "fr") == ""
    assert module.sound_ipa({"ipa": "/a/", "note": "before a vowel"}, "fr") == ""
    assert module.sound_ipa({"ipa": "/haʃ/", "tags": ["Louisiana"]}, "fr") == ""
    assert module.sound_ipa({"ipa": "/su.v(ə).niʁ/"}, "fr") == "/su.v(ə).niʁ/"
    # Non-French languages still strip optional segments.
    assert module.sound_ipa({"ipa": "/ˈɡeː(h)ən/", "tags": ["standard"]}, "de") == "/ˈɡeːən/"


def test_derivation_records_dump_extraction_and_source_hash(tmp_path: Path):
    module = load_script()
    source = Path(__file__).parents[1] / "testdata" / "dictionary_french_fixture.jsonl"
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        source,
        output,
        "dump=2026-09-02;extraction=2026-10-03",
        module.SourceMetadata(dump_date="2026-09-02", extraction_date="2026-10-03"),
    )

    connection = sqlite3.connect(output)
    provenance = dict(connection.execute("SELECT key, value FROM metadata").fetchall())
    connection.close()
    assert provenance["dump_date"] == "2026-09-02"
    assert provenance["extraction_date"] == "2026-10-03"
    assert provenance["source_sha256"] == hashlib.sha256(source.read_bytes()).hexdigest()


def test_modern_greek_keys_use_nfc_casefold_normalization(tmp_path: Path):
    module = load_script()
    source = tmp_path / "greek.jsonl"
    source.write_text(
        "\n".join(
            json.dumps(
                {
                    "word": word,
                    "lang_code": "el",
                    "pos": "noun",
                    "senses": [{"glosses": [word]}],
                },
                ensure_ascii=False,
            )
            for word in ["ΟΔΟΣ", "οδός", "που\u0301", "που"]
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    actual = {lemma for (lemma,) in connection.execute("SELECT lemma FROM entries ORDER BY lemma")}
    connection.close()
    assert actual == {"οδοσ", "οδόσ", "πού", "που"}


def test_modern_greek_fixture_preserves_dictionary_morphology(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_greek_fixture.jsonl",
        output,
        "fixture-v1",
    )

    connection = sqlite3.connect(output)
    rows = {
        lemma: (upos, json.loads(senses), gender, article, plural, ipa, principal_parts)
        for lemma, upos, senses, gender, article, plural, ipa, principal_parts in connection.execute(
            "SELECT lemma, upos, senses_json, gender, article, plural, ipa, principal_parts FROM entries"
        )
    }
    connection.close()

    assert rows["άνθρωποσ"] == (
        "NOUN",
        [
            {
                "Gloss": "person",
                "Examples": [],
                "Topics": [],
                "Tags": ["masculine"],
                "Phrase": "",
                "Gender": "Masc",
                "Article": "ο",
                "Plural": "άνθρωποι",
                "IPA": "/ˈanθropos/",
            }
        ],
        "Masc",
        "ο",
        "άνθρωποι",
        "/ˈanθropos/",
        "",
    )
    assert rows["πόλη"][:5] == (
        "NOUN",
        [
            {
                "Gloss": "city",
                "Examples": [],
                "Topics": [],
                "Tags": ["feminine"],
                "Phrase": "",
                "Gender": "Fem",
                "Article": "η",
                "Plural": "πόλεις",
                "IPA": "",
            }
        ],
        "Fem",
        "η",
        "πόλεις",
    )
    assert rows["σπίτι"][:5] == (
        "NOUN",
        [
            {
                "Gloss": "house",
                "Examples": [],
                "Topics": [],
                "Tags": ["neuter"],
                "Phrase": "",
                "Gender": "Neut",
                "Article": "το",
                "Plural": "σπίτια",
                "IPA": "/ˈspi.ti/",
            }
        ],
        "Neut",
        "το",
        "σπίτια",
    )
    assert rows["δρόμοσ"][3] == "ο"
    assert rows["είμαι"][-1] == ""


def test_modern_greek_verbs_record_their_aorist_from_tagged_forms(tmp_path: Path):
    module = load_script()
    output = tmp_path / "dictionary.sqlite"
    module.derive(
        Path(__file__).parents[1] / "testdata" / "dictionary_greek_fixture.jsonl",
        output,
        "fixture-v1",
    )

    connection = sqlite3.connect(output)
    principal_parts = dict(
        connection.execute("SELECT lemma, principal_parts FROM entries WHERE upos = 'VERB'")
    )
    connection.close()

    # A regular verb: its active aorist and then its passive aorist.
    assert principal_parts["γράφω"] == "έγραψα · γράφτηκα"
    # A suppletive verb: the aorist is unrelated to the present.
    assert principal_parts["βλέπω"] == "είδα · ειδώθηκα"
    # A deponent: its passive-tagged past is its own aorist, so it stands alone.
    assert principal_parts["έρχομαι"] == "ήρθα"
    # A verb the dictionary records no aorist for has no line.
    assert principal_parts["τρέμω"] == ""
    # Without a conjugation table, the head template's simple past is the aorist.
    assert principal_parts["λύω"] == "έλυσα"
    # A defective verb's only past is its imperfect, not an aorist.
    assert principal_parts["έχω"] == ""
    # The verb with no tagged forms at all is unchanged.
    assert principal_parts["είμαι"] == ""


def test_modern_greek_aorist_skips_variants_and_footnotes():
    module = load_script()
    tags = ["active", "first-person", "indicative", "past", "perfective", "singular"]

    forms = [
        {"form": "υπερέβηκα¹", "tags": tags},
        {"form": "υπερέβηκα", "tags": [*tags, "rare"]},
        {"form": "υπερέβηκα", "tags": tags},
    ]

    assert module.modern_greek_aorist(forms) == ("υπερέβηκα", "")

    summary = [{"form": "έλυσα", "tags": ["past"]}]
    assert module.modern_greek_aorist(summary) == ("έλυσα", "")

    defective = [
        {"form": "είχα", "tags": ["past"]},
        {"form": "είχα", "tags": ["active", "first-person", "imperfect", "indicative", "singular"]},
    ]
    assert module.modern_greek_aorist(defective) == ("", "")


def test_remaining_analyzer_upos_tags_are_retained(tmp_path: Path):
    module = load_script()
    source = tmp_path / "pos.jsonl"
    source.write_text(
        "\n".join(
            json.dumps(
                {
                    "word": word,
                    "lang_code": "de",
                    "pos": pos,
                    "senses": [{"glosses": [word], "tags": tags}],
                }
            )
            for word, pos, tags in [
                ("obwohl", "conj", []),
                ("dass", "conj", ["subordinating"]),
                ("und", "conj", ["coordinating"]),
                ("dies", "det", []),
                ("zwei", "num", []),
                ("ach", "intj", []),
            ]
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert set(connection.execute("SELECT lemma, upos FROM entries").fetchall()) == {
        ("obwohl", "CCONJ"),
        ("obwohl", "SCONJ"),
        ("dass", "SCONJ"),
        ("und", "CCONJ"),
        ("dies", "DET"),
        ("zwei", "NUM"),
        ("ach", "INTJ"),
    }
    connection.close()


def test_meanings_without_mapped_pos_are_retained_without_inventing_pos(tmp_path: Path):
    module = load_script()
    source = tmp_path / "missing-pos.jsonl"
    source.write_text(
        "\n".join(
            json.dumps(
                {"word": word, "lang_code": language, "pos": pos, "senses": [{"glosses": [gloss]}]}
            )
            for word, language, pos, gloss in [
                ("haus", "de", "unmapped-pos", "house"),
                ("casa", "it", "", "house"),
                ("σπίτι", "el", "unmapped-pos", "house"),
            ]
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert connection.execute(
        "SELECT language, lemma, upos FROM entries ORDER BY language"
    ).fetchall() == [
        ("de", "haus", ""),
        ("el", "σπίτι", ""),
        ("it", "casa", ""),
    ]
    assert [
        json.loads(row[0])[0]["Gloss"]
        for row in connection.execute("SELECT senses_json FROM entries ORDER BY language")
    ] == [
        "house",
        "house",
        "house",
    ]
    connection.close()


def test_download_input_fetches_and_caches_the_dump(monkeypatch, tmp_path: Path):
    module = load_script()
    monkeypatch.setenv("XDG_CACHE_HOME", str(tmp_path))
    payload = (
        b'{"word": "haus", "lang_code": "de", "pos": "noun", "senses": [{"glosses": ["house"]}]}\n'
    )
    monkeypatch.setattr(module, "urlopen", lambda url: io.BytesIO(payload))

    path = module.download_input(force=True)

    assert path == tmp_path / "mouseion" / "raw-wiktextract-data.jsonl.gz"
    assert path.read_bytes() == payload


def test_download_input_reuses_the_cached_dump(monkeypatch, tmp_path: Path):
    module = load_script()
    monkeypatch.setenv("XDG_CACHE_HOME", str(tmp_path))
    cached = tmp_path / "mouseion" / "raw-wiktextract-data.jsonl.gz"
    cached.parent.mkdir(parents=True)
    cached.write_bytes(b"cached")

    def unexpected_download(url):
        raise AssertionError("cached input must not be downloaded again")

    monkeypatch.setattr(module, "urlopen", unexpected_download)

    assert module.download_input(force=False) == cached


def test_download_input_rejects_a_non_http_scheme(monkeypatch, tmp_path: Path):
    module = load_script()
    monkeypatch.setenv("XDG_CACHE_HOME", str(tmp_path))
    monkeypatch.setattr(module, "KAIKKI_DOWNLOAD_URL", "file:///etc/passwd")

    with pytest.raises(RuntimeError, match="non-http"):
        module.download_input(force=True)


def test_non_dict_senses_are_skipped(tmp_path: Path):
    module = load_script()
    source = tmp_path / "senses.jsonl"
    source.write_text(
        json.dumps(
            {
                "word": "haus",
                "lang_code": "de",
                "pos": "noun",
                "senses": ["not a mapping"],
            }
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert connection.execute("SELECT count(*) FROM entries").fetchone() == (0,)
    connection.close()


def test_main_derives_the_index_from_arguments(tmp_path: Path):
    module = load_script()
    source = Path(__file__).parents[1] / "testdata" / "dictionary_fixture.jsonl"
    output = tmp_path / "dictionary.sqlite"

    assert module.main(["--input", str(source), "--output", str(output)]) == 0

    connection = sqlite3.connect(output)
    assert connection.execute("SELECT count(*) FROM entries").fetchone() == (7,)
    assert connection.execute(
        "SELECT value FROM metadata WHERE key = 'provider_version'"
    ).fetchone() == (
        "dump=unknown;extraction=" + date.today().isoformat() + ";wiktextract=unknown",
    )
    connection.close()


def test_entries_without_a_usable_word_are_skipped(tmp_path: Path):
    module = load_script()
    source = tmp_path / "words.jsonl"
    source.write_text(
        "\n".join(
            json.dumps(item)
            for item in [
                {"word": "", "lang_code": "de", "pos": "noun", "senses": [{"glosses": ["x"]}]},
                {"word": 5, "lang_code": "de", "pos": "noun", "senses": [{"glosses": ["x"]}]},
            ]
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert connection.execute("SELECT count(*) FROM entries").fetchone() == (0,)
    assert connection.execute("SELECT count(*) FROM greek_entries").fetchone() == (0,)
    connection.close()


def test_ancient_greek_entries_keep_source_entries_separate(tmp_path: Path):
    module = load_script()
    source = tmp_path / "greek.jsonl"
    decomposed = "δε\u0301ω"  # NFC is δέω, so the two δέω entries must not merge
    source.write_text(
        "\n".join(
            json.dumps(item, ensure_ascii=False)
            for item in [
                {
                    "word": "δέω",
                    "lang_code": "grc",
                    "pos": "verb",
                    "etymology_number": 1,
                    "senses": [{"glosses": ["to bind"]}],
                    "forms": [{"form": "δῶ", "tags": ["future"]}],
                },
                {
                    "word": decomposed,
                    "lang_code": "grc",
                    "pos": "verb",
                    "etymology_number": 2,
                    "senses": [{"glosses": ["to lack"]}],
                    "forms": [{"form": "δεη\u0301σω", "tags": ["future"]}],
                },
                {
                    "word": "ἄνθρωπος",
                    "lang_code": "grc",
                    "pos": "noun",
                    "tags": ["masculine"],
                    "senses": [{"glosses": ["human being", "person"]}],
                },
                {
                    "word": "Haus",
                    "lang_code": "de",
                    "pos": "noun",
                    "senses": [{"glosses": ["house"]}],
                },
            ]
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    greek = connection.execute(
        "SELECT headword, upos, etymology_number, senses_json "
        "FROM greek_entries ORDER BY headword, etymology_number"
    ).fetchall()
    modern = connection.execute("SELECT language, lemma, upos FROM entries").fetchall()
    connection.close()

    # Modern-language rows are untouched; the grc entries are not in them.
    assert modern == [("de", "haus", "NOUN")]
    assert [(row[0], row[1], row[2]) for row in greek] == [
        ("δέω", "VERB", "1"),
        ("δέω", "VERB", "2"),
        ("ἄνθρωπος", "NOUN", ""),
    ]
    # The headword and forms are NFC, and the homographs keep their own senses.
    assert json.loads(greek[0][3])[0]["Gloss"] == "to bind"
    assert json.loads(greek[1][3])[0]["Gloss"] == "to lack"
    assert json.loads(greek[2][3])[0]["Gloss"] == "human being"


def grc_noun(word: str, expansion: str, **extra) -> dict:
    item = {
        "word": word,
        "lang_code": "grc",
        "pos": "noun",
        "senses": [{"glosses": ["x"]}],
        "head_templates": [{"name": "grc-noun", "args": {}, "expansion": expansion}],
    }
    item.update(extra)
    return item


def derive_grc_noun_forms(tmp_path: Path, items: list[dict]) -> list[tuple]:
    module = load_script()
    source = tmp_path / "greek.jsonl"
    source.write_text(
        "\n".join(json.dumps(item, ensure_ascii=False) for item in items), encoding="utf-8"
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")
    connection = sqlite3.connect(output)
    rows = connection.execute(
        "SELECT headword, etymology_number, genitives_json, genders_json, plural_only "
        "FROM greek_noun_forms ORDER BY headword, etymology_number, genitives_json"
    ).fetchall()
    connection.close()
    return rows


def test_greek_noun_forms_record_the_head_template_genitive_and_gender(tmp_path: Path):
    rows = derive_grc_noun_forms(
        tmp_path,
        [
            grc_noun("λόγος", "λόγος • (lógos) m (genitive λόγου); second declension"),
            # Length marks are kept as the source has them; the card strips them.
            grc_noun("χώρα", "χώρᾱ • (khṓrā) f (genitive χώρᾱς); first declension"),
            # The declension tables never feed the line, so a dialect genitive is ignored.
            grc_noun(
                "οἶκος",
                "οἶκος • (oîkos) m (genitive οἴκου); second declension",
                forms=[{"form": "οἴκοιο", "tags": ["genitive", "singular"]}],
            ),
        ],
    )

    assert rows == [
        ("λόγος", "", '["λόγου"]', '["m"]', 0),
        ("οἶκος", "", '["οἴκου"]', '["m"]', 0),
        ("χώρα", "", '["χώρᾱς"]', '["f"]', 0),
    ]


def test_greek_noun_forms_keep_every_head_template_genitive_in_order(tmp_path: Path):
    rows = derive_grc_noun_forms(
        tmp_path,
        [grc_noun("σκύλος", "σκῠ́λος • (skŭ́los) n (genitive σκῠ́λεος or σκῠ́λους); third declension")],
    )

    assert rows == [("σκύλος", "", '["σκῠ́λεος","σκῠ́λους"]', '["n"]', 0)]


def test_greek_noun_forms_record_common_gender_and_plural_only(tmp_path: Path):
    rows = derive_grc_noun_forms(
        tmp_path,
        [
            grc_noun("παῖς", "παῖς • (paîs) m or f (genitive παιδός); third declension"),
            grc_noun("Ἀθῆναι", "Ἀθῆναι • (Athênai) f pl (genitive Ἀθηνῶν); first declension"),
            grc_noun("ἴδιοι", "ἴδιοι • (ídioi) m pl or f pl (genitive ἰδίων); second declension"),
        ],
    )

    assert sorted(rows) == sorted(
        [
            ("Ἀθῆναι", "", '["Ἀθηνῶν"]', '["f"]', 1),
            ("παῖς", "", '["παιδός"]', '["m","f"]', 0),
            ("ἴδιοι", "", '["ἰδίων"]', '["m","f"]', 1),
        ]
    )


def test_greek_noun_forms_leave_out_what_the_template_does_not_state(tmp_path: Path):
    rows = derive_grc_noun_forms(
        tmp_path,
        [
            grc_noun("ἄλφα", "ἄλφα • (álpha) n (indeclinable)"),
            grc_noun("αἴρω", "αἴρω • (aírō) ? (genitive —); ? declension", etymology_number=2),
            grc_noun("ὄσσε", "ὄσσε • (ósse) n pl or n du (genitive ὄσσων); irregular declension"),
            grc_noun(
                "πλοῦτος",
                "πλοῦτος • (ploûtos) m (genitive πλούτου or πλούτους, variously declined); second declension",
            ),
        ],
    )

    assert sorted(rows) == sorted(
        [
            ("αἴρω", "2", "[]", "[]", 0),
            ("ἄλφα", "", "[]", '["n"]', 0),
            ("ὄσσε", "", '["ὄσσων"]', "[]", 0),
            ("πλοῦτος", "", "[]", '["m"]', 0),
        ]
    )


def test_greek_noun_forms_keep_a_movable_nu_and_drop_a_stray_parenthesis(tmp_path: Path):
    rows = derive_grc_noun_forms(
        tmp_path,
        [
            grc_noun(
                "ἔρεβος", "ἔρεβος • (érebos) n (genitive ἐρέβους or ἐρέβεσφῐ(ν)); third declension"
            ),
            grc_noun("ὅδε", "ὅδε • (hóde) m (genitive τοῦδε) (genitive τοῖο); second declension"),
        ],
    )

    assert sorted(rows) == sorted(
        [
            ("ἔρεβος", "", '["ἐρέβους","ἐρέβεσφῐ(ν)"]', '["n"]', 0),
            ("ὅδε", "", "[]", '["m"]', 0),
        ]
    )


def test_greek_noun_forms_skip_other_entries(tmp_path: Path):
    rows = derive_grc_noun_forms(
        tmp_path,
        [
            # An inflected-form entry, a verb, and a modern-language noun are not lemma nouns.
            {
                **grc_noun("λόγου", "λόγου • (lógou)"),
                "head_templates": [{"name": "grc-noun form", "expansion": "λόγου • (lógou)"}],
            },
            {**grc_noun("λύω", "λύω • (lúō) m (genitive x)"), "pos": "verb"},
            {**grc_noun("Haus", "Haus n (genitive Hauses)"), "lang_code": "de"},
            {
                **grc_noun("τόπος", "τόπος • (tópos) m (genitive τόπου); second declension"),
                "head_templates": [],
            },
        ],
    )

    assert rows == []


def grc_verb(word: str, tables: list[tuple[str, list[tuple[str, list[str]]]]], **extra) -> dict:
    """A lemma verb entry; each table is its marker name and its (form, tags) rows."""
    forms: list[dict] = []
    for name, rows in tables:
        forms.append({"form": name, "source": "conjugation", "tags": ["table-tags"]})
        forms.extend({"form": form, "source": "conjugation", "tags": tags} for form, tags in rows)
    item = {
        "word": word,
        "lang_code": "grc",
        "pos": "verb",
        "senses": [{"glosses": ["x"]}],
        "head_templates": [{"name": "grc-verb", "args": {}, "expansion": f"{word} • (x)"}],
        "forms": forms,
    }
    item.update(extra)
    return item


FIRST = ["first-person", "indicative", "singular"]
ACTIVE = ["active", *FIRST]
MIDDLE = ["middle", *FIRST]
PASSIVE = ["passive", *FIRST]
MIDDLE_PASSIVE = ["middle", "passive", *FIRST]


def derive_grc_verb_forms(tmp_path: Path, items: list[dict]) -> list[tuple]:
    module = load_script()
    source = tmp_path / "greek.jsonl"
    source.write_text(
        "\n".join(json.dumps(item, ensure_ascii=False) for item in items), encoding="utf-8"
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")
    connection = sqlite3.connect(output)
    rows = connection.execute(
        "SELECT headword, etymology_number, future, aorist, perfect_active, "
        "perfect_middle_passive, aorist_passive FROM greek_verb_forms "
        "ORDER BY headword, etymology_number"
    ).fetchall()
    connection.close()
    return rows


def test_greek_verb_forms_pick_each_part_from_its_plain_table(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [
            grc_verb(
                "λύω",
                [
                    ("present", [("λῡ́ω", ACTIVE)]),
                    ("future", [("λῡ́σω", ACTIVE), ("λῡ́σομαι", MIDDLE), ("λῠθήσομαι", PASSIVE)]),
                    (
                        "aorist",
                        [("ἔλῡσᾰ", ACTIVE), ("ἐλῡσᾰ́μην", MIDDLE), ("ἐλῠ́θην", PASSIVE)],
                    ),
                    ("perfect", [("λέλῠκᾰ", ACTIVE), ("λέλῠμαι", MIDDLE_PASSIVE)]),
                ],
            )
        ],
    )

    # Length marks are stripped; accents, breathings and iota subscript stay.
    assert rows == [("λύω", "", "λύσω", "ἔλυσα", "λέλυκα", "λέλυμαι", "ἐλύθην")]


def test_greek_verb_forms_read_only_first_person_singular_indicative(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [
            grc_verb(
                "λύω",
                [
                    (
                        "future",
                        [
                            ("λῡ́σωμεν", ["active", "first-person", "indicative", "plural"]),
                            ("λῡ́σῃς", ["active", "second-person", "indicative", "singular"]),
                            ("λῡ́σω", ["active", "first-person", "subjunctive", "singular"]),
                            ("λῡ́σω", ACTIVE),
                        ],
                    )
                ],
            )
        ],
    )

    assert rows == [("λύω", "", "λύσω", "", "", "", "")]


def test_greek_verb_forms_middle_fills_a_future_or_aorist_without_an_active_form(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [
            grc_verb(
                "γίγνομαι",
                [
                    ("future", [("γενήσομαι", MIDDLE)]),
                    ("aorist", [("ἐγενόμην", MIDDLE)]),
                    # The perfect active never takes a middle form: that is the fourth part.
                    ("perfect", [("γεγένημαι", MIDDLE_PASSIVE)]),
                ],
            )
        ],
    )

    assert rows == [("γίγνομαι", "", "γενήσομαι", "ἐγενόμην", "", "γεγένημαι", "")]


def test_greek_verb_forms_prefer_an_active_form_to_the_middle_one(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [grc_verb("λύω", [("future", [("λῡ́σομαι", MIDDLE), ("λῡ́σω", ACTIVE)])])],
    )

    assert rows[0][2] == "λύσω"


def test_greek_verb_forms_take_the_first_form_in_the_tables_order(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [
            grc_verb(
                "ἄγω",
                [
                    (
                        "perfect",
                        [("ἦχᾰ", ACTIVE), ("ἀγήοχᾰ", ACTIVE), ("ἀγήοχᾱ", ACTIVE)],
                    )
                ],
            )
        ],
    )

    assert rows == [("ἄγω", "", "", "", "ἦχα", "", "")]


def test_greek_verb_forms_ignore_dialect_koine_and_contracted_tables(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [
            grc_verb(
                "λύω",
                [
                    ("Epic future", [("λῡ́σω", ACTIVE)]),
                    ("Attic future", [("λῡ́σω", ACTIVE)]),
                    ("Koine aorist", [("ἔλῡσᾰ", ACTIVE)]),
                    ("contracted present", [("λῡ́ω", ACTIVE)]),
                    ("Epic perfect", [("λέλῠκᾰ", ACTIVE)]),
                    ("future perfect", [("λελῡ́σομαι", MIDDLE_PASSIVE)]),
                    ("pluperfect", [("ἐλελῠ́κειν", ACTIVE)]),
                ],
            )
        ],
    )

    assert rows == [("λύω", "", "", "", "", "", "")]


def test_greek_verb_forms_the_aorist_passive_needs_a_passive_only_form(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [
            grc_verb(
                "ἔρχομαι",
                [("aorist", [("ἦλθον", ACTIVE), ("ἐλῡσᾰ́μην", MIDDLE_PASSIVE)])],
            ),
            # A passive form in another table is not the aorist passive.
            grc_verb("λύω", [("future", [("λῠθήσομαι", PASSIVE)])]),
        ],
    )

    assert rows == [
        ("λύω", "", "", "", "", "", ""),
        ("ἔρχομαι", "", "", "ἦλθον", "", "", ""),
    ]


def test_greek_verb_forms_a_perfect_passive_only_form_is_the_fourth_part(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path, [grc_verb("λέγω", [("perfect", [("εἴρημαι", PASSIVE)])])]
    )

    assert rows == [("λέγω", "", "", "", "", "εἴρημαι", "")]


def test_greek_verb_forms_keep_each_homograph_and_a_verb_without_tables(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [
            grc_verb("δέω", [("future", [("δήσω", ACTIVE)])], etymology_number=1),
            grc_verb("δέω", [("future", [("δεήσω", ACTIVE)])], etymology_number=2),
            grc_verb("ἀγαπάω", []),
        ],
    )

    assert rows == [
        ("δέω", "1", "δήσω", "", "", "", ""),
        ("δέω", "2", "δεήσω", "", "", "", ""),
        ("ἀγαπάω", "", "", "", "", "", ""),
    ]


def test_greek_verb_forms_skip_other_entries(tmp_path: Path):
    rows = derive_grc_verb_forms(
        tmp_path,
        [
            # An inflected-form entry and a participle are not lemma verbs.
            {
                **grc_verb("λύσει", [("future", [("λῡ́σω", ACTIVE)])]),
                "head_templates": [{"name": "grc-verb form", "expansion": "λύσει"}],
            },
            {
                **grc_verb("λύων", [("future", [("λῡ́σω", ACTIVE)])]),
                "head_templates": [{"name": "grc-part", "expansion": "λύων"}],
            },
            {**grc_verb("λύω", []), "head_templates": []},
            {**grc_verb("λόγος", []), "pos": "noun"},
            {**grc_verb("Haus", []), "lang_code": "de"},
        ],
    )

    assert rows == []


def grc_adjective(word: str, template: str, expansion: str, **extra) -> dict:
    item = {
        "word": word,
        "lang_code": "grc",
        "pos": "adj",
        "senses": [{"glosses": ["x"]}],
        "head_templates": [{"name": template, "args": {}, "expansion": expansion}],
    }
    item.update(extra)
    return item


def derive_grc_adjective_forms(tmp_path: Path, items: list[dict]) -> list[tuple]:
    module = load_script()
    source = tmp_path / "greek.jsonl"
    source.write_text(
        "\n".join(json.dumps(item, ensure_ascii=False) for item in items), encoding="utf-8"
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")
    connection = sqlite3.connect(output)
    rows = connection.execute(
        "SELECT headword, etymology_number, feminines_json, neuters_json "
        "FROM greek_adjective_forms ORDER BY headword, etymology_number, feminines_json"
    ).fetchall()
    connection.close()
    return rows


def test_greek_adjective_forms_record_three_two_and_third_declension_endings(tmp_path: Path):
    rows = derive_grc_adjective_forms(
        tmp_path,
        [
            grc_adjective(
                "ἀγαθός",
                "grc-adj-1&2",
                "ἀγᾰθός • (agăthós) m (feminine ἀγᾰθή, neuter ἀγᾰθόν); first/second declension",
            ),
            grc_adjective(
                "ἡδύς",
                "grc-adj-1&3",
                "ἡδῠ́ς • (hēdŭ́s) m (feminine ἡδεῖᾰ, neuter ἡδῠ́); first/third declension",
            ),
            grc_adjective(
                "μέγας",
                "grc-adj-1&2",
                "μέγᾰς • (mégăs) m (feminine μεγᾰ́λη, neuter μέγᾰ); first/second declension",
            ),
            grc_adjective(
                "ἄδικος",
                "grc-adj-2nd",
                "ἄδικος • (ádikos) m or f (neuter ἄδικον); second declension",
            ),
            grc_adjective(
                "ἀληθής",
                "grc-adj-3rd",
                "ἀληθής • (alēthḗs) m or f (neuter ἀληθές); third declension",
            ),
        ],
    )

    # Length marks stay as the source has them; the lookup strips them.
    assert sorted(rows) == sorted(
        [
            ("ἀγαθός", "", '["ἀγᾰθή"]', '["ἀγᾰθόν"]'),
            ("ἀληθής", "", "[]", '["ἀληθές"]'),
            ("ἄδικος", "", "[]", '["ἄδικον"]'),
            ("μέγας", "", '["μεγᾰ́λη"]', '["μέγᾰ"]'),
            ("ἡδύς", "", '["ἡδεῖᾰ"]', '["ἡδῠ́"]'),
        ]
    )


def test_greek_adjective_forms_keep_every_alternative_in_order(tmp_path: Path):
    rows = derive_grc_adjective_forms(
        tmp_path,
        [
            grc_adjective(
                "ἅλιος",
                "grc-adj-1&2",
                "ἅλιος • (hálios) m (feminine ἁλία or ἁλίη, neuter ἅλιον); first/second declension",
            ),
            grc_adjective(
                "ταὐτός",
                "grc-adj-1&2",
                "ταὐτός • (tautós) m (feminine ταὐτή, neuter ταὐτό or ταὐτόν); first/second declension",
            ),
        ],
    )

    assert rows == [
        ("ταὐτός", "", '["ταὐτή"]', '["ταὐτό","ταὐτόν"]'),
        ("ἅλιος", "", '["ἁλία","ἁλίη"]', '["ἅλιον"]'),
    ]


def test_greek_adjective_forms_keep_each_template_of_one_entry(tmp_path: Path):
    two_and_three = grc_adjective(
        "θνητός",
        "grc-adj-1&2",
        "θνητός • (thnētós) m (feminine θνητή, neuter θνητόν); first/second declension",
    )
    two_and_three["head_templates"].append(
        {
            "name": "grc-adj-2nd",
            "expansion": "θνητός • (thnētós) m or f (neuter θνητόν); second declension",
        }
    )

    rows = derive_grc_adjective_forms(tmp_path, [two_and_three])

    assert rows == [
        ("θνητός", "", '["θνητή"]', '["θνητόν"]'),
        ("θνητός", "", "[]", '["θνητόν"]'),
    ]


def test_greek_adjective_forms_store_an_unreadable_template_with_no_forms(tmp_path: Path):
    rows = derive_grc_adjective_forms(
        tmp_path,
        [
            grc_adjective("σῦφαρ", "grc-adj-2nd", "σῦφᾰρ • (sûphăr) m or f (indeclinable)"),
            grc_adjective(
                "τρίσμακαρ",
                "grc-adj-3rd",
                "τρῐ́σμᾰκᾰρ • (trĭ́smăkăr) m or f (neuter —); third declension",
            ),
            grc_adjective(
                "δενδρίτης",
                "grc-adj-1&3",
                "δενδρῑ́της • (dendrī́tēs) m (feminine δενδρῖτις, neuter —); first/third declension",
            ),
            grc_adjective(
                "ταλασίφρων",
                "grc-adj-3rd",
                "τᾰλᾰσῐ́φρων • (tălăsĭ́phrōn) m or f (neuter *τᾰλᾰ́σῐφρον); third declension",
            ),
            # A three-ending template that names no feminine is not read.
            grc_adjective(
                "ψευδής",
                "grc-adj-1&2",
                "ψευδής • (pseudḗs) m or f (neuter ψευδές); second declension",
            ),
        ],
    )

    assert rows == [
        ("δενδρίτης", "", "[]", "[]"),
        ("σῦφαρ", "", "[]", "[]"),
        ("ταλασίφρων", "", "[]", "[]"),
        ("τρίσμακαρ", "", "[]", "[]"),
        ("ψευδής", "", "[]", "[]"),
    ]


def test_greek_adjective_forms_skip_other_entries(tmp_path: Path):
    expansion = "ἀγᾰθός • (agăthós) m (feminine ἀγᾰθή, neuter ἀγᾰθόν); first/second declension"
    rows = derive_grc_adjective_forms(
        tmp_path,
        [
            # A generic head template, an inflected form, and a noun give no row.
            grc_adjective("καλός", "head", expansion),
            grc_adjective("ἀγαθοῦ", "grc-adjective form", "ἀγαθοῦ • (agathoû)"),
            {**grc_adjective("ἀγαθή", "grc-adj-1&2", expansion), "pos": "noun"},
            {**grc_adjective("good", "grc-adj-1&2", expansion), "lang_code": "en"},
            {**grc_adjective("πᾶς", "grc-adj-3rd", expansion), "pos": "det"},
            {**grc_adjective("κακός", "grc-adj-1&2", expansion), "head_templates": []},
        ],
    )

    assert rows == []


def german_noun(word: str, senses: list[dict], forms: list[dict] | None = None) -> dict:
    """A German noun entry trimmed from the real Kaikki dump."""
    return {
        "word": word,
        "lang_code": "de",
        "pos": "noun",
        "senses": senses,
        "forms": forms or [],
    }


def adjectival_sense(tags: list[str], gloss: str, form_of: str | None = None) -> dict:
    sense: dict = {"glosses": [gloss], "tags": ["adjectival", *tags]}
    if form_of is not None:
        sense["form_of"] = [{"word": form_of, "extra": gloss}]
        sense["tags"].append("form-of")
    return sense


def masculine_form(word: str) -> dict:
    return {"form": word, "tags": ["masculine"]}


def derive_german_adjectival_nouns(tmp_path: Path, items: list[dict]) -> list[tuple]:
    module = load_script()
    source = tmp_path / "german.jsonl"
    source.write_text(
        "\n".join(json.dumps(item, ensure_ascii=False) for item in items), encoding="utf-8"
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")
    connection = sqlite3.connect(output)
    rows = connection.execute(
        "SELECT weak, masculine, female_equivalent FROM german_adjectival_nouns "
        "ORDER BY weak, masculine"
    ).fetchall()
    connection.close()
    return rows


def test_german_adjectival_nouns_link_the_masculine_entries_of_real_dump_lines(tmp_path: Path):
    rows = derive_german_adjectival_nouns(
        tmp_path,
        [
            # Adlige has no form_of; its only link is forms: Adliger [masculine].
            german_noun(
                "Adlige",
                [adjectival_sense(["feminine"], "noblewoman")],
                [masculine_form("Adliger")],
            ),
            german_noun(
                "Adliger",
                [adjectival_sense(["masculine"], "nobleman, noble, aristocrat")],
                [{"form": "Adlige", "tags": ["feminine"]}],
            ),
            # Geistliche links through structured form_of data.
            german_noun(
                "Geistliche",
                [adjectival_sense(["feminine"], "female priest, clergywoman", "Geistlicher")],
                [masculine_form("Geistlicher")],
            ),
            german_noun(
                "Geistlicher",
                [adjectival_sense(["masculine"], "priest, clergyman, cleric")],
                [{"form": "Geistliche", "tags": ["feminine"]}],
            ),
            # Beamte is rare, so it links to Beamter without a female equivalent.
            german_noun(
                "Beamte",
                [adjectival_sense(["feminine", "rare"], "female civil servant", "Beamter")],
                [masculine_form("Beamter")],
            ),
            german_noun(
                "Beamter",
                [adjectival_sense(["masculine"], "civil servant")],
                [
                    {"form": "Beamtin", "tags": ["feminine"]},
                    {"form": "Beamte", "tags": ["feminine", "rare"]},
                ],
            ),
        ],
    )

    assert rows == [
        ("adlige", "adliger", 1),
        ("beamte", "beamter", 0),
        ("geistliche", "geistlicher", 1),
    ]


def test_german_adjectival_nouns_take_the_female_equivalent_from_the_linking_entry(
    tmp_path: Path,
):
    rows = derive_german_adjectival_nouns(
        tmp_path,
        [
            # The linking entry is rare only; a separate non-rare adjectival
            # entry at the same lemma does not supply the female equivalent.
            # That entry does not block the link either, so the row stays.
            german_noun(
                "Adlige",
                [adjectival_sense(["feminine", "rare"], "female noblewoman", "Adliger")],
            ),
            german_noun("Adlige", [adjectival_sense(["feminine"], "noblewoman")]),
            german_noun("Adliger", [adjectival_sense(["masculine"], "nobleman, noble")]),
        ],
    )

    assert rows == [("adlige", "adliger", 0)]


def test_german_adjectival_nouns_write_no_row_for_rechte_taube_or_an_ordinary_noun(
    tmp_path: Path,
):
    rows = derive_german_adjectival_nouns(
        tmp_path,
        [
            # Rechte is adjectival but names no masculine, so Rechter gets no
            # synthetic row under rechte.
            german_noun("Rechte", [adjectival_sense(["feminine"], "right hand or side")]),
            german_noun(
                "Rechter",
                [adjectival_sense(["masculine"], "right-winger")],
                [{"form": "Rechte", "tags": ["feminine"]}],
            ),
            # Taube is an independent noun, so the adjectival Tauber link is
            # dropped and taube keeps its own meaning.
            german_noun("Taube", [{"glosses": ["pigeon, dove"], "tags": ["feminine"]}]),
            german_noun(
                "Taube",
                [adjectival_sense(["feminine"], "female equivalent of Tauber", "Tauber")],
                [masculine_form("Tauber")],
            ),
            german_noun(
                "Tauber",
                [adjectival_sense(["masculine"], "deaf person")],
                [{"form": "Taube", "tags": ["feminine"]}],
            ),
            # Inflection form-of entries, such as Beamte m or Rechte m, are
            # not adjectival. They must not supply a link even when their
            # structured form_of data names a masculine entry.
            german_noun(
                "Beamte",
                [
                    {
                        "glosses": ["inflection of Beamter:"],
                        "tags": ["form-of", "masculine", "nominative", "weak"],
                        "form_of": [{"word": "Beamter"}],
                    }
                ],
            ),
            german_noun(
                "Rechte",
                [
                    {
                        "glosses": ["inflection of Rechter:"],
                        "tags": ["form-of", "masculine", "nominative", "weak"],
                        "form_of": [{"word": "Rechter"}],
                    }
                ],
            ),
            # Weise is an independent noun, so a lone Weiser gets no synthetic
            # row under weise.
            german_noun("Weise", [{"glosses": ["way, manner"], "tags": ["feminine"]}]),
            german_noun("Weiser", [adjectival_sense(["masculine"], "sage")]),
            german_noun("Krieg", [{"glosses": ["war"], "tags": ["masculine"]}]),
        ],
    )

    assert rows == []


def test_german_adjectival_nouns_write_the_synthetic_weak_row_for_a_lone_masculine(
    tmp_path: Path,
):
    rows = derive_german_adjectival_nouns(
        tmp_path,
        [german_noun("Beamter", [adjectival_sense(["masculine"], "civil servant")])],
    )

    assert rows == [("beamte", "beamter", 0)]


def test_german_adjectival_nouns_link_through_form_of_alone(tmp_path: Path):
    rows = derive_german_adjectival_nouns(
        tmp_path,
        [
            german_noun(
                "Geistliche",
                [adjectival_sense(["feminine"], "female priest, clergywoman", "Geistlicher")],
            ),
            german_noun(
                "Geistlicher",
                [adjectival_sense(["masculine"], "priest, clergyman, cleric")],
            ),
        ],
    )

    assert rows == [("geistliche", "geistlicher", 1)]


def test_german_adjectival_nouns_take_the_link_from_structured_data_not_the_gloss(
    tmp_path: Path,
):
    rows = derive_german_adjectival_nouns(
        tmp_path,
        [
            german_noun(
                "Adliger",
                [adjectival_sense(["masculine"], "nobleman, noble, aristocrat")],
            ),
            # The gloss names the female equivalent, but neither form_of nor
            # a masculine-tagged form appears, so nothing links.
            german_noun(
                "Adlige",
                [adjectival_sense(["feminine"], "female equivalent of Adliger: noblewoman")],
            ),
        ],
    )

    assert rows == []


def test_german_adjectival_nouns_ignore_malformed_forms_entries(tmp_path: Path):
    rows = derive_german_adjectival_nouns(
        tmp_path,
        [
            # A forms entry without a string form is skipped; the link still
            # comes from structured form_of data.
            german_noun(
                "Adlige",
                [adjectival_sense(["feminine"], "noblewoman", "Adliger")],
                [{"tags": ["masculine"]}, {"form": 7, "tags": ["masculine"]}],
            ),
            german_noun("Adliger", [adjectival_sense(["masculine"], "nobleman")]),
        ],
    )

    assert rows == [("adlige", "adliger", 1)]


SYNTHETIC_LSJ = """<?xml version="1.0" encoding="UTF-8"?>
<TEI.2>
<text><body>
<entryFree id="n1" key="lo/gos" type="main">
  <orth>lo/gos</orth>
  <sense id="n1.0" n="A" level="1"><tr>word</tr>, <cit><quote>e)n a)rxh=|</quote>
    <bibl n="urn:cts:greekLit:tlg0032.tlg006.perseus-grc1:1:1:1" default="NO">
      <author>X.</author><title>An.</title><biblScope>1.1.1</biblScope></bibl></cit>
    <sense id="n1.0.1" n="2" level="3"><tr>account</tr></sense></sense>
  <sense id="n1.1" n="B" level="1"><tr>speech</tr>, <cit><quote>y</quote>
    <bibl n="urn:cts:greekLit:tlg0012.tlg001.perseus-grc1:1:1" default="NO">
      <author>Il.</author><biblScope>1.1</biblScope></bibl></cit></sense>
</entryFree>
<entryFree id="n2" key="de/w" type="main"><sense id="n2.0" n="A" level="1"><tr>bind</tr></sense></entryFree>
<entryFree id="n3" key="de/w1" type="main"><sense id="n3.0" n="A" level="1"><tr>lack</tr></sense></entryFree>
<entryFree id="n4" key="lo/gos2" type="main">
  <orth>lo/gos a)nh/r</orth>
  <sense id="n4.0" n="A" level="1"><tr>a man of words</tr></sense>
</entryFree>
<entryFree id="n5" key="de/w2" type="main">
  <orth>de/w</orth>
  <sense id="n5.0" n="A" level="1"><xr><lbl>v.</lbl><ref>dh/w</ref></xr></sense>
</entryFree>
<entryFree id="n6" key="a)/n1" type="main">
  <orth>a)/n</orth> (A),
  <sense id="n6.0" n="A" level="1"><tr>if</tr></sense>
</entryFree>
<entryFree id="n7" key="a)/n2" type="main">
  <orth>a)/n</orth> (B),
  <sense id="n7.0" n="A" level="1"><xr><lbl>=</lbl><ref>e)a/n</ref></xr></sense>
</entryFree>
</body></text>
</TEI.2>
"""


def test_lsj_entries_preserve_identity_hierarchy_and_xenophon_citations(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        json.dumps(
            {"word": "Haus", "lang_code": "de", "pos": "noun", "senses": [{"glosses": ["house"]}]}
        ),
        encoding="utf-8",
    )
    lsj_dir = tmp_path / "lsj"
    lsj_dir.mkdir()
    (lsj_dir / "grc.lsj.perseus-eng1.xml").write_text(SYNTHETIC_LSJ, encoding="utf-8")
    output = tmp_path / "dictionary.sqlite"

    module.derive(
        source, output, "fixture-v1", lsj=module.LsjSource(directory=lsj_dir, pin="pin123")
    )

    connection = sqlite3.connect(output)
    assert connection.execute(
        "SELECT value FROM metadata WHERE key = 'index_format'"
    ).fetchone() == ("14",)
    assert connection.execute("SELECT value FROM metadata WHERE key = 'lsj_pin'").fetchone() == (
        "pin123",
    )
    rows = connection.execute(
        "SELECT entry_id, headword, senses_json, subordinate FROM lsj_entries ORDER BY entry_id"
    ).fetchall()
    connection.close()

    # Native entry ids are preserved and the homographs keep separate rows under
    # the same NFC headword (their trailing Beta Code digit is dropped).
    assert [(row[0], row[1]) for row in rows] == [
        ("n1", "λόγοσ"),
        ("n2", "δέω"),
        ("n3", "δέω"),
        ("n4", "λόγοσ"),
        ("n5", "δέω"),
        ("n6", "ἄν"),
        ("n7", "ἄν"),
    ]
    # A phrase sub-entry (n4) and a "v. ..." redirect stub (n5) are subordinate.
    # The real homographs, the bare entries, and the (A)/(B) pair (n6, n7) are
    # not, so the pair still reaches the lookup as two competing entries.
    assert {row[0]: row[3] for row in rows} == {
        "n1": 0,
        "n2": 0,
        "n3": 0,
        "n4": 1,
        "n5": 1,
        "n6": 0,
        "n7": 0,
    }

    senses = json.loads(rows[0][2])
    assert [sense["id"] for sense in senses] == ["n1.0", "n1.1"]
    assert senses[0]["n"] == "A"
    assert senses[0]["glosses"] == ["word"]
    assert senses[0]["definitions"] == ["word"]
    # Only the Xenophon citation is kept; the Homer one is dropped.
    assert senses[0]["citations"] == ["X. An. 1.1.1"]
    assert senses[1]["citations"] == []
    # The nested sense keeps its native id, level and gloss.
    assert senses[0]["senses"][0]["id"] == "n1.0.1"
    assert senses[0]["senses"][0]["level"] == 3
    assert senses[0]["senses"][0]["glosses"] == ["account"]


def test_lsj_vowel_length_marks_are_dropped_and_admitted():
    module = load_script()

    # A "^" or "_" quantity mark is dropped, and the key is admitted rather than
    # rejected as an unknown character.
    for key, expected in (
        ("o(/ti^", "ὅτι"),
        ("de/ka^", "δέκα"),
        ("pa/nu^", "πάνυ"),
        ("e)/nqa^", "ἔνθα"),
        ("*(re/a_", "Ῥέα"),
        ("*)/ogka_", "Ὄγκα"),
    ):
        headword, admitted = module.lsj_headword(key)
        assert admitted, key
        assert headword == expected, key


def test_lsj_subordinate_classifies_phrases_stubs_and_homographs():
    module = load_script()

    def entry(xml: str):
        # A literal synthetic fixture, not untrusted input.
        return ElementTree.fromstring(xml)  # noqa: S314

    phrase = entry(
        '<entryFree key="ou)2" type="main"><orth>ou) ga/r</orth>'
        '<sense id="x"><tr>for not</tr></sense></entryFree>'
    )
    assert module.lsj_subordinate(phrase), "a multi-word phrase sub-entry is subordinate"

    redirect = entry(
        '<entryFree key="h)/dh2" type="main"><orth>h)/dh</orth>'
        '<sense id="x"><xr><lbl>v.</lbl><ref>*ei)/dw</ref></xr></sense></entryFree>'
    )
    assert module.lsj_subordinate(redirect), "a cross-reference stub is subordinate"

    # A stub LSJ marks (A)/(B)/(C) is a real homograph, not a redirect.
    marked = entry(
        '<entryFree key="a)/n2" type="main"><orth>a)/n</orth> (B), '
        '<sense id="x"><xr><lbl>=</lbl><ref>e)a/n</ref></xr></sense></entryFree>'
    )
    assert not module.lsj_subordinate(marked)

    # A numbered entry with its own gloss is a real homograph.
    homograph = entry(
        '<entryFree key="de/w1" type="main"><orth>de/w</orth>'
        '<sense id="x"><tr>lack</tr></sense></entryFree>'
    )
    assert not module.lsj_subordinate(homograph)

    # The bare entry is never subordinate, even when it only redirects.
    bare = entry(
        '<entryFree key="ma=llon" type="main"><orth>ma=llon</orth>'
        '<sense id="x"><xr><lbl>v.</lbl><ref>ma/la</ref></xr></sense></entryFree>'
    )
    assert not module.lsj_subordinate(bare)


def test_lsj_glosses_skip_etymology_cognates_and_punctuation():
    module = load_script()
    # A literal synthetic fixture, not untrusted input.
    sense = ElementTree.fromstring(  # noqa: S314
        '<sense id="n4.0" n="4" level="2">of things, <tr>to be produced</tr>, '
        '<tr>;</tr> <foreign lang="greek">ta\\ h(me/ras</foreign> Lat. stuff '
        "<tr>dues,</tr> and <tr> it is done, </tr> "
        "(Cf. Skt. <tr>jánati</tr> 'procreate', <tr>jánas</tr> ( = ge/nos ), "
        "Lat. <tr>gigno, gnatus.</tr>) then <tr>come to pass</tr>; "
        "= Lat. <tr>decuria</tr> (Cf. <tr>vasnás</tr> 'price')</sense>"
    )

    derived = module.lsj_sense(sense)

    # Cognates (after a language abbreviation, or inside a parenthesis that
    # names one) are not English glosses; punctuation is trimmed and a
    # punctuation-only gloss is dropped. Source order is kept.
    assert derived["glosses"] == ["to be produced", "dues", "it is done", "come to pass"]


def test_lsj_glosses_skip_the_remaining_cognate_languages():
    module = load_script()
    # A literal synthetic fixture shaped like the pinned LSJ's etymology notes
    # ("(Cf. Skt. ..., Lat. ...)", "(Egypt. ...)"), not untrusted input.
    sense = ElementTree.fromstring(  # noqa: S314
        '<sense id="n6.0" n="1" level="2">(Cf. Skt. <tr>jánati</tr>, Avest. <tr>ayar</tr>) '
        "Hebr. <tr>šālôm</tr> but <tr>peace</tr>, Accad. <tr>kitinnu</tr>, "
        "Egypt. <tr>kemai</tr>, (Egypt. pwr b <tr>p;</tr>), Assyr. <tr>agarru</tr>, "
        "Bab. <tr>buśtu</tr>, Sumer. <tr>balag</tr>, Aram. <tr>gerōphīth</tr>, "
        "Heb. <tr>shibboleth</tr>, Copt. <tr>stēm</tr>, Skr. <tr>hanus</tr>, "
        "Lett. <tr>glums</tr>, OPruss. <tr>seyr</tr>, OSlav. <tr>kryti</tr>, "
        "Serb. <tr>jedan put</tr>, Celt. <tr>benn</tr>, Ital. <tr>sagena</tr>, "
        "Ir. <tr>ulcha</tr>, Armen. <tr>kask</tr>, Phryg. <tr>hircus</tr>, "
        "<tr>come to pass</tr></sense>"
    )

    derived = module.lsj_sense(sense)

    # Foreign forms are not English glosses, whether they directly follow the
    # abbreviation or sit inside the parenthesis it names. The gloss after the
    # abbreviation list is kept in source order.
    assert derived["glosses"] == ["peace", "come to pass"]


def test_lsj_glosses_keep_prose_and_grammar_abbreviations_as_glosses():
    module = load_script()
    # "Egypt" as an ordinary place name, and abbreviations that introduce an
    # English gloss, never suppress it. "Lit." means literally here.
    sense = ElementTree.fromstring(  # noqa: S314
        '<sense id="n6.1" n="2" level="3">the entrance to Egypt <tr>with a store of</tr>, '
        "Adv. <tr>without pain</tr>, Subst. <tr>sinner</tr>, Comp. <tr>more natural</tr>, "
        "Lit. <tr>the people's property</tr></sense>"
    )

    derived = module.lsj_sense(sense)

    assert derived["glosses"] == [
        "with a store of",
        "without pain",
        "sinner",
        "more natural",
        "the people's property",
    ]


def test_lsj_definitions_are_the_glosses_before_the_first_citation():
    module = load_script()
    # A literal synthetic fixture, not untrusted input.
    sense = ElementTree.fromstring(  # noqa: S314
        '<sense id="n5.0" n="1" level="3">of persons, <tr>to be born</tr>, '
        '<foreign lang="greek">neo/s</foreign> new <tr>born</tr>, '
        '<bibl n="urn:cts:greekLit:tlg0012.tlg001.perseus-grc1:1:1">Il. 1.1</bibl>; '
        "<tr>living</tr> under Tmolus, "
        '<cit><quote lang="greek">x</quote><bibl n="urn:x">Hdt.</bibl></cit> '
        "<tr>at our birth</tr></sense>"
    )
    uncited = ElementTree.fromstring(  # noqa: S314
        '<sense id="n5.1" n="2" level="3"><tr>fall due</tr></sense>'
    )

    derived = module.lsj_sense(sense)

    # LSJ states a sense's definitions before citing it; later glosses
    # translate cited usages. All glosses are kept in source order.
    assert derived["definitions"] == ["to be born", "born"]
    assert derived["glosses"] == ["to be born", "born", "living", "at our birth"]
    assert module.lsj_sense(uncited)["definitions"] == ["fall due"]
    no_gloss = ElementTree.fromstring('<sense id="n5.2" n="3" level="3">x</sense>')  # noqa: S314
    assert "definitions" not in module.lsj_sense(no_gloss)
    # A forms paragraph cites its forms; ":—" then starts the meaning.
    forms = ElementTree.fromstring(  # noqa: S314
        '<sense id="n5.3" n="A" level="1">plpf. <cit><quote lang="greek">e)ge/neto</quote>'
        '<bibl n="urn:x">Il.</bibl></cit>, al.:—<tr>come into being</tr>: hence, '
        '<bibl n="urn:y">Pl.</bibl> <tr>arise</tr></sense>'
    )
    assert module.lsj_sense(forms)["definitions"] == ["come into being"]


def test_without_lsj_dir_the_index_still_has_every_modern_table(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        json.dumps(
            {"word": "Haus", "lang_code": "de", "pos": "noun", "senses": [{"glosses": ["house"]}]}
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(source, output, "fixture-v1")

    connection = sqlite3.connect(output)
    assert connection.execute(
        "SELECT value FROM metadata WHERE key = 'index_format'"
    ).fetchone() == ("16",)
    assert connection.execute("SELECT count(*) FROM lsj_entries").fetchone() == (0,)
    assert connection.execute("SELECT count(*) FROM metadata WHERE key = 'lsj_pin'").fetchone() == (
        0,
    )
    connection.close()


def test_idiom_lookup_indexes_only_two_to_four_ordinary_word_entries(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        "\n".join(
            json.dumps(item, ensure_ascii=False)
            for item in [
                {
                    "word": "in gamba",
                    "lang_code": "it",
                    "pos": "adj",
                    "senses": [{"glosses": ["capable, on the ball"]}],
                },
                {
                    "word": "macchina da scrivere",
                    "lang_code": "it",
                    "pos": "noun",
                    "senses": [{"glosses": ["typewriter"]}],
                },
                # Five words and one word are outside the idiom bound.
                {
                    "word": "troppo lunga davvero per essere",
                    "lang_code": "it",
                    "pos": "noun",
                    "senses": [{"glosses": ["too long"]}],
                },
                {
                    "word": "voce",
                    "lang_code": "it",
                    "pos": "noun",
                    "senses": [{"glosses": ["word"]}],
                },
                # All-alt-of and all-form-of entries are not idioms.
                {
                    "word": "altra forma",
                    "lang_code": "it",
                    "pos": "noun",
                    "senses": [
                        {
                            "glosses": ["alternative form of forma"],
                            "tags": ["alt-of"],
                            "alt_of": [{"word": "forma"}],
                        }
                    ],
                },
                {
                    "word": "vecchia forma",
                    "lang_code": "it",
                    "pos": "noun",
                    "senses": [
                        {
                            "glosses": ["form of vecchio"],
                            "tags": ["form-of"],
                            "form_of": [{"word": "vecchio"}],
                        }
                    ],
                },
                # A mixed entry keeps its ordinary sense.
                {
                    "word": "mista espressione",
                    "lang_code": "it",
                    "pos": "noun",
                    "senses": [
                        {
                            "glosses": ["alternative form of espressione"],
                            "tags": ["alt-of"],
                            "alt_of": [{"word": "espressione"}],
                        },
                        {"glosses": ["mixed expression"]},
                    ],
                },
            ]
        )
        + "\n",
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(
        source,
        output,
        "fixture-v1",
        reviewed_idioms=module.ReviewedIdioms(),
        german_function_words=module.GermanFunctionWords(),
    )

    connection = sqlite3.connect(output)
    entries = connection.execute(
        "SELECT headword, upos, words_json, senses_json, source, version "
        "FROM idiom_entries ORDER BY headword"
    ).fetchall()
    words = connection.execute(
        "SELECT language, word, headword FROM idiom_words ORDER BY word"
    ).fetchall()
    connection.close()

    assert [
        (headword, upos, json.loads(words_json), [sense["Gloss"] for sense in json.loads(senses)])
        for headword, upos, words_json, senses, _source, _version in entries
    ] == [
        ("in gamba", "ADJ", ["in", "gamba"], ["capable, on the ball"]),
        ("macchina da scrivere", "NOUN", ["macchina", "da", "scrivere"], ["typewriter"]),
        ("mista espressione", "NOUN", ["mista", "espressione"], ["mixed expression"]),
    ]
    assert all(
        source == "wiktionary" and version == "fixture-v1" for *_, source, version in entries
    )
    assert words == [
        ("it", "da", "macchina da scrivere"),
        ("it", "espressione", "mista espressione"),
        ("it", "gamba", "in gamba"),
        ("it", "in", "in gamba"),
        ("it", "macchina", "macchina da scrivere"),
        ("it", "mista", "mista espressione"),
        ("it", "scrivere", "macchina da scrivere"),
    ]


def derive_idiom_rows(
    module,
    tmp_path: Path,
    items: list[dict],
    reviewed_idioms=None,
    german_function_words=None,
) -> tuple[list[tuple], list[tuple]]:
    """Derive an index from raw items and return its idiom entry and word rows.

    Without explicit reviewed data, empty lists keep the shipped ones out.
    """
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        "\n".join(json.dumps(item, ensure_ascii=False) for item in items) + "\n",
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"
    if reviewed_idioms is None:
        reviewed_idioms = module.ReviewedIdioms()
    if german_function_words is None:
        german_function_words = module.GermanFunctionWords()
    module.derive(
        source,
        output,
        "fixture-v1",
        reviewed_idioms=reviewed_idioms,
        german_function_words=german_function_words,
    )
    connection = sqlite3.connect(output)
    entries = connection.execute(
        "SELECT language, headword, upos, senses_json, source FROM idiom_entries "
        "ORDER BY headword, source"
    ).fetchall()
    words = connection.execute(
        "SELECT word, headword, source FROM idiom_words ORDER BY headword, word, source"
    ).fetchall()
    connection.close()
    return [
        (language, headword, upos, [sense["Gloss"] for sense in json.loads(senses)], source)
        for language, headword, upos, senses, source in entries
    ], words


def test_italian_idiom_headword_words_are_normalised_to_the_analyzers_tokens():
    module = load_script()
    function_words = module.GermanFunctionWords()
    cases = {
        # Already the analysis's words; the identity keeps the written headword.
        "a piedi": ("a piedi", ["a", "piedi"]),
        "di nuovo": ("di nuovo", ["di", "nuovo"]),
        "a poco a poco": ("a poco a poco", ["a", "poco", "a", "poco"]),
        # A consonant apocope takes its full form in the identity and words.
        "voler dire": ("volere dire", ["volere", "dire"]),
        "far finta": ("fare finta", ["fare", "finta"]),
        "per amor del cielo": ("per amore del cielo", ["per", "amore", "di", "il", "cielo"]),
        # An apostrophe apocope does the same (ADR 0186 §5).
        "a mo' di": ("a modo di", ["a", "modo", "di"]),
        "un po' di": ("un poco di", ["un", "poco", "di"]),
        # An elision splits at the apostrophe, typographic apostrophe included.
        "essere d'accordo": ("essere d'accordo", ["essere", "d'", "accordo"]),
        "essere d\u2019accordo": ("essere d\u2019accordo", ["essere", "d'", "accordo"]),
        # An elided apocope expands joined in the identity too, so it agrees
        # with the matching words instead of splitting the Idiom.
        "sant'antonio abate": ("santo antonio abate", ["santo", "antonio", "abate"]),
        "sant\u2019antonio abate": ("santo antonio abate", ["santo", "antonio", "abate"]),
        "Sant'Antonio abate": ("Santo Antonio abate", ["santo", "antonio", "abate"]),
        "senz'altro aiuto": ("senza altro aiuto", ["senza", "altro", "aiuto"]),
        # An articulated preposition expands into its two words.
        "in bocca al lupo": ("in bocca al lupo", ["in", "bocca", "a", "il", "lupo"]),
        "avere a che fare": ("avere a che fare", ["avere", "a", "che", "fare"]),
        "valere la pena": ("valere la pena", ["valere", "la", "pena"]),
        "tornare a galla": ("tornare a galla", ["tornare", "a", "galla"]),
        "per forza": ("per forza", ["per", "forza"]),
        "di solito": ("di solito", ["di", "solito"]),
        "a bocca aperta": ("a bocca aperta", ["a", "bocca", "aperta"]),
        "fare finta": ("fare finta", ["fare", "finta"]),
        "dare retta": ("dare retta", ["dare", "retta"]),
        "prendere in giro": ("prendere in giro", ["prendere", "in", "giro"]),
        "venire in mente": ("venire in mente", ["venire", "in", "mente"]),
        "fare a meno": ("fare a meno", ["fare", "a", "meno"]),
        "fare buio": ("fare buio", ["fare", "buio"]),
    }
    for headword, (identity, expected) in cases.items():
        item = {
            "word": headword,
            "lang_code": "it",
            "pos": "phrase",
            "senses": [{"glosses": ["fixture"]}],
        }
        assert module.idiom_entry_candidate(item, function_words, frozenset()) == (
            "it",
            identity,
            expected,
        )


def test_french_idiom_headword_words_are_normalised_to_the_analyzers_tokens():
    module = load_script()
    cases = {
        # Already the analysis's words.
        "avoir beau": ["avoir", "beau"],
        "prendre la mouche": ["prendre", "la", "mouche"],
        # An elision splits at the apostrophe, typographic apostrophe included.
        "s'en prendre à": ["s'", "en", "prendre", "à"],
        "d'œil": ["d'", "œil"],
        "d\u2019accord": ["d'", "accord"],
        # A contraction expands into its two words, including after an elision.
        "au fur et à mesure": ["à", "le", "fur", "et", "à", "mesure"],
        "du jour au lendemain": ["de", "le", "jour", "à", "le", "lendemain"],
        "des fois": ["de", "les", "fois"],
        "aux abois": ["à", "les", "abois"],
        "jusqu'au bout": ["jusqu'", "à", "le", "bout"],
        "jusqu'aux dents": ["jusqu'", "à", "les", "dents"],
    }
    for headword, expected in cases.items():
        words = module.idiom_headword_words(headword)
        assert module.idiom_matching_words("fr", words) == expected


def test_french_single_word_idiom_splits_into_matchable_words():
    module = load_script()
    # *d'accord* is one whitespace word that is never multiword until split.
    assert module.idiom_matching_words("fr", ["d'accord"]) == ["d'", "accord"]


def test_french_idiom_word_bound_counts_written_and_analysed_words():
    module = load_script()
    function_words = module.GermanFunctionWords()
    # The minimum counts the analysis's words: an elision splits one written
    # word into two (*d'accord* is *d'* *accord*). The maximum counts written
    # words: *au fur et à mesure* is five written words, six analyzed ones, and
    # a heavily elided four-word headword keeps matching.
    for headword in ("d'accord", "au fur et à mesure", "l'argent n'a pas d'odeur"):
        words = module.idiom_headword_words(headword)
        assert module.idiom_within_word_bound("fr", words), headword
        item = {
            "word": headword,
            "lang_code": "fr",
            "pos": "phrase",
            "senses": [{"glosses": ["fixture"]}],
        }
        candidate = module.idiom_entry_candidate(item, function_words, frozenset())
        assert candidate is not None
        assert candidate[1] == headword

    # A sixth written word is out, and German and Italian keep their own bound.
    assert not module.idiom_within_word_bound("fr", module.idiom_headword_words("a b c d e f"))
    assert module.idiom_word_bounds("fr") == (2, 5)
    assert module.idiom_word_bounds("de") == (2, 4)
    for language in ("de", "it", "el"):
        words = module.idiom_headword_words("a b c d e")
        assert not module.idiom_within_word_bound(language, words), language

    # German still counts its headword words without the placeholders.
    assert module.idiom_within_word_bound("de", ["etwas", "a", "b", "c"])
    assert not module.idiom_within_word_bound("de", ["etwas", "a", "b", "c", "d", "e"])


def test_french_tagged_forms_skips_malformed_entries():
    module = load_script()
    assert module.french_tagged_forms(None) == []
    assert module.french_tagged_forms(
        [
            "not-a-dict",
            {"form": 3},
            {"form": "   "},
            {"form": "-"},
            {"form": " Rendez-vous ", "tags": ["Masculine"]},
        ]
    ) == [("Rendez-vous", {"masculine"})]


def test_french_idioms_already_matched_keep_their_headword_words():
    module = load_script()
    # The probe's 14 matches carry no fused word, so normalisation leaves them
    # unchanged and the ordered matcher still sees them.
    matched = [
        "avoir beau",
        "faire semblant",
        "prendre la mouche",
        "laisser de côté",
        "en vouloir",
        "chemin de fer",
        "pomme de terre",
        "tout à coup",
        "quand même",
        "il y a",
        "à peu près",
        "le long de",
        "à la mode",
        "sans cesse",
    ]
    for headword in matched:
        words = module.idiom_headword_words(headword)
        assert module.idiom_matching_words("fr", words) == words


def test_greek_idiom_headword_words_are_normalised_to_the_analyzers_tokens():
    module = load_script()
    cases = {
        # Already the analysis's words.
        "κάτω κάτω": ["κάτω", "κάτω"],
        "εν πάση περιπτώσει": ["εν", "πάση", "περιπτώσει"],
        # An articulated preposition expands into the preposition and the
        # article the analyzer writes as its second token.
        "στο κάτω κάτω": ["σε", "το", "κάτω", "κάτω"],
        "στη μπάντα": ["σε", "τη", "μπάντα"],
        "στην άκρη της γλώσσας": ["σε", "την", "άκρη", "τησ", "γλώσσασ"],
        "στον ενικό": ["σε", "τον", "ενικό"],
        "στα χέρια": ["σε", "τα", "χέρια"],
        "στους δρόμους": ["σε", "τους", "δρόμουσ"],
        "στις πλατείες": ["σε", "τις", "πλατείεσ"],
        # An elision keeps its apostrophe in the one token the analyzer emits;
        # a typographic apostrophe folds to the ASCII form.
        "σχωρέσ' την": ["σχωρέσ'", "την"],
        "σχωρέσ\u2019 την": ["σχωρέσ'", "την"],
        # Every comma in a Greek headword word is dropped; most are edge
        # punctuation the analysis emits separately, and the written form keeps
        # the comma.
        "άκουσον, άκουσον": ["άκουσον", "άκουσον"],
        "σπίτι μου, σπιτάκι μου": ["σπίτι", "μου", "σπιτάκι", "μου"],
        "ό,τι και να": ["ότι", "και", "να"],
    }
    for headword, expected in cases.items():
        words = module.idiom_headword_words(headword)
        assert module.idiom_matching_words("el", words) == expected


def test_greek_tagged_form_rejects_a_malformed_or_variant_form():
    module = load_script()

    assert module.greek_tagged_form("not a form") is None
    assert module.greek_tagged_form({"form": ""}) is None
    assert module.greek_tagged_form({"form": "λέξη", "tags": ["archaic"]}) is None
    assert module.greek_tagged_form({"form": "λέξη", "tags": []}) == ("λέξη", set())


def test_greek_summary_past_skips_a_form_it_cannot_read():
    module = load_script()

    summary, imperfects = module.greek_summary_past(
        ["not a form", {"form": "", "tags": ["past"]}, {"form": "έλυσα", "tags": ["past"]}]
    )

    assert summary == "έλυσα"
    assert imperfects == set()


def test_greek_headword_word_that_is_only_commas_adds_nothing():
    module = load_script()

    assert module.idiom_matching_words("el", [","]) == []


def test_greek_idiom_headword_expansion_keeps_the_two_to_four_word_bound():
    module = load_script()
    function_words = module.GermanFunctionWords()
    # Four written words whose contraction adds a fifth matching word: the
    # bound counts the headword's own words, as an Italian contraction does.
    headword = "στην άκρη της γλώσσας"
    item = {
        "word": headword,
        "lang_code": "el",
        "pos": "phrase",
        "senses": [{"glosses": ["fixture"]}],
    }
    assert module.idiom_entry_candidate(item, function_words, frozenset()) == (
        "el",
        headword,
        ["σε", "την", "άκρη", "τησ", "γλώσσασ"],
    )


def test_greek_idioms_with_no_fused_word_keep_their_headword_words():
    module = load_script()
    # The probe's Greek matches carry no contraction, elision or in-word comma,
    # so normalisation leaves them unchanged.
    matched = [
        "πού και πού",
        "εν πάση περιπτώσει",
        "δόξα τω Θεώ",
        "με τη μία",
        "κάθε άλλο παρά",
    ]
    for headword in matched:
        words = module.idiom_headword_words(headword)
        # Normalisation still folds case, as the index's identity does, but it
        # adds no word.
        assert module.idiom_matching_words("el", words) == [word.casefold() for word in words]


def test_italian_idiom_apocope_and_full_form_headwords_are_one_idiom(tmp_path: Path):
    module = load_script()
    glosses = {
        "far finta": "to pretend",
        "fare finta": "to pretend, full form",
        "a mo' di": "like",
        "a modo di": "like, full form",
    }
    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": headword,
                "lang_code": "it",
                "pos": "phrase",
                "senses": [{"glosses": [gloss]}],
            }
            for headword, gloss in glosses.items()
        ],
    )

    # ADR 0186 §5: identity is the full form, so the apocopated and full-form
    # headwords share one entry instead of being two Idioms.
    assert entries == [
        ("it", "a modo di", "", ["like", "like, full form"], "wiktionary"),
        ("it", "fare finta", "", ["to pretend", "to pretend, full form"], "wiktionary"),
    ]
    matching = {}
    for word, headword, _source in words:
        matching.setdefault(headword, set()).add(word)
    assert matching == {
        "a modo di": {"a", "modo", "di"},
        "fare finta": {"fare", "finta"},
    }


def test_italian_idiom_apostrophe_table_is_the_producer_table():
    from mouseion_nlp.italian_tables import ITALIAN_APOSTROPHE_APOCOPES

    module = load_script()

    assert module.ITALIAN_APOSTROPHE_APOCOPES is ITALIAN_APOSTROPHE_APOCOPES


def test_idiom_headword_normalisation_is_italian_greek_and_french_only():
    module = load_script()
    function_words = module.GermanFunctionWords()
    cases = [
        ("de", "in den Arm nehmen", ["in", "den", "Arm", "nehmen"]),
        ("fr", "tomber d'accord", ["tomber", "d'", "accord"]),
        # Italian does not split a contraction that follows an elision.
        ("it", "tutt'al più", ["tutt'", "al", "più"]),
        # The Italian control has no fused word, so its words are unchanged.
        ("it", "in gamba", ["in", "gamba"]),
    ]
    for language, headword, expected in cases:
        item = {
            "word": headword,
            "lang_code": language,
            "pos": "phrase",
            "senses": [{"glosses": ["fixture"]}],
        }
        assert module.idiom_entry_candidate(item, function_words, frozenset()) == (
            language,
            headword,
            expected,
        )


def test_idiom_lookup_indexes_italian_contraction_elision_and_apocope_words(tmp_path: Path):
    module = load_script()
    headwords = [
        "in bocca al lupo",
        "per amor del cielo",
        "essere d'accordo",
        "voler dire",
    ]
    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": headword,
                "lang_code": "it",
                "pos": "phrase",
                "senses": [{"glosses": ["fixture"]}],
            }
            for headword in headwords
        ],
    )

    # The headword identity is the full form, so the apocopes are expanded.
    assert [headword for _language, headword, _upos, _senses, _source in entries] == sorted(
        ["in bocca al lupo", "per amore del cielo", "essere d'accordo", "volere dire"]
    )
    matching = {}
    for word, headword, _source in words:
        matching.setdefault(headword, set()).add(word)
    assert matching == {
        "in bocca al lupo": {"in", "bocca", "a", "il", "lupo"},
        "per amore del cielo": {"per", "amore", "di", "il", "cielo"},
        "essere d'accordo": {"essere", "d'", "accordo"},
        "volere dire": {"volere", "dire"},
    }


def test_idiom_lookup_indexes_greek_contraction_and_comma_words(tmp_path: Path):
    module = load_script()
    headwords = ["στο κάτω κάτω", "στα χέρια", "άκουσον, άκουσον", "σχωρέσ' την"]
    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": headword,
                "lang_code": "el",
                "pos": "phrase",
                "senses": [{"glosses": ["fixture"]}],
            }
            for headword in headwords
        ],
    )

    # The source headword stays the display form.
    assert [headword for _language, headword, _upos, _senses, _source in entries] == sorted(
        headwords
    )
    matching = {}
    for word, headword, _source in words:
        matching.setdefault(headword, set()).add(word)
    assert matching == {
        "στο κάτω κάτω": {"σε", "το", "κάτω"},
        "στα χέρια": {"σε", "τα", "χέρια"},
        "άκουσον, άκουσον": {"άκουσον"},
        "σχωρέσ' την": {"σχωρέσ'", "την"},
    }


def test_idiom_lookup_indexes_french_contraction_and_elision_words(tmp_path: Path):
    module = load_script()
    headwords = ["coup d'œil", "s'en prendre à", "pour l'instant", "du jour", "jusqu'au bout"]
    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": headword,
                "lang_code": "fr",
                "pos": "phrase",
                "senses": [{"glosses": ["fixture"]}],
            }
            for headword in headwords
        ],
    )

    # The source headword stays the display form.
    assert [headword for _language, headword, _upos, _senses, _source in entries] == sorted(
        headwords
    )
    matching = {}
    for word, headword, _source in words:
        matching.setdefault(headword, set()).add(word)
    assert matching == {
        "coup d'œil": {"coup", "d'", "œil"},
        "s'en prendre à": {"s'", "en", "prendre", "à"},
        "pour l'instant": {"pour", "l'", "instant"},
        "du jour": {"de", "le", "jour"},
        "jusqu'au bout": {"jusqu'", "à", "le", "bout"},
    }


def test_italian_idiom_contraction_table_is_the_producer_table():
    from mouseion_nlp.italian_tables import ITALIAN_CONTRACTIONS

    module = load_script()

    assert module.ITALIAN_IDIOM_CONTRACTIONS is ITALIAN_CONTRACTIONS


def test_italian_idiom_word_expands_an_elided_contraction_prefix():
    module = load_script()

    assert module.idiom_matching_words("it", ["dell'acqua"]) == ["di", "l'", "acqua"]


def test_idiom_lookup_excludes_proper_names_but_keeps_phrases(tmp_path: Path):
    module = load_script()

    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": "La Calamita",
                "lang_code": "it",
                "pos": "name",
                "senses": [{"glosses": ["a surname"]}],
            },
            # A lowercase-initial name is still a name.
            {
                "word": "mare Adriatico",
                "lang_code": "it",
                "pos": "name",
                "senses": [{"glosses": ["Adriatic Sea"]}],
            },
            # Phrase, prepositional phrase and proverb entries have no mapped
            # UPOS, but they are the idioms the index exists for.
            {
                "word": "in bocca al lupo",
                "lang_code": "it",
                "pos": "phrase",
                "senses": [{"glosses": ["good luck"]}],
            },
            {
                "word": "a vanvera",
                "lang_code": "it",
                "pos": "prep_phrase",
                "senses": [{"glosses": ["haphazardly"]}],
            },
            {
                "word": "l'appetito vien mangiando",
                "lang_code": "it",
                "pos": "proverb",
                "senses": [{"glosses": ["appetite comes with eating"]}],
            },
        ],
    )

    assert entries == [
        ("it", "a vanvera", "", ["haphazardly"], "wiktionary"),
        ("it", "in bocca al lupo", "", ["good luck"], "wiktionary"),
        ("it", "l'appetito vien mangiando", "", ["appetite comes with eating"], "wiktionary"),
    ]
    assert {headword for _word, headword, _source in words} == {
        "a vanvera",
        "in bocca al lupo",
        "l'appetito vien mangiando",
    }


def test_idiom_lookup_excludes_entries_with_only_the_literal_use_marker(tmp_path: Path):
    module = load_script()

    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": "allor che",
                "lang_code": "it",
                "pos": "conj",
                "senses": [
                    {"glosses": ["Used other than figuratively or idiomatically: see allor, che."]}
                ],
            },
            # Beside a real sense, the marker stays: it tells the provider
            # which use is literal.
            {
                "word": "al proprio posto",
                "lang_code": "it",
                "pos": "prep_phrase",
                "senses": [
                    {
                        "glosses": [
                            "Used other than figuratively or idiomatically: see al, proprio, posto."
                        ]
                    },
                    {"glosses": ["in one's lane; in one's place"]},
                ],
            },
        ],
    )

    assert entries == [
        (
            "it",
            "al proprio posto",
            "",
            [
                "Used other than figuratively or idiomatically: see al, proprio, posto.",
                "in one's lane; in one's place",
            ],
            "wiktionary",
        )
    ]
    assert {headword for _word, headword, _source in words} == {"al proprio posto"}


def test_german_demonym_entries_are_not_indexed(tmp_path: Path):
    module = load_script()

    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            # Most German demonyms carry Wiktionary's `demonym` tag.
            {
                "word": "Bad Kissingerin",
                "lang_code": "de",
                "pos": "noun",
                "senses": [
                    {
                        "tags": ["demonym", "feminine"],
                        "categories": ["German feminine nouns", "de:Demonyms"],
                        "glosses": ["a female native or inhabitant of Bad Kissingen"],
                    }
                ],
            },
            # Others, such as `New Yorker`, carry only the `de:Demonyms` category.
            {
                "word": "New Yorker",
                "lang_code": "de",
                "pos": "noun",
                "senses": [
                    {
                        "tags": ["masculine", "strong"],
                        "categories": ["German masculine nouns", "de:Demonyms"],
                        "glosses": ["New Yorker"],
                    }
                ],
            },
            # A German noun that is not a demonym stays.
            {
                "word": "alter Hase",
                "lang_code": "de",
                "pos": "noun",
                "senses": [{"glosses": ["old hand"]}],
            },
            # The rule is German-only: an Italian demonym stays indexed.
            {
                "word": "New Yorker",
                "lang_code": "it",
                "pos": "noun",
                "senses": [
                    {
                        "tags": ["demonym"],
                        "categories": ["it:Demonyms"],
                        "glosses": ["newyorkese"],
                    }
                ],
            },
        ],
    )

    assert entries == [
        ("it", "New Yorker", "NOUN", ["newyorkese"], "wiktionary"),
        ("de", "alter Hase", "NOUN", ["old hand"], "wiktionary"),
    ]
    assert {headword for _word, headword, _source in words} == {"New Yorker", "alter Hase"}


def test_german_function_word_entries_are_not_indexed(tmp_path: Path):
    module = load_script()
    function_words = module.load_german_function_words(module.default_german_function_words_path())

    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            # ADR 0158 §4: every word is a determiner, preposition, pronoun,
            # conjunction, particle or auxiliary.
            {
                "word": "der und der",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["so and so"]}],
            },
            {
                "word": "zu haben",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["to have"]}],
            },
            {
                "word": "an sein",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["to be on"]}],
            },
            {
                "word": "sein wie",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["to be like"]}],
            },
            # One content word keeps the entry.
            {
                "word": "vor allem",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["above all"]}],
            },
            {
                "word": "immer wieder",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["again and again"]}],
            },
            {
                "word": "nach Hause",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["home"]}],
            },
            # The same rule does not touch another language.
            {
                "word": "di e",
                "lang_code": "it",
                "pos": "phrase",
                "senses": [{"glosses": ["of and"]}],
            },
        ],
        german_function_words=function_words,
    )

    assert entries == [
        ("it", "di e", "", ["of and"], "wiktionary"),
        ("de", "immer wieder", "", ["again and again"], "wiktionary"),
        ("de", "nach Hause", "", ["home"], "wiktionary"),
        ("de", "vor allem", "", ["above all"], "wiktionary"),
    ]
    assert {headword for _word, headword, _source in words} == {
        "di e",
        "immer wieder",
        "nach Hause",
        "vor allem",
    }


def test_german_placeholder_entries_follow_the_placeholder_rule(tmp_path: Path):
    module = load_script()
    function_words = module.load_german_function_words(module.default_german_function_words_path())

    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            # ADR 0158 §3: the placeholder does not count toward the 2-4 word
            # bound, so this five-word headword is indexed.
            {
                "word": "jemanden auf den Arm nehmen",
                "lang_code": "de",
                "pos": "verb",
                "senses": [{"glosses": ["to pull someone's leg"]}],
            },
            # The only words besides the verb are a placeholder and a function
            # word, so these are not Idioms.
            {
                "word": "zu etwas kommen",
                "lang_code": "de",
                "pos": "verb",
                "senses": [{"glosses": ["to come to something"]}],
            },
            {
                "word": "zu sich kommen",
                "lang_code": "de",
                "pos": "verb",
                "senses": [{"glosses": ["to come to oneself"]}],
            },
            # The placeholder rule is German-only: an Italian headword made of
            # the same words stays indexed.
            {
                "word": "etwas sich",
                "lang_code": "it",
                "pos": "phrase",
                "senses": [{"glosses": ["someone themselves"]}],
            },
        ],
        german_function_words=function_words,
    )

    assert entries == [
        ("it", "etwas sich", "", ["someone themselves"], "wiktionary"),
        ("de", "jemanden auf den Arm nehmen", "VERB", ["to pull someone's leg"], "wiktionary"),
    ]
    assert words == [
        ("etwas", "etwas sich", "wiktionary"),
        ("sich", "etwas sich", "wiktionary"),
        ("arm", "jemanden auf den Arm nehmen", "wiktionary"),
        ("auf", "jemanden auf den Arm nehmen", "wiktionary"),
        ("den", "jemanden auf den Arm nehmen", "wiktionary"),
        ("jemanden", "jemanden auf den Arm nehmen", "wiktionary"),
        ("nehmen", "jemanden auf den Arm nehmen", "wiktionary"),
    ]


def test_reviewed_german_placeholders_do_not_count_toward_the_word_bound(tmp_path: Path):
    module = load_script()
    path = tmp_path / "reviewed_idioms.json"
    path.write_text(
        json.dumps(
            {
                "languages": {
                    "de": [
                        {
                            "headword": "jemanden auf den Arm nehmen",
                            "words": ["jemanden", "auf", "den", "Arm", "nehmen"],
                        }
                    ]
                }
            }
        ),
        encoding="utf-8",
    )

    reviewed = module.load_reviewed_idioms(path)

    assert reviewed.languages["de"][0].words == (
        "jemanden",
        "auf",
        "den",
        "Arm",
        "nehmen",
    )


def test_german_function_words_normalize_and_keep_their_version(tmp_path: Path):
    module = load_script()
    path = tmp_path / "german_function_words.json"
    path.write_text(
        json.dumps({"version": "german-test/2", "words": ["Der", "zu", "der"]}),
        encoding="utf-8",
    )

    function_words = module.load_german_function_words(path)

    assert function_words.version == "german-test/2"
    assert function_words.words == frozenset({"der", "zu"})


def test_german_function_words_default_version(tmp_path: Path):
    module = load_script()
    path = tmp_path / "german_function_words.json"
    path.write_text(json.dumps({"words": ["der"]}), encoding="utf-8")

    function_words = module.load_german_function_words(path)

    assert function_words.version == module.DEFAULT_GERMAN_FUNCTION_WORD_VERSION


@pytest.mark.parametrize(
    "payload",
    [
        [],
        {},
        {"words": "der"},
        {"words": ["der", ""]},
        {"words": [5]},
        {"words": ["|"]},
    ],
)
def test_german_function_words_reject_malformed_data(tmp_path: Path, payload):
    module = load_script()
    path = tmp_path / "german_function_words.json"
    path.write_text(json.dumps(payload), encoding="utf-8")

    with pytest.raises(ValueError, match="german function word"):
        module.load_german_function_words(path)


def test_committed_german_function_word_list_covers_each_category():
    module = load_script()

    function_words = module.load_german_function_words(module.default_german_function_words_path())

    assert function_words.version == "german-function-words/1"
    for word in (
        "der",  # determiner
        "ich",  # pronoun
        "an",  # preposition
        "und",  # conjunction
        "nicht",  # particle
        "sein",  # auxiliary
        "haben",
        "werden",
    ):
        assert function_words.contains(word), word
    for word in ("allem", "immer", "wieder", "hause"):
        assert not function_words.contains(word), word


def test_german_function_word_version_is_recorded_in_the_index(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text("", encoding="utf-8")
    output = tmp_path / "dictionary.sqlite"
    function_words = module.GermanFunctionWords(
        version="german-test/2", words=frozenset({"der", "und"})
    )

    module.derive(source, output, "fixture-v1", german_function_words=function_words)

    connection = sqlite3.connect(output)
    version = connection.execute(
        "SELECT value FROM metadata WHERE key = 'german_function_words_version'"
    ).fetchone()
    connection.close()
    assert version == ("german-test/2",)


def test_german_placeholder_positions_are_recorded_per_entry(tmp_path: Path):
    module = load_script()
    function_words = module.load_german_function_words(module.default_german_function_words_path())

    derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": "jemanden auf den Arm nehmen",
                "lang_code": "de",
                "pos": "verb",
                "senses": [{"glosses": ["to pull someone's leg"]}],
            },
            # The placeholder rule is German-only: the same words in an Italian
            # entry keep every position a matched word.
            {
                "word": "etwas sich",
                "lang_code": "it",
                "pos": "phrase",
                "senses": [{"glosses": ["someone themselves"]}],
            },
        ],
        german_function_words=function_words,
    )

    connection = sqlite3.connect(tmp_path / "dictionary.sqlite")
    rows = connection.execute(
        "SELECT language, headword, placeholder_positions_json FROM idiom_entries "
        "ORDER BY language, headword"
    ).fetchall()
    connection.close()
    assert rows == [
        ("de", "jemanden auf den Arm nehmen", "[0]"),
        ("it", "etwas sich", "[]"),
    ]


def test_french_reflexive_positions_are_recorded_per_entry(tmp_path: Path):
    module = load_script()

    derive_idiom_rows(
        module,
        tmp_path,
        [
            # ADR 0187 §2: a standalone se/s' is a required word class, so its
            # position is recorded for matching. The elided headword word is
            # already split into the analysis's s' + en.
            {
                "word": "s'en prendre à",
                "lang_code": "fr",
                "pos": "verb",
                "senses": [{"glosses": ["to take it out on"]}],
            },
            {
                "word": "se rendre compte",
                "lang_code": "fr",
                "pos": "verb",
                "senses": [{"glosses": ["to realise"]}],
            },
            # The word class is French-only: an Italian se stays a matched word.
            {
                "word": "se qualcosa",
                "lang_code": "it",
                "pos": "phrase",
                "senses": [{"glosses": ["if something"]}],
            },
        ],
    )

    connection = sqlite3.connect(tmp_path / "dictionary.sqlite")
    rows = connection.execute(
        "SELECT language, headword, words_json, reflexive_positions_json FROM idiom_entries "
        "ORDER BY language, headword"
    ).fetchall()
    connection.close()
    assert rows == [
        ("fr", "s'en prendre à", '["s\'","en","prendre","à"]', "[0]"),
        ("fr", "se rendre compte", '["se","rendre","compte"]', "[0]"),
        ("it", "se qualcosa", '["se","qualcosa"]', "[]"),
    ]


def test_french_reflexive_word_class_positions():
    module = load_script()

    assert module.idiom_reflexive_positions("fr", ["s'", "en", "prendre", "à"]) == [0]
    assert module.idiom_reflexive_positions("fr", ["se", "rendre", "compte"]) == [0]
    # The class reads the surface, so s'il's s' is the same word class; that is
    # what keeps s'il te plaît matching (ADR 0187 §2).
    assert module.idiom_reflexive_positions("fr", ["s'", "il", "te", "plaît"]) == [0]
    assert module.idiom_reflexive_positions("fr", ["il", "te", "plaît"]) == []
    # German sich is a placeholder, not this class.
    assert module.idiom_reflexive_positions("de", ["sich", "erholen"]) == []


def test_greek_weak_pronoun_word_class_positions():
    module = load_script()
    reviewed = module.REVIEWED_IDIOM_SOURCE

    # ADR 0188 §5: a reviewed row's person-fixed indirect-object clitic is a
    # required word class, so its position is recorded and it matches any
    # person's clitic.
    assert module.idiom_reflexive_positions("el", ["μου", "τη", "δίνει"], reviewed) == [0]
    for person in ["σου", "του", "της", "μας", "σας", "τους"]:
        assert module.idiom_reflexive_positions("el", [person, "τη", "δίνει"], reviewed) == [0]
    # A dictionary-derived Greek headword may use του/της as an article or a
    # possessive, so it records no class and keeps literal matching.
    assert module.idiom_reflexive_positions("el", ["μου", "τη", "δίνει"]) == []
    assert module.idiom_reflexive_positions("el", ["τησ", "προκοπήσ"]) == []
    assert module.idiom_reflexive_positions("el", ["κιβωτόσ", "του", "νώε"]) == []
    # Object clitics stay literal, not part of the class.
    assert module.idiom_reflexive_positions("el", ["τα", "φτιάχνω"], reviewed) == []
    assert module.idiom_reflexive_positions("el", ["την", "πατάω"], reviewed) == []
    # The French reflexive class is unchanged, whatever the source.
    assert module.idiom_reflexive_positions("fr", ["se", "rendre", "compte"]) == [0]
    assert module.idiom_reflexive_positions("fr", ["se", "rendre", "compte"], reviewed) == [0]


def test_dictionary_greek_idioms_keep_weak_pronouns_literal(tmp_path: Path):
    module = load_script()

    derive_idiom_rows(
        module,
        tmp_path,
        [
            # ADR 0188 §5: clitic idioms come from the reviewed-idioms source.
            # A dictionary headword's μου/της/του stays a literal word, so it
            # matches its own surface and does not become a required class.
            {
                "word": "μου τη δίνει",
                "lang_code": "el",
                "pos": "verb",
                "senses": [{"glosses": ["to drive someone up the wall"]}],
            },
            {
                "word": "της προκοπής",
                "lang_code": "el",
                "pos": "phrase",
                "senses": [{"glosses": ["worthwhile"]}],
            },
            {
                "word": "Κιβωτός του Νώε",
                "lang_code": "el",
                "pos": "phrase",
                "senses": [{"glosses": ["Noah's ark"]}],
            },
        ],
    )

    connection = sqlite3.connect(tmp_path / "dictionary.sqlite")
    rows = connection.execute(
        "SELECT language, headword, words_json, reflexive_positions_json "
        "FROM idiom_entries ORDER BY headword"
    ).fetchall()
    connection.close()
    assert rows == [
        ("el", "Κιβωτός του Νώε", '["κιβωτόσ","του","νώε"]', "[]"),
        ("el", "μου τη δίνει", '["μου","τη","δίνει"]', "[]"),
        ("el", "της προκοπής", '["τησ","προκοπήσ"]', "[]"),
    ]


def test_german_verb_frame_labelled_phrase_is_not_an_idiom(tmp_path: Path):
    module = load_script()
    function_words = module.load_german_function_words(module.default_german_function_words_path())

    entries, _words = derive_idiom_rows(
        module,
        tmp_path,
        [
            # The same frame Wiktionary also lists as a verb: the label does
            # not decide whether the content-word rule applies.
            {
                "word": "zu etwas kommen",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["to come to something"]}],
            },
            # A verb entry gives the rule the verb lemma *kommen*.
            {
                "word": "kommen",
                "lang_code": "de",
                "pos": "verb",
                "senses": [{"glosses": ["to come"]}],
            },
            # One content word that is not a verb keeps the entry.
            {
                "word": "vor allem",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["above all"]}],
            },
        ],
        german_function_words=function_words,
    )

    assert entries == [("de", "vor allem", "", ["above all"], "wiktionary")]


def test_reviewed_german_verb_frame_is_rejected(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        json.dumps(
            {
                "word": "kommen",
                "lang_code": "de",
                "pos": "verb",
                "senses": [{"glosses": ["to come"]}],
            }
        )
        + "\n",
        encoding="utf-8",
    )
    reviewed_path = tmp_path / "reviewed_idioms.json"
    reviewed_path.write_text(
        json.dumps(
            {
                "languages": {
                    "de": [
                        {
                            "headword": "zu etwas kommen",
                            "words": ["zu", "etwas", "kommen"],
                        }
                    ]
                }
            }
        ),
        encoding="utf-8",
    )

    with pytest.raises(ValueError, match="not an Idiom"):
        module.derive(
            source,
            tmp_path / "dictionary.sqlite",
            "fixture-v1",
            reviewed_idioms=module.load_reviewed_idioms(reviewed_path),
            german_function_words=module.load_german_function_words(
                module.default_german_function_words_path()
            ),
        )


def test_reviewed_filter_fingerprints_change_with_their_contents(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text("", encoding="utf-8")

    def fingerprints(function_words, exclude):
        module.derive(
            source,
            tmp_path / "dictionary.sqlite",
            "fixture-v1",
            reviewed_idioms=module.ReviewedIdioms(version="reviewed-idioms/2", exclude=exclude),
            german_function_words=function_words,
        )
        connection = sqlite3.connect(tmp_path / "dictionary.sqlite")
        rows = dict(
            connection.execute(
                "SELECT key, value FROM metadata WHERE key IN "
                "('german_function_words_sha256', 'reviewed_idioms_exclude_sha256')"
            ).fetchall()
        )
        connection.close()
        return rows

    first = fingerprints(
        module.GermanFunctionWords(version="german-function-words/1", words=frozenset({"der"})),
        {"de": frozenset({"just for fun"})},
    )
    same = fingerprints(
        module.GermanFunctionWords(version="german-function-words/1", words=frozenset({"der"})),
        {"de": frozenset({"just for fun"})},
    )
    changed_words = fingerprints(
        module.GermanFunctionWords(
            version="german-function-words/1", words=frozenset({"der", "und"})
        ),
        {"de": frozenset({"just for fun"})},
    )
    changed_exclude = fingerprints(
        module.GermanFunctionWords(version="german-function-words/1", words=frozenset({"der"})),
        {"de": frozenset({"just for fun", "ich bin Jude"})},
    )

    assert first == same
    assert first["german_function_words_sha256"] != changed_words["german_function_words_sha256"]
    assert (
        first["reviewed_idioms_exclude_sha256"] != changed_exclude["reviewed_idioms_exclude_sha256"]
    )


def test_reviewed_idiom_is_indexed_even_when_wiktionary_lists_it_as_a_name(tmp_path: Path):
    module = load_script()
    reviewed_path = tmp_path / "reviewed_idioms.json"
    reviewed_path.write_text(
        json.dumps(
            {"languages": {"it": [{"headword": "Far West", "words": ["Far", "West"]}]}},
        ),
        encoding="utf-8",
    )

    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": "Far West",
                "lang_code": "it",
                "pos": "name",
                "senses": [{"glosses": ["a state of lawlessness"]}],
            },
        ],
        reviewed_idioms=module.load_reviewed_idioms(reviewed_path),
    )

    assert entries == [("it", "Far West", "", [], "reviewed-idioms")]
    assert words == [
        ("far", "Far West", "reviewed-idioms"),
        ("west", "Far West", "reviewed-idioms"),
    ]


def test_reviewed_italian_idiom_survives_the_headword_normalisation(tmp_path: Path):
    module = load_script()
    reviewed_path = tmp_path / "reviewed_idioms.json"
    reviewed_path.write_text(
        json.dumps(
            {
                "languages": {
                    "it": [
                        {
                            "headword": "in bocca al lupo",
                            "words": ["in", "bocca", "a", "il", "lupo"],
                        }
                    ]
                }
            }
        ),
        encoding="utf-8",
    )

    reviewed = module.load_reviewed_idioms(reviewed_path)

    assert reviewed.languages["it"][0].words == ("in", "bocca", "a", "il", "lupo")

    entries, words = derive_idiom_rows(module, tmp_path, [], reviewed_idioms=reviewed)

    assert entries == [("it", "in bocca al lupo", "", [], "reviewed-idioms")]
    assert words == [
        ("a", "in bocca al lupo", "reviewed-idioms"),
        ("bocca", "in bocca al lupo", "reviewed-idioms"),
        ("il", "in bocca al lupo", "reviewed-idioms"),
        ("in", "in bocca al lupo", "reviewed-idioms"),
        ("lupo", "in bocca al lupo", "reviewed-idioms"),
    ]


def test_single_word_names_still_reach_the_lemma_entries(tmp_path: Path):
    module = load_script()

    derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": "Roma",
                "lang_code": "it",
                "pos": "name",
                "senses": [{"glosses": ["Rome"]}],
            },
        ],
    )

    connection = sqlite3.connect(tmp_path / "dictionary.sqlite")
    rows = connection.execute(
        "SELECT language, lemma, upos FROM entries WHERE lemma = 'roma'"
    ).fetchall()
    connection.close()
    assert rows == [("it", "roma", "")]


def test_reviewed_idioms_use_their_own_source_and_version(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text("", encoding="utf-8")
    reviewed_path = tmp_path / "reviewed_idioms.json"
    reviewed_path.write_text(
        json.dumps(
            {
                "version": "reviewed-test/1",
                "languages": {
                    "el": [
                        {
                            "headword": "κάνω τα στραβά μάτια",
                            "words": ["κάνω", "τα", "στραβά", "μάτια"],
                        }
                    ]
                },
            },
            ensure_ascii=False,
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(
        source,
        output,
        "fixture-v1",
        reviewed_idioms=module.load_reviewed_idioms(reviewed_path),
    )

    connection = sqlite3.connect(output)
    entries = connection.execute(
        "SELECT language, headword, upos, words_json, senses_json, source, version "
        "FROM idiom_entries"
    ).fetchall()
    words = connection.execute(
        "SELECT language, word, headword, upos, source FROM idiom_words ORDER BY word"
    ).fetchall()
    connection.close()

    assert entries == [
        (
            "el",
            "κάνω τα στραβά μάτια",
            "",
            '["κάνω","τα","στραβά","μάτια"]',
            "[]",
            "reviewed-idioms",
            "reviewed-test/1",
        )
    ]
    assert words == [
        ("el", "κάνω", "κάνω τα στραβά μάτια", "", "reviewed-idioms"),
        ("el", "μάτια", "κάνω τα στραβά μάτια", "", "reviewed-idioms"),
        ("el", "στραβά", "κάνω τα στραβά μάτια", "", "reviewed-idioms"),
        ("el", "τα", "κάνω τα στραβά μάτια", "", "reviewed-idioms"),
    ]


def test_reviewed_french_idiom_keeps_its_reflexive_class_and_reviewed_senses(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text("", encoding="utf-8")
    reviewed_path = tmp_path / "reviewed_idioms.json"
    reviewed_path.write_text(
        json.dumps(
            {
                "version": "reviewed-test/2",
                "languages": {
                    "fr": [
                        {
                            "headword": "se rendre compte",
                            "words": ["se", "rendre", "compte"],
                            "senses": [{"gloss": "to realise; to become aware"}],
                        }
                    ]
                },
            }
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(
        source,
        output,
        "fixture-v1",
        reviewed_idioms=module.load_reviewed_idioms(reviewed_path),
    )

    connection = sqlite3.connect(output)
    entry = connection.execute(
        "SELECT language, headword, upos, words_json, placeholder_positions_json, "
        "reflexive_positions_json, senses_json, source, version FROM idiom_entries"
    ).fetchall()
    words = connection.execute(
        "SELECT language, word, headword, upos, source FROM idiom_words ORDER BY word"
    ).fetchall()
    connection.close()

    assert len(entry) == 1
    (
        language,
        headword,
        upos,
        words_json,
        placeholders,
        reflexives,
        senses_json,
        source_name,
        version,
    ) = entry[0]
    assert (language, headword, upos) == ("fr", "se rendre compte", "")
    assert json.loads(words_json) == ["se", "rendre", "compte"]
    assert json.loads(placeholders) == []
    # ADR 0187 §2: the clitic is required, so the derivation records its
    # position as a reflexive word class rather than a German-style placeholder.
    assert json.loads(reflexives) == [0]
    assert (source_name, version) == ("reviewed-idioms", "reviewed-test/2")
    # ADR 0187 §3: the row carries its reviewed sense, and the derivation gives
    # it a stable evidence ID from the reviewed source and version, so a
    # provider Gloss can cite it.
    assert json.loads(senses_json) == [
        {
            "Gloss": "to realise; to become aware",
            "evidence_id": "reviewed-test/2:se rendre compte:1",
            "Source": "reviewed-idioms",
            "Origin": "Mouseion reviewed idiom list",
            "Version": "reviewed-test/2",
        }
    ]
    assert words == [
        ("fr", "compte", "se rendre compte", "", "reviewed-idioms"),
        ("fr", "rendre", "se rendre compte", "", "reviewed-idioms"),
        ("fr", "se", "se rendre compte", "", "reviewed-idioms"),
    ]


def test_reviewed_greek_idiom_keeps_its_weak_pronoun_class(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text("", encoding="utf-8")
    reviewed_path = tmp_path / "reviewed_idioms.json"
    reviewed_path.write_text(
        json.dumps(
            {
                "version": "reviewed-test/3",
                "languages": {
                    "el": [
                        {
                            "headword": "μου τη δίνει",
                            "words": ["μου", "τη", "δίνει"],
                            "senses": [{"gloss": "to drive someone up the wall"}],
                        }
                    ]
                },
            }
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"

    module.derive(
        source,
        output,
        "fixture-v1",
        reviewed_idioms=module.load_reviewed_idioms(reviewed_path),
    )

    connection = sqlite3.connect(output)
    entry = connection.execute(
        "SELECT language, headword, words_json, placeholder_positions_json, "
        "reflexive_positions_json, senses_json, source, version FROM idiom_entries"
    ).fetchall()
    words = connection.execute(
        "SELECT language, word, headword, upos, source FROM idiom_words ORDER BY word"
    ).fetchall()
    connection.close()

    assert len(entry) == 1
    (
        language,
        headword,
        words_json,
        placeholders,
        reflexives,
        senses_json,
        source_name,
        version,
    ) = entry[0]
    assert (language, headword) == ("el", "μου τη δίνει")
    # ADR 0188 §5: the indirect-object clitic is a required word class, so its
    # position is recorded; the object clitic τη keeps its literal token.
    assert json.loads(words_json) == ["μου", "τη", "δίνει"]
    assert json.loads(placeholders) == []
    assert json.loads(reflexives) == [0]
    assert (source_name, version) == ("reviewed-idioms", "reviewed-test/3")
    assert json.loads(senses_json)[0]["Gloss"] == "to drive someone up the wall"
    assert words == [
        ("el", "δίνει", "μου τη δίνει", "", "reviewed-idioms"),
        ("el", "μου", "μου τη δίνει", "", "reviewed-idioms"),
        ("el", "τη", "μου τη δίνει", "", "reviewed-idioms"),
    ]


def test_committed_reviewed_greek_clitic_idioms_carry_their_reviewed_sense():
    module = load_script()
    reviewed = module.load_reviewed_idioms(module.default_reviewed_idioms_path())
    greek = reviewed.languages["el"]
    expected = [
        ("μου τη δίνει", ["to get on someone's nerves, to irritate"], [0]),
        ("την πατάω", ["to get caught out, to be caught in the act"], []),
        (
            "τα φτιάχνω",
            ["to make up, to reconcile", "to get together, to become a couple"],
            [],
        ),
        ("τα καταφέρνω", ["to manage, to succeed"], []),
        ("κάνω πλάκα", ["to joke, to kid"], []),
        ("παίρνω τα βουνά", ["to take to the hills, to run away"], []),
    ]

    assert reviewed.version == "reviewed-idioms/4"
    assert [row.headword for row in greek] == [headword for headword, _, _ in expected]
    for row, (headword, glosses, reflexives) in zip(greek, expected, strict=True):
        assert row.words == tuple(headword.split())
        assert [sense.gloss for sense in row.senses] == glosses
        assert [sense.evidence_id for sense in row.senses] == [
            f"reviewed-idioms/4:{headword}:{ordinal}" for ordinal in range(1, len(glosses) + 1)
        ]
        matching = module.idiom_matching_words("el", list(row.words))
        assert (
            module.idiom_reflexive_positions("el", matching, module.REVIEWED_IDIOM_SOURCE)
            == reflexives
        )


def test_greek_idiom_review_cases_cite_the_minted_reviewed_sense_ids():
    module = load_script()
    reviewed = module.load_reviewed_idioms(module.default_reviewed_idioms_path())
    by_headword = {row.headword: row for row in reviewed.languages["el"]}
    cases_path = (
        Path(__file__).parents[2] / "cmd" / "glossreview" / "testdata" / "idiom_review_cases.json"
    )
    cases = json.loads(cases_path.read_text(encoding="utf-8"))["cases"]

    greek = [case for case in cases if case["language"] == "el"]
    assert greek
    # ADR 0188 §5 guard: this headword would match the έχω-gap false positive
    # the idiom-review-v6 control pins, so it stays out of the reviewed list.
    assert "τι να σου πω" not in by_headword
    for case in greek:
        if case["headword"] not in {"μου τη δίνει", "την πατάω", "τα φτιάχνω"}:
            continue
        row = by_headword[case["headword"]]
        assert [evidence["evidence_id"] for evidence in case["evidence"]] == [
            sense.evidence_id for sense in row.senses
        ]
        assert [evidence["gloss"] for evidence in case["evidence"]] == [
            sense.gloss for sense in row.senses
        ]


def test_committed_reviewed_idiom_list_loads_every_launch_language():
    module = load_script()

    reviewed = module.load_reviewed_idioms(module.default_reviewed_idioms_path())

    assert reviewed.version == "reviewed-idioms/4"
    assert "it" in reviewed.languages
    assert "de" in reviewed.languages
    assert "el" in reviewed.languages
    assert "fr" in reviewed.languages
    french = reviewed.languages["fr"]
    assert [row.headword for row in french] == ["se rendre compte"]
    assert french[0].words == ("se", "rendre", "compte")
    assert [sense.gloss for sense in french[0].senses] == ["to realise; to become aware"]
    assert {"ich bin Jude", "just for fun"} <= reviewed.exclude["de"]
    # German demonyms are dropped by Wiktionary's tag or category, not listed here.
    assert "Bad Kissingerin" not in reviewed.exclude["de"]


def test_reviewed_exclude_drops_a_wiktionary_entry_only_for_its_language(tmp_path: Path):
    module = load_script()
    reviewed_path = tmp_path / "reviewed_idioms.json"
    reviewed_path.write_text(
        json.dumps(
            {
                "version": "reviewed-idioms/2",
                "languages": {"de": [], "it": []},
                "exclude": {"de": ["just for fun"], "it": []},
            }
        ),
        encoding="utf-8",
    )

    entries, words = derive_idiom_rows(
        module,
        tmp_path,
        [
            {
                "word": "just for fun",
                "lang_code": "de",
                "pos": "phrase",
                "senses": [{"glosses": ["just for fun"]}],
            },
            {
                "word": "just for fun",
                "lang_code": "it",
                "pos": "phrase",
                "senses": [{"glosses": ["just for fun"]}],
            },
        ],
        reviewed_idioms=module.load_reviewed_idioms(reviewed_path),
    )

    assert entries == [("it", "just for fun", "", ["just for fun"], "wiktionary")]
    assert words == [
        ("for", "just for fun", "wiktionary"),
        ("fun", "just for fun", "wiktionary"),
        ("just", "just for fun", "wiktionary"),
    ]


@pytest.mark.parametrize(
    "payload",
    [
        [],
        {"languages": []},
        {"languages": {"it": {}}},
        {"languages": {"it": ["not an object"]}},
        {"languages": {"it": [{}]}},
        {"languages": {"it": [{"headword": "x", "words": []}]}},
        {"languages": {"it": [{"headword": "x", "words": [""]}]}},
        {"languages": {"it": [{"headword": "in gamba", "words": ["in", "gambe"]}]}},
        {"languages": {"it": [{"headword": "x", "words": ["a"]}]}},
        {"languages": {"it": [{"headword": "x", "words": ["a", "b", "c", "d", "e"]}]}},
        {
            "languages": {
                "fr": [
                    {
                        "headword": "se rendre compte",
                        "words": ["se", "rendre", "compte"],
                        "senses": {},
                    }
                ]
            }
        },
        {
            "languages": {
                "fr": [
                    {
                        "headword": "se rendre compte",
                        "words": ["se", "rendre", "compte"],
                        "senses": ["to realise"],
                    }
                ]
            }
        },
        {
            "languages": {
                "fr": [
                    {
                        "headword": "se rendre compte",
                        "words": ["se", "rendre", "compte"],
                        "senses": [{}],
                    }
                ]
            }
        },
        {
            "languages": {
                "fr": [
                    {
                        "headword": "se rendre compte",
                        "words": ["se", "rendre", "compte"],
                        "senses": [{"gloss": "  "}],
                    }
                ]
            }
        },
        {
            "languages": {
                "fr": [
                    {
                        "headword": "se rendre compte",
                        "words": ["se", "rendre", "compte"],
                        "senses": [{"gloss": "to realise", "evidence_id": "authored"}],
                    }
                ]
            }
        },
        {"languages": {"xx": []}},
        {"exclude": []},
        {"exclude": {"it": "just for fun"}},
        {"exclude": {"it": [""]}},
        {"exclude": {"it": ["   "]}},
        {"exclude": {"it": [3]}},
        {"exclude": {"xx": []}},
    ],
)
def test_reviewed_idioms_reject_malformed_data(tmp_path: Path, payload):
    module = load_script()
    path = tmp_path / "reviewed_idioms.json"
    path.write_text(json.dumps(payload), encoding="utf-8")

    with pytest.raises(ValueError, match="reviewed idiom"):
        module.load_reviewed_idioms(path)


def test_reviewed_idioms_default_version_and_empty_languages(tmp_path: Path):
    module = load_script()
    path = tmp_path / "reviewed_idioms.json"
    path.write_text(json.dumps({"languages": {}}), encoding="utf-8")

    reviewed = module.load_reviewed_idioms(path)

    assert reviewed.version == module.DEFAULT_REVIEWED_IDIOM_VERSION
    assert reviewed.languages == {}
    assert reviewed.exclude == {}


SYNTHETIC_LS = """<?xml version="1.0" encoding="UTF-8"?>
<TEI.2>
<text><body>
<entryFree id="n10" key="dico2" type="main"><orth extent="full" lang="la">dīco</orth>, <itype>are</itype>,
  <sense id="n10.0" n="I" level="1"><hi rend="ital">To dedicate</hi>, <hi rend="ital">consecrate</hi>:
    <cit><quote lang="la">aedem,</quote> <trans><tr>a temple</tr>,</trans>
    <bibl n="urn:cts:latinLit:phi0474.phi001:1:2"><author>Cic.</author> Att. 1, 2</bibl></cit>;
    <bibl><author>id.</author> Fam. 2, 3</bibl>; <bibl>4, 5</bibl>.</sense>
  <sense id="n10.1" n="A" level="2"><hi rend="ital">Comp.</hi> <hi rend="ital">Hence</hi> <xr><lbl>v.</lbl>
    <ref type="sym" targOrder="U">dicto</ref></xr>; <xr><lbl>cf.</lbl> <ref type="sym" targOrder="U">infra</ref></xr>.</sense>
</entryFree>
<entryFree id="n9" key="dico1" type="main"><orth extent="full" lang="la">dīco</orth>, <itype>dixi</itype>,
  <sense id="n9.0" n="I" level="1"><hi rend="ital">To say</hi>, <hi rend="ital">speak</hi>: <bibl><author>Ov.</author> M. 1, 1</bibl>.</sense>
  <sense id="n9.2" n="A" level="2"><hi rend="ital">Sup.</hi> <hi rend="ital">Esp.</hi> <hi rend="ital">to name</hi>.</sense>
  <sense id="n9.1" n="A" level="2"><hi rend="ital">To tell</hi>.</sense>
  <sense id="n9.10" n="A" level="2"><hi rend="ital">To declare</hi>.</sense>
</entryFree>
<entryFree id="n11" key="dicto" type="main"><orth extent="full" lang="la">dictō</orth>, <itype>are</itype>, <hi rend="ital">no sense element</hi>.</entryFree>
<entryFree id="n12" key="Roma" type="main"><orth extent="full" lang="la">Rōma</orth>, <sense id="n12.0" n="I" level="1"><hi rend="ital">Rome</hi>.</sense></entryFree>
<entryFree id="n13" key="stub" type="gloss"><orth>stub</orth>, <foreign lang="greek">x</foreign>, Gloss. Philox.</entryFree>
</body></text>
</TEI.2>
"""


def ls_index(tmp_path: Path, module, xml: str = SYNTHETIC_LS) -> list:
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        json.dumps(
            {"word": "Haus", "lang_code": "de", "pos": "noun", "senses": [{"glosses": ["house"]}]}
        ),
        encoding="utf-8",
    )
    ls_dir = tmp_path / "ls"
    ls_dir.mkdir()
    (ls_dir / "lat.ls.perseus-eng1.xml").write_text(xml, encoding="utf-8")
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1", ls=module.LsSource(directory=ls_dir, pin="lspin"))
    connection = sqlite3.connect(output)
    try:
        assert connection.execute("SELECT value FROM metadata WHERE key = 'ls_pin'").fetchone() == (
            "lspin",
        )
        assert connection.execute(
            "SELECT value FROM metadata WHERE key = 'index_format'"
        ).fetchone() == ("14",)
        return connection.execute(
            "SELECT entry_id, headword, orth, senses_json, homograph FROM ls_entries"
        ).fetchall()
    finally:
        connection.close()


def test_ls_entries_keep_homographs_in_id_order_and_skip_non_main_entries(tmp_path: Path):
    rows = ls_index(tmp_path, load_script())

    # Numeric id order (n9 before n10), bare keys with homograph digits dropped,
    # the macron spelling kept as orth, and the gloss stub left out.
    assert [(row[0], row[1], row[2]) for row in rows] == [
        ("n9", "dico", "dīco"),
        ("n10", "dico", "dīco"),
        ("n11", "dicto", "dictō"),
        ("n12", "Roma", "Rōma"),
    ]


def test_ls_entries_keep_the_source_homograph_number(tmp_path: Path):
    rows = {row[0]: row for row in ls_index(tmp_path, load_script())}

    assert (rows["n9"][4], rows["n10"][4], rows["n11"][4]) == (1, 2, 0)


def test_ls_homograph_number_is_the_keys_trailing_digits():
    module = load_script()

    assert module.ls_homograph_number("Pennus2") == 2
    assert module.ls_homograph_number("dico") == 0
    assert module.ls_homograph_number("dico12") == 12


def test_ls_entry_without_senses_is_kept_empty(tmp_path: Path):
    rows = {row[0]: row for row in ls_index(tmp_path, load_script())}

    assert json.loads(rows["n11"][3]) == []


def test_ls_senses_follow_id_order_not_repeated_n_labels(tmp_path: Path):
    rows = {row[0]: row for row in ls_index(tmp_path, load_script())}
    senses = json.loads(rows["n9"][3])

    assert [sense["id"] for sense in senses] == ["n9.0", "n9.1", "n9.2", "n9.10"]
    assert [sense["n"] for sense in senses] == ["I", "A", "A", "A"]
    assert [sense["level"] for sense in senses] == [1, 2, 2, 2]


def test_ls_outline_definitions_leave_out_abbreviations_and_citations(tmp_path: Path):
    rows = {row[0]: row for row in ls_index(tmp_path, load_script())}
    nine = {sense["id"]: sense for sense in json.loads(rows["n9"][3])}
    ten = {sense["id"]: sense for sense in json.loads(rows["n10"][3])}

    assert nine["n9.0"]["definitions"] == ["To say", "speak"]
    assert nine["n9.2"]["definitions"] == ["to name"]  # "Sup." and "Esp." are abbreviations
    assert ten["n10.0"]["definitions"] == ["To dedicate", "consecrate"]
    assert ten["n10.0"]["glosses"] == ["To dedicate", "consecrate"]
    assert ten["n10.0"]["phrases"] == ["a temple"]  # translates the quotation (#2799)
    assert ten["n10.1"]["definitions"] == ["Hence"]  # "Comp." is an abbreviation


def test_ls_citations_carry_their_author_reference(tmp_path: Path):
    rows = {row[0]: row for row in ls_index(tmp_path, load_script())}
    senses = json.loads(rows["n10"][3])

    assert senses[0]["citations"] == [
        {"author": "Cic.", "text": "Cic. Att. 1, 2"},
        {"author": "Cic.", "text": "id. Fam. 2, 3"},  # "id." repeats the previous author
        {"text": "4, 5"},  # no author element, so no author reference
    ]


def test_ls_cross_references_resolve_to_a_unique_target_or_stay_unresolved(tmp_path: Path):
    rows = {row[0]: row for row in ls_index(tmp_path, load_script())}
    senses = json.loads(rows["n10"][3])

    assert senses[1]["crossrefs"] == [
        {"text": "dicto", "entry_id": "n11", "headword": "dicto"},
        {"text": "infra"},
    ]


def test_ls_cross_reference_to_a_homograph_headword_is_ambiguous(tmp_path: Path):
    module = load_script()
    xml = SYNTHETIC_LS.replace('<ref type="sym" targOrder="U">dicto</ref>', "<ref>dīco</ref>")
    rows = {row[0]: row for row in ls_index(tmp_path, module, xml)}

    assert json.loads(rows["n10"][3])[1]["crossrefs"][0] == {"text": "dīco"}


def test_ls_cross_reference_with_a_homograph_number_picks_that_entry(tmp_path: Path):
    module = load_script()
    xml = SYNTHETIC_LS.replace('<ref type="sym" targOrder="U">dicto</ref>', "<ref>dico1</ref>")
    rows = {row[0]: row for row in ls_index(tmp_path, module, xml)}

    assert json.loads(rows["n10"][3])[1]["crossrefs"][0] == {
        "text": "dico1",
        "entry_id": "n9",
        "headword": "dico",
    }


def test_without_ls_dir_there_is_no_ls_table_content(tmp_path: Path):
    module = load_script()
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        json.dumps(
            {"word": "Haus", "lang_code": "de", "pos": "noun", "senses": [{"glosses": ["house"]}]}
        ),
        encoding="utf-8",
    )
    output = tmp_path / "dictionary.sqlite"
    module.derive(source, output, "fixture-v1")
    connection = sqlite3.connect(output)
    try:
        assert connection.execute("SELECT count(*) FROM ls_entries").fetchone() == (0,)
        assert connection.execute(
            "SELECT count(*) FROM metadata WHERE key = 'ls_pin'"
        ).fetchone() == (0,)
    finally:
        connection.close()


def test_ls_indexes_only_the_first_encoding_and_keeps_greek_origin_entries(tmp_path: Path):
    module = load_script()
    xml = """<TEI.2><text><body>
<entryFree id="n1" key="abacus" type="greek"><orth>abăcus</orth><sense id="n1.0" n="I" level="1"><hi rend="ital">a table</hi></sense></entryFree>
</body></text></TEI.2>"""
    source = tmp_path / "kaikki.jsonl"
    source.write_text(
        json.dumps(
            {"word": "Haus", "lang_code": "de", "pos": "noun", "senses": [{"glosses": ["h"]}]}
        ),
        encoding="utf-8",
    )
    ls_dir = tmp_path / "ls"
    ls_dir.mkdir()
    (ls_dir / "lat.ls.perseus-eng1.xml").write_text(xml, encoding="utf-8")
    (ls_dir / "lat.ls.perseus-eng2.xml").write_text(xml, encoding="utf-8")

    rows = module.collect_ls_entries(ls_dir)

    assert [(row[0], row[1]) for row in rows] == [("n1", "abacus")]


def test_ls_entry_level_citations_redirects_and_urn_authors_are_kept(tmp_path: Path):
    module = load_script()
    xml = """<TEI.2><text><body>
<entryFree id="n1" key="a2" type="main"><orth>a</orth>, v. a2 and
 <bibl n="urn:cts:latinLit:phi0474.phi001:1:2">Att. 1, 2</bibl>.</entryFree>
<entryFree id="n2" key="a2" type="main"><orth>a</orth>, v. <hi rend="ital">no</hi></entryFree>
</body></text></TEI.2>"""
    rows = {row[0]: row for row in ls_index(tmp_path, module, xml)}
    sense = json.loads(rows["n1"][3])[0]

    assert sense["id"] == "n1"
    assert sense["level"] == 0
    assert sense["citations"] == [{"author": "phi0474", "text": "Att. 1, 2"}]
    assert sense["crossrefs"] == [{"text": "a2"}]  # two entries share the key


def test_ls_definition_window_restarts_after_the_meaning_marker():
    module = load_script()
    sense = ElementTree.fromstring(  # noqa: S314
        '<sense id="n1.0" n="I" level="1"><hi rend="ital">first</hi> <bibl><author>Cic.</author> A</bibl>'
        ' :— <hi rend="ital">second</hi> <hi rend="ital">fin.</hi></sense>'
    )
    content = module.LsContent()
    module.ls_collect(sense, content)

    assert content.definitions == ["first", "second"]


# ---- Lewis & Short: entries that lost their text (#2793) --------------------

SYNTHETIC_LS_LOST_TEXT = """<TEI.2><text><body>
<entryFree id="n1" key="lego1" type="main"><orth>lēgo</orth>, <itype>āvi</itype>,
 <sense id="n1.0" n="I" level="1"><hi rend="ital">To send</hi>.</sense>
 <sense id="n1.1" n="1" level="3"> <orth>lēgātus</orth>, <itype>i</itype>, <gen>m.</gen> </sense>
 <sense id="n1.2" n="A" level="2"><hi rend="ital">An ambassador</hi>, <bibl><author>Cic.</author> A 1</bibl>.</sense>
 <sense id="n1.3" n="a" level="4"><hi rend="ital">a deputy</hi>.</sense>
 <sense id="n1.4" n="2" level="3"> <orth>lēgātum</orth>, <itype>i</itype>, <gen>n.</gen>, <hi rend="ital">a bequest</hi>.</sense>
</entryFree>
<entryFree id="n2" key="legatus" type="main"><orth>lēgātus</orth>, <itype>i</itype>, v. 1. lego
 <sense id="n2.0" n="I" level="1"><hi rend="ital">fin.</hi> 1.</sense></entryFree>
<entryFree id="n3" key="legatum" type="main"><orth>lēgātum</orth>, <itype>i</itype>, v. 1. lego
 <sense id="n3.0" n="I" level="1"><hi rend="ital">fin.</hi> 2.</sense></entryFree>
<entryFree id="n4" key="pueritia" type="main"><orth>pŭerĭtia</orth>, <sense id="n4.0" n="I" level="1"><hi rend="ital">boyhood</hi>.</sense></entryFree>
<entryFree id="n5" key="puritia" type="main"><orth>pūrĭtia</orth>, v. pueritia.</entryFree>
<entryFree id="n6" key="percello" type="main"><orth>percello</orth>, <sense id="n6.0" n="I" level="1"><hi rend="ital">to strike down</hi>.</sense></entryFree>
<entryFree id="n7" key="perculsus" type="main"><orth>perculsus</orth>, <itype>a, um</itype>, <mood>Part.</mood>, from percello.</entryFree>
<entryFree id="n8" key="prior" type="main"><orth>prior</orth>, <sense id="n8.0" n="I" level="1"><hi rend="ital">former</hi>.</sense></entryFree>
<entryFree id="n9" key="prius" type="main"><orth>prĭus</orth>, v. <itype>prior</itype>, <pos>adv.</pos></entryFree>
<entryFree id="n10" key="clueo" type="main"><orth>clueo</orth>, <sense id="n10.0" n="I" level="1"><hi rend="ital">to be called</hi>.</sense></entryFree>
<entryFree id="n11" key="cluo" type="main"><orth>clŭo</orth> = clueo, q. v.</entryFree>
<entryFree id="n12" key="foo" type="main"><orth>foo</orth>, v. the foll. art.</entryFree>
<entryFree id="n13" key="bar" type="main"><orth>bar</orth>, <sense id="n13.0" n="I" level="1"><hi rend="ital">a bar</hi>.</sense></entryFree>
<entryFree id="n14" key="loop1" type="main"><orth>loop</orth>, v. loop2.</entryFree>
<entryFree id="n15" key="loop2" type="main"><orth>loop</orth>, v. loop1.</entryFree>
<entryFree id="n16" key="turtur" type="main"><orth>turtur</orth>, <sense id="n16.0" n="I" level="1"><hi rend="ital">fem.</hi> x <bibl><author>Plin.</author> 30</bibl>, <hi rend="ital">a turtle-dove</hi>: <bibl><author>Varr.</author> R. 3</bibl>.</sense></entryFree>
<entryFree id="n17" key="Roma" type="main"><orth>Rōma</orth>, <itype>ae</itype>, <gen>f.</gen>
 <sense id="n17.0" n="I" level="1"><hi rend="ital">the city</hi>.</sense>
 <sense id="n17.1" n="A" level="2"> <orth>Rōmānus</orth>, <itype>a, um</itype>, <pos>adj.</pos>, <hi rend="ital">Roman</hi>.</sense>
 <sense id="n17.2" n="a" level="4"><hi rend="ital">the Romans</hi>.</sense>
 <sense id="n17.3" n="B" level="2"><hi rend="ital">Hence</hi>.</sense></entryFree>
<entryFree id="n18" key="Arma" type="main"><orth>arma</orth>, <sense id="n18.0" n="I" level="1"><hi rend="ital">arms</hi>; also
 <orth>Rōma</orth>, <itype>x</itype>, <hi rend="ital">dup</hi>.</sense></entryFree>
<entryFree id="n20" key="absonus" type="main"><orth>absonus</orth>, <sense id="n20.0" n="I" level="1"><hi rend="ital">discordant</hi>.</sense>
 <sense id="n20.1" n="II" level="1"><hi rend="ital">Adv.</hi> <hi rend="ital">out of tune</hi>.</sense></entryFree>
<entryFree id="n21" key="absone" type="main"><orth>absŏnē</orth>, v. absonus <sense id="n21.0" n="I" level="1"><hi rend="ital">fin.</hi></sense></entryFree>
<entryFree id="n22" key="Abdal" type="main"><orth>Abdal</orth>, <sense id="n22.0" n="I" level="1"><hi rend="ital">v.</hi> bar</sense></entryFree>
<entryFree id="n23" key="absolutorius" type="main"><orth>absolutorius</orth>, <sense id="n23.0" n="I" level="1"><hi rend="ital">acquitting</hi>.</sense>
 <sense id="n23.1" n="II" level="1"><hi rend="ital">Subst.</hi> <orth>absŏlūtōrĭum</orth>, <itype>ii</itype>, <gen>n.</gen>, <hi rend="ital">a means of deliverance</hi>.</sense></entryFree>
<entryFree id="n24" key="abante" type="gloss"><orth>ăbante</orth> <sense id="n24.0" n="I" level="1"><hi rend="ital">from before</hi>.</sense></entryFree>
<entryFree id="n25" key="legicrepa" type="gloss"><orth>lēgĭcrĕpa</orth>, <foreign lang="greek">x</foreign>, Gloss. Philox.</entryFree>
<entryFree id="n19" key="Comp" type="main"><orth>comp</orth>, <sense id="n19.0" n="I" level="1"> <orth>comp</orth>, <itype>a</itype>, <hi rend="ital">self</hi>.</sense></entryFree>
</body></text></TEI.2>"""


def lost_text_rows(tmp_path: Path) -> dict:
    rows = ls_index(tmp_path, load_script(), SYNTHETIC_LS_LOST_TEXT)
    return {row[0]: row for row in rows}


def glosses_of(row) -> list[str]:
    return [item for sense in json.loads(row[3]) for item in sense.get("glosses", [])]


def test_ls_redirect_inherits_the_text_of_the_entry_it_names(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    senses = json.loads(rows["n5"][3])
    assert glosses_of(rows["n5"]) == ["boyhood"]
    assert senses[0]["crossrefs"] == [
        {"text": "pueritia", "entry_id": "n4", "headword": "pueritia"}
    ]
    assert "citations" not in senses[1]


def test_ls_fin_pointer_copies_the_numbered_group_it_points_at(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    # "v. 1. lego fin. 1.": the span of the last sense numbered 1, written one
    # level above its bare heading, and not the bequest that follows it.
    assert glosses_of(rows["n2"]) == ["An ambassador", "a deputy"]
    assert glosses_of(rows["n3"]) == ["a bequest"]
    assert [sense["id"] for sense in json.loads(rows["n2"][3])] == ["n2", "n1.2", "n1.3"]


def test_ls_participle_label_itype_redirect_and_qv_name_their_entries(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    assert glosses_of(rows["n7"]) == ["to strike down"]
    assert glosses_of(rows["n9"]) == ["former"]
    assert glosses_of(rows["n11"]) == ["to be called"]


def test_ls_participle_source_reads_the_verb_after_a_conjunction():
    module = load_script()

    assert module.ls_participle_source(" and P. a., from 2. insero") == "2. insero"
    assert module.ls_participle_source(", from percello") == "percello"


def test_ls_the_foll_names_the_next_entry(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    assert glosses_of(rows["n12"]) == ["a bar"]


def test_ls_redirects_that_resolve_to_no_text_stay_as_written(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    assert glosses_of(rows["n14"]) == []
    assert glosses_of(rows["n15"]) == []
    assert json.loads(rows["n14"][3])[0]["crossrefs"][0]["entry_id"] == "n15"


def test_ls_bare_reference_prefers_the_exact_case_among_casefolded_homographs():
    module = load_script()
    entries = [
        {"id": "n1", "key": "Asper", "headword": "Asper", "senses": []},
        {"id": "n2", "key": "asper1", "headword": "asper", "senses": []},
        {"id": "n3", "key": "x", "headword": "x", "senses": [{"crossrefs": [{"text": "asper"}]}]},
    ]

    module.ls_resolve(entries)

    assert entries[2]["senses"][0]["crossrefs"] == [
        {"text": "asper", "entry_id": "n2", "headword": "asper"}
    ]


def test_ls_italic_after_the_first_citation_is_a_gloss_when_none_precedes_it(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    sense = json.loads(rows["n16"][3])[0]
    assert sense["glosses"] == ["a turtle-dove"]
    assert "definitions" not in sense


def test_ls_entry_written_inside_a_sense_becomes_its_own_entry(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    row = rows["n17.1"]
    assert (row[1], row[2], row[4]) == ("Romanus", "Rōmānus", 0)
    # Its own sense and the deeper sense under it, not the next sibling "B".
    assert [sense["id"] for sense in json.loads(row[3])] == ["n17.1", "n17.2"]
    assert glosses_of(row) == ["Roman", "the Romans"]
    # The parent still holds all of its own senses.
    assert len(json.loads(rows["n17"][3])) == 4


def test_ls_inner_headword_is_not_added_when_an_entry_with_text_has_it(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    assert "n18.0" not in rows  # "Rōma" is already the entry n17
    assert "n19.0" not in rows  # the entry's own headword repeated
    assert "n1.1" not in rows  # lēgātus already has its redirect entry n2, now with text


def test_ls_bare_fin_pointer_copies_only_the_last_top_level_section(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    assert glosses_of(rows["n21"]) == ["out of tune"]


def test_ls_italic_v_names_the_entry_after_it(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    assert json.loads(rows["n22"][3])[0]["crossrefs"] == [
        {"text": "bar", "entry_id": "n13", "headword": "bar"}
    ]
    assert glosses_of(rows["n22"]) == ["a bar"]


def test_ls_label_before_an_inner_headword_does_not_hide_it(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    assert rows["n23.1"][1] == "absolutorium"


def test_ls_pointer_edge_cases_leave_the_entry_as_written():
    module = load_script()
    target = [
        {"id": "t.0", "n": "I", "level": 1, "glosses": ["only"]},
        {"id": "t.1", "n": "A", "level": 2, "glosses": ["part"]},
    ]

    assert module.ls_pointed_senses(target, "9") == []  # no sense numbered 9
    assert [s["id"] for s in module.ls_pointed_senses(target, "")] == ["t.0", "t.1"]  # one section
    entries = [{"id": "a"}, {"id": "b"}, {"id": "c"}]
    assert module.ls_neighbour(entries, 2, "the foll") is None
    assert module.ls_neighbour(entries, 0, "the preced") is None
    assert module.ls_neighbour(entries, 1, "the preced") == {"id": "a"}
    assert module.ls_neighbour(entries, 1, "elsewhere") is None


@pytest.mark.parametrize(
    "sense",
    [
        "prose <orth>x</orth>, <pos>adj.</pos>",
        '<hi rend="ital">Subst.</hi> and prose <orth>x</orth>, <pos>adj.</pos>',
        '<hi rend="ital">Subst.</hi>',
        '<orth type="alt">x</orth>, <pos>adj.</pos>',
        "<orth>x</orth>, <hi>y</hi>",
        "<orth>x</orth>",
        "<orth>x</orth> and also <pos>adj.</pos>",
    ],
)
def test_ls_sense_that_does_not_open_with_a_headword_and_label_has_no_inner_entry(sense: str):
    module = load_script()
    element = ElementTree.fromstring(f'<sense id="n1.0">{sense}</sense>')  # noqa: S314

    assert module.ls_subentry_orth(element) == ""


def test_ls_glossary_word_is_kept_when_it_has_sense_text_and_left_out_when_it_has_none(
    tmp_path: Path,
):
    rows = lost_text_rows(tmp_path)

    assert glosses_of(rows["n24"]) == ["from before"]
    assert "n25" not in rows


def test_ls_the_original_text_entries_are_unchanged_by_the_lost_text_fixes(tmp_path: Path):
    rows = lost_text_rows(tmp_path)

    assert glosses_of(rows["n4"]) == ["boyhood"]
    assert json.loads(rows["n4"][3])[0].keys() >= {"id", "n", "level", "glosses"}


# ---- Lewis & Short: grammatical shorthand is not a definition (#2797) --------

SYNTHETIC_LS_SHORTHAND = """<TEI.2><text><body>
<entryFree id="n1" key="dico" type="main"><orth>dīco</orth>, <itype>xi</itype>,
 <sense id="n1.0" n="I" level="1"><hi rend="ital">praes</hi>.</sense>
 <sense id="n1.1" n="II" level="1"><hi rend="ital">gen. sing</hi>. <hi rend="ital">to say</hi>.</sense>
 <sense id="n1.2" n="III" level="1"><hi rend="ital">v. inch. n</hi>. <hi rend="ital">p. a. fin</hi>.</sense></entryFree>
<entryFree id="n2" key="pars" type="main"><orth>pars</orth>,
 <sense id="n2.0" n="I" level="1"><hi rend="ital">gen. sing</hi>.</sense>
 <sense id="n2.1" n="II" level="1"><hi rend="ital">a part</hi> <hi rend="ital">abl. sing</hi>.</sense></entryFree>
<entryFree id="n3" key="loco" type="main"><orth>loco</orth>,
 <sense id="n3.0" n="I" level="1"><hi rend="ital">v. dep. a</hi>. <tr>pass</tr> <tr>a place</tr>.</sense>
 <sense id="n3.1" n="II" level="1"><hi rend="ital">fut</hi>. <bibl><author>Cic.</author> A 1</bibl>.</sense></entryFree>
<entryFree id="n4" key="nomen" type="main"><orth>nōmen</orth>,
 <sense id="n4.0" n="I" level="1"><hi rend="ital">nom. sing. of a name</hi>.</sense>
 <sense id="n4.1" n="II" level="1"><hi rend="ital">a name</hi>.</sense></entryFree>
<entryFree id="n7" key="verbum" type="main"><orth>verbum</orth>,
 <sense id="n7.0" n="I" level="1"><hi rend="ital">a.</hi> <hi rend="ital">nom. propr.</hi></sense>
 <sense id="n7.1" n="II" level="1"><hi rend="ital">a. inch</hi></sense>
 <sense id="n7.2" n="III" level="1"><hi rend="ital">a part</hi>.</sense>
 <sense id="n7.3" n="A" level="2"> <orth>subverbum</orth>, <itype>i</itype>, <hi rend="ital">gen. sing</hi>.</sense></entryFree>
<entryFree id="n5" key="cuso" type="gloss"><orth>cūso</orth>,
 <sense id="n5.0" n="I" level="1"><hi rend="ital">v. freq.</hi> <bibl><author>Prisc.</author> p. 1</bibl>.</sense></entryFree>
<entryFree id="n6" key="legicrepa" type="gloss"><orth>lēgĭcrĕpa</orth>, Gloss. Philox.</entryFree>
</body></text></TEI.2>"""


def shorthand_senses(tmp_path: Path) -> dict:
    rows = ls_index(tmp_path, load_script(), SYNTHETIC_LS_SHORTHAND)
    return {row[0]: {sense["id"]: sense for sense in json.loads(row[3])} for row in rows}


def test_ls_shorthand_only_definitions_and_glosses_are_dropped(tmp_path: Path):
    senses = shorthand_senses(tmp_path)

    assert senses["n1"]["n1.0"]["glosses"] == []
    assert "definitions" not in senses["n1"]["n1.0"]
    assert senses["n1"]["n1.2"]["glosses"] == []
    assert senses["n2"]["n2.0"]["glosses"] == []
    # A <tr> is a translation, so a one-word meaning such as "pass" stays.
    assert senses["n3"]["n3.0"]["glosses"] == ["pass", "a place"]
    assert senses["n3"]["n3.1"]["glosses"] == []


def test_ls_mixed_shorthand_and_meaning_keeps_the_meaning(tmp_path: Path):
    senses = shorthand_senses(tmp_path)

    assert senses["n1"]["n1.1"]["definitions"] == ["to say"]
    assert senses["n2"]["n2.1"]["definitions"] == ["a part"]
    assert senses["n4"]["n4.0"]["definitions"] == ["nom. sing. of a name"]
    assert senses["n4"]["n4.1"]["definitions"] == ["a name"]


def test_ls_shorthand_filtering_keeps_every_entry_and_sense_id(tmp_path: Path):
    senses = shorthand_senses(tmp_path)

    assert {entry: list(items) for entry, items in senses.items()} == {
        "n1": ["n1.0", "n1.1", "n1.2"],
        "n2": ["n2.0", "n2.1"],
        "n3": ["n3.0", "n3.1"],
        "n4": ["n4.0", "n4.1"],
        "n5": ["n5.0"],
        "n7": ["n7.0", "n7.1", "n7.2", "n7.3"],
        "n7.3": ["n7.3"],
    }


def test_ls_shorthand_reads_active_with_its_stop_but_not_the_article(tmp_path: Path):
    senses = shorthand_senses(tmp_path)["n7"]

    assert senses["n7.0"]["glosses"] == []  # "a." (active) and "nom. propr."
    assert senses["n7.1"]["glosses"] == []  # "a. inch"
    assert senses["n7.2"]["definitions"] == ["a part"]


def test_ls_glossary_entry_left_with_only_shorthand_keeps_its_id_and_citations(tmp_path: Path):
    senses = shorthand_senses(tmp_path)

    assert senses["n5"]["n5.0"]["glosses"] == []
    assert senses["n5"]["n5.0"]["citations"][0]["author"] == "Prisc."
    assert "n6" not in senses  # a bare glossary line is still not an entry


@pytest.mark.parametrize(
    "text",
    [
        "praes",
        "gen. sing",
        "v. inch. n",
        "p. a. fin",
        "part. perf",
        "v. dep. a",
        "perf. subj",
        "fut",
    ],
)
def test_ls_is_fragment_recognises_the_dictionarys_own_abbreviations(text: str):
    assert load_script().ls_is_fragment(text)


@pytest.mark.parametrize("text", ["", "a part", "gen. sing. of a name", "to say", "plural"])
def test_ls_is_fragment_rejects_text_with_a_meaning(text: str):
    assert not load_script().ls_is_fragment(text)


# ---- Lewis & Short: meanings apart from phrase lists and fragments (#2799) ---

SYNTHETIC_LS_MEANINGS = """<TEI.2><text><body>
<entryFree id="n1" key="multus" type="main"><orth>multus</orth>,
 <sense id="n1.0" n="I" level="1"><hi rend="ital">much</hi>, <hi rend="ital">many</hi>.</sense>
 <sense id="n1.1" n="A" level="2">In gen.: <cit><quote lang="la">multi mortales,</quote> <bibl><author>Cic.</author> F 1</bibl></cit>.
  tam multis verbis scribere, <hi rend="ital">at such length</hi>, <hi rend="ital">many things</hi>,
  <bibl><author>id.</author> F 2</bibl>: <cit><quote lang="la">multae contentiones,</quote>
  <trans><tr>many great contests</tr>,</trans> <bibl><author>Cic.</author> P 2</bibl></cit>:
  <cit><quote lang="la">multa,</quote> <trans><tr>many things</tr>,</trans> <bibl><author>id.</author> F 3</bibl></cit>.</sense></entryFree>
<entryFree id="n2" key="quam" type="main"><orth>quam</orth>,
 <sense id="n2.0" n="I" level="1"><cit><quote lang="la">quamde pro quam,</quote> <bibl><author>Fest.</author> p. 261</bibl></cit>,
  <pos>adv.</pos> <etym>qui</etym>, <hi rend="ital">in what manner</hi>, <hi rend="ital">how</hi>:
  <cit><quote lang="la">quam nihil praetermittis!</quote> <bibl><author>Cic.</author> A 9</bibl></cit>;
  quam vellet, cunctaretur, <hi rend="ital">as far as he was able</hi>, <bibl><author>id.</author> D 1</bibl>:
  <cit><quote lang="la">quam multa,</quote> <trans><tr>how many</tr></trans> <bibl><author>id.</author> F 11</bibl></cit>:
  <cit><quote lang="la">quam paucis,</quote> <trans><tr>how few</tr></trans> <bibl><author>id.</author> F 12</bibl></cit>:
  <cit><quote lang="la">quam bene,</quote> <trans><tr>how well</tr></trans> <bibl><author>id.</author> F 13</bibl></cit>.</sense></entryFree>
<entryFree id="n3" key="tantus" type="main"><orth>tantus</orth>,
 <sense id="n3.0" n="I" level="1"><hi rend="ital">Of such size</hi> or <hi rend="ital">measure</hi>, <hi rend="ital">so great</hi>;
  usually with a foll. <hi rend="ital">quantus</hi>, <hi rend="ital">ut</hi>, <hi rend="ital">qui</hi>, or <hi rend="ital">absol.;</hi>
  rarely <hi rend="ital">quam.</hi></sense>
 <sense id="n3.1" n="1" level="3">With <hi rend="ital">quantus</hi>: <cit><quote lang="la">tantam, quanta nunc est,</quote>
  <bibl><author>Cic.</author> P 6</bibl></cit>.</sense>
 <sense id="n3.2" n="2" level="3"><hi rend="ital">rel. qui</hi>, <hi rend="ital">part., ut, ne</hi>.</sense></entryFree>
<entryFree id="n4" key="sum" type="main"><orth>sum</orth>,
 <sense id="n4.0" n="I" level="1"><hi rend="ital">(2d pers</hi>. <hi rend="ital">first pers</hi>. <hi rend="ital">to be</hi>.</sense>
 <sense id="n4.1" n="II" level="1"><hi rend="ital">to exist</hi> (<hi rend="ital">of a thing</hi>.</sense></entryFree>
<entryFree id="n5" key="do" type="main"><orth>do</orth>,
 <sense id="n5.0" n="I" level="1"><hi rend="ital">ex conject.—Inf</hi>. <hi rend="ital">obsol</hi>.
  <hi rend="ital">Perf. sync</hi>. <hi rend="ital">to give</hi>.</sense></entryFree>
<entryFree id="n7" key="caeco" type="main"><orth>caeco</orth>,
 <sense id="n7.0" n="I" level="1">With <cit><quote lang="la">oculos,</quote> <bibl><author>Cic.</author> A 2</bibl></cit>
  caecare, <hi rend="ital">to blind</hi>, <bibl><author>id.</author> A 3</bibl>.</sense></entryFree>
<entryFree id="n6" key="loco" type="gloss"><orth>loco</orth>,
 <sense id="n6.0" n="I" level="1"><cit><quote lang="la">in loco,</quote> <trans><tr>in place</tr></trans>
  <bibl><author>Cic.</author> A 1</bibl></cit>.</sense></entryFree>
</body></text></TEI.2>""".replace("\\u2014", "—")


def meaning_senses(tmp_path: Path) -> dict:
    rows = ls_index(tmp_path, load_script(), SYNTHETIC_LS_MEANINGS)
    return {row[0]: {sense["id"]: sense for sense in json.loads(row[3])} for row in rows}


def test_ls_phrase_translations_are_kept_apart_from_the_meanings(tmp_path: Path):
    multus = meaning_senses(tmp_path)["n1"]

    assert multus["n1.0"]["definitions"] == ["much", "many"]
    # Neither the Latin-led italics nor the <tr> in a quotation is a meaning.
    assert "definitions" not in multus["n1.1"]
    assert multus["n1.1"]["glosses"] == []
    assert multus["n1.1"]["phrases"] == [
        "many great contests",
        "many things",
        "at such length",
    ]


def test_ls_italics_after_the_first_citation_keep_the_meanings_and_not_the_phrases(
    tmp_path: Path,
):
    quam = meaning_senses(tmp_path)["n2"]["n2.0"]

    assert quam["glosses"] == ["in what manner", "how"]
    assert quam["phrases"] == ["how many", "how few", "how well", "as far as he was able"]


def test_ls_one_italic_after_latin_prose_in_a_sense_with_few_phrases_is_a_meaning(
    tmp_path: Path,
):
    caeco = meaning_senses(tmp_path)["n7"]["n7.0"]

    assert caeco["glosses"] == ["to blind"]
    assert "phrases" not in caeco


def test_ls_construction_words_are_not_definitions(tmp_path: Path):
    tantus = meaning_senses(tmp_path)["n3"]

    assert tantus["n3.0"]["definitions"] == ["Of such size", "measure", "so great"]
    assert "definitions" not in tantus["n3.1"]
    assert "definitions" not in tantus["n3.2"]


def test_ls_grammatical_fragments_are_not_definitions(tmp_path: Path):
    senses = meaning_senses(tmp_path)

    assert senses["n4"]["n4.0"]["definitions"] == ["to be"]
    assert senses["n4"]["n4.1"]["definitions"] == ["to exist", "of a thing"]
    assert senses["n5"]["n5.0"]["definitions"] == ["to give"]


def test_ls_meaning_split_keeps_every_entry_and_sense_id(tmp_path: Path):
    senses = meaning_senses(tmp_path)

    assert {entry: list(items) for entry, items in senses.items()} == {
        "n1": ["n1.0", "n1.1"],
        "n2": ["n2.0"],
        "n3": ["n3.0", "n3.1", "n3.2"],
        "n4": ["n4.0", "n4.1"],
        "n5": ["n5.0"],
        "n6": ["n6.0"],  # a glossary word whose only text is a phrase stays
        "n7": ["n7.0"],
    }


@pytest.mark.parametrize(
    "text",
    [
        "2d pers",
        "first pers",
        "Perf. sync",
        "obsol",
        "ex conject",
        "rel. qui",
        "part., ut, ne",
        "quot",
        "tot, quotiens",
    ],
)
def test_ls_is_fragment_reads_fragments_and_construction_words(text: str):
    assert load_script().ls_is_fragment(text)


@pytest.mark.parametrize("text", ["first", "second rate", "in", "a part", "to be present"])
def test_ls_is_fragment_keeps_english_words_that_resemble_notes(text: str):
    assert not load_script().ls_is_fragment(text)
