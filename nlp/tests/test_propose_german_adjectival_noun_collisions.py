from __future__ import annotations

import hashlib
import importlib.util
import json
import sys
from pathlib import Path


def load_script():
    path = Path(__file__).parents[1] / "scripts" / "propose_german_adjectival_noun_collisions.py"
    spec = importlib.util.spec_from_file_location("propose_german_adjectival_noun_collisions", path)
    assert spec
    assert spec.loader
    module = importlib.util.module_from_spec(spec)
    # Register before exec: dataclasses and the sibling import resolve through
    # sys.modules[__name__].
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


def adjective(word: str) -> dict:
    """A German adjective entry trimmed from the real Kaikki dump."""
    return {"word": word, "lang_code": "de", "pos": "adj"}


def german_noun(word: str, senses: list[dict], forms: list[dict] | None = None) -> dict:
    """A German noun entry trimmed from the real Kaikki dump."""
    return {
        "word": word,
        "lang_code": "de",
        "pos": "noun",
        "senses": senses,
        "forms": forms or [],
    }


def ordinary_sense(gender: str) -> dict:
    return {"glosses": ["a meaning"], "tags": [gender, "strong"]}


def adjectival_sense(gender: str) -> dict:
    return {"glosses": ["an Adjectival noun"], "tags": ["adjectival", gender]}


def declension(form: str, *tags: str) -> dict:
    return {"form": form, "source": "declension", "tags": list(tags)}


RECH_FORMS = [
    declension("Reich", "nominative", "singular"),
    declension("Reiche", "definite", "nominative", "plural"),
    declension("Reiches", "genitive", "singular"),
    declension("Reichs", "genitive", "singular"),
    declension("Reiche", "definite", "genitive", "plural"),
    declension("Reich", "dative", "singular"),
    declension("Reiche", "dative", "singular"),
    declension("Reichen", "definite", "dative", "plural"),
    declension("Reich", "accusative", "singular"),
    declension("Reiche", "definite", "accusative", "plural"),
]

ARM_FORMS = [
    declension("Arm", "nominative", "singular"),
    declension("Arme", "definite", "nominative", "plural"),
    declension("Armes", "genitive", "singular"),
    declension("Arms", "genitive", "singular"),
    declension("Arme", "definite", "genitive", "plural"),
    declension("Arm", "dative", "singular"),
    declension("Arme", "dative", "singular"),
    declension("Armen", "definite", "dative", "plural"),
    declension("Arm", "accusative", "singular"),
    declension("Arme", "definite", "accusative", "plural"),
]


def write_dump(tmp_path: Path, items: list[dict]) -> Path:
    path = tmp_path / "kaikki.jsonl"
    path.write_text(
        "\n".join(json.dumps(item, ensure_ascii=False) for item in items), encoding="utf-8"
    )
    return path


def test_proposes_reich_and_arm_with_their_gender_and_declension_forms(tmp_path: Path):
    module = load_script()
    source = write_dump(
        tmp_path,
        [
            adjective("reich"),
            adjective("arm"),
            german_noun("Reich", [ordinary_sense("neuter")], RECH_FORMS),
            german_noun("Reicher", [adjectival_sense("masculine")]),
            german_noun("Arm", [ordinary_sense("masculine")], ARM_FORMS),
            german_noun("Armer", [adjectival_sense("masculine")]),
        ],
    )

    proposal = module.propose(source)

    assert proposal["candidates"] == [
        {
            "lemma": "arm",
            "gender": "Masc",
            "adjectival_lemma": "arme",
            "forms": [
                {"form": "Arm", "case": "nominative", "number": "singular"},
                {"form": "Arme", "case": "nominative", "number": "plural"},
                {"form": "Armes", "case": "genitive", "number": "singular"},
                {"form": "Arms", "case": "genitive", "number": "singular"},
                {"form": "Arme", "case": "genitive", "number": "plural"},
                {"form": "Arm", "case": "dative", "number": "singular"},
                {"form": "Arme", "case": "dative", "number": "singular"},
                {"form": "Armen", "case": "dative", "number": "plural"},
                {"form": "Arm", "case": "accusative", "number": "singular"},
                {"form": "Arme", "case": "accusative", "number": "plural"},
            ],
        },
        {
            "lemma": "reich",
            "gender": "Neut",
            "adjectival_lemma": "reiche",
            "forms": [
                {"form": "Reich", "case": "nominative", "number": "singular"},
                {"form": "Reiche", "case": "nominative", "number": "plural"},
                {"form": "Reiches", "case": "genitive", "number": "singular"},
                {"form": "Reichs", "case": "genitive", "number": "singular"},
                {"form": "Reiche", "case": "genitive", "number": "plural"},
                {"form": "Reich", "case": "dative", "number": "singular"},
                {"form": "Reiche", "case": "dative", "number": "singular"},
                {"form": "Reichen", "case": "dative", "number": "plural"},
                {"form": "Reich", "case": "accusative", "number": "singular"},
                {"form": "Reiche", "case": "accusative", "number": "plural"},
            ],
        },
    ]


def test_proposes_nothing_for_weise_gut_an_adjectival_noun_or_a_non_adjective(
    tmp_path: Path,
):
    module = load_script()
    source = write_dump(
        tmp_path,
        [
            adjective("weise"),
            adjective("gut"),
            adjective("reich"),
            # die Weise "way" shares its lemma with the weak form of der Weise
            # "sage", so the table cannot tell them apart.
            german_noun("Weise", [ordinary_sense("feminine")]),
            german_noun("Weiser", [adjectival_sense("masculine")]),
            # This fixture models the no-masculine-entry rule: a feminine
            # Adjectival noun and a neuter ordinary noun propose nothing. The
            # real dump does have a masculine Guter, so the actual gut row was
            # held back for lack of precision evidence, not for this rule.
            german_noun("Gut", [ordinary_sense("neuter")]),
            # An entry already tagged adjectival is not a colliding ordinary
            # noun. It shares reich's adjective and has a masculine -er link,
            # so only the tag keeps it out of the proposal.
            german_noun("Reich", [adjectival_sense("neuter")]),
            german_noun("Reicher", [adjectival_sense("masculine")]),
            # An ordinary noun whose lemma is not an adjective.
            german_noun("Krieg", [ordinary_sense("masculine")]),
        ],
    )

    proposal = module.propose(source)

    assert proposal["candidates"] == []


def test_ignores_entries_and_forms_the_rule_cannot_read(tmp_path: Path):
    module = load_script()
    source = write_dump(
        tmp_path,
        [
            # Not German, so not part of the rule.
            {"word": "Reich", "lang_code": "en", "pos": "noun"},
            # Malformed headwords are skipped rather than normalized.
            {"word": 42, "lang_code": "de", "pos": "noun"},
            {"word": "", "lang_code": "de", "pos": "noun"},
            adjective("reich"),
            # A masculine -er noun not tagged adjectival supplies no link.
            german_noun("Bäcker", [ordinary_sense("masculine")]),
            german_noun("Reicher", [adjectival_sense("masculine")]),
            # Only declension rows naming one case and one number are read.
            german_noun(
                "Reich",
                [ordinary_sense("neuter")],
                [
                    "not-a-form",
                    {"form": "Reich", "tags": ["nominative", "singular"]},
                    declension("", "nominative", "singular"),
                    declension("-", "nominative", "singular"),
                    declension("Reich", "nominative"),
                    declension("Reich", "nominative", "singular"),
                    declension("Reich", "nominative", "singular"),
                ],
            ),
            # A second entry for the same lemma repeats a form the row drops.
            german_noun(
                "Reich",
                [ordinary_sense("neuter")],
                [declension("Reich", "nominative", "singular")],
            ),
        ],
    )

    proposal = module.propose(source)

    assert proposal["candidates"] == [
        {
            "lemma": "reich",
            "gender": "Neut",
            "adjectival_lemma": "reiche",
            "forms": [{"form": "Reich", "case": "nominative", "number": "singular"}],
        }
    ]


def test_main_writes_the_proposal_file_for_review(tmp_path: Path):
    module = load_script()
    source = write_dump(
        tmp_path,
        [
            adjective("reich"),
            german_noun("Reich", [ordinary_sense("neuter")], RECH_FORMS),
            german_noun("Reicher", [adjectival_sense("masculine")]),
        ],
    )
    output = tmp_path / "proposal.json"

    status = module.main(["--input", str(source), "--output", str(output)])

    assert status == 0
    proposal = json.loads(output.read_text(encoding="utf-8"))
    assert proposal["version"] == 1
    assert proposal["source_sha256"] == hashlib.sha256(source.read_bytes()).hexdigest()
    assert [row["lemma"] for row in proposal["candidates"]] == ["reich"]
    assert proposal["candidates"][0]["adjectival_lemma"] == "reiche"
