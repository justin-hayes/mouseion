"""Tagging-input normalisation and the accent-restoration artifact (ADR 0188 §6)."""

from __future__ import annotations

import json
import unicodedata
from pathlib import Path

import pytest

from mouseion_nlp.greek_normalization import (
    GREEK_ACCENT_RESTORATION_VERSION,
    greek_accent_restorations,
    has_polytonic,
    is_all_caps_greek_word,
    load_greek_accent_restoration,
    monotonic_greek,
    normalize_tagging_input,
)


def write_artifact(tmp_path: Path, document: dict) -> Path:
    path = tmp_path / "greek_accent_restoration.json"
    path.write_text(json.dumps(document, ensure_ascii=False), encoding="utf-8")
    return path


def valid_artifact(**restorations: str) -> dict:
    return {
        "version": GREEK_ACCENT_RESTORATION_VERSION,
        "restorations": restorations,
    }


def test_polytonic_folds_to_monotonic_code_point_for_code_point() -> None:
    source = "Ἡ μητέρα ἔφτιαξε ψωμὶ καὶ τὸ στὰ παιδιὰ τῆς γειτονιᾶς."

    normalized = normalize_tagging_input(source, {})

    assert normalized == "Η μητέρα έφτιαξε ψωμί καί τό στά παιδιά τής γειτονιάς."
    assert len(normalized) == len(source)


def test_a_polytonic_word_takes_the_dictionary_spelling_when_it_has_one() -> None:
    restorations = {"και": "και", "το": "το", "στα": "στα", "ψωμι": "ψωμί"}

    normalized = normalize_tagging_input("ψωμὶ καὶ τὸ στὰ", restorations)

    assert normalized == "ψωμί και το στα"


def test_monotonic_text_keeps_monotonic_value_unchanged() -> None:
    source = "Ο νέος νόμος ισχύει."

    assert monotonic_greek(source) == source


def test_all_caps_run_restores_only_a_unique_accent() -> None:
    restorations = {
        "ειναι": "είναι",
        "βρισκεται": "βρίσκεται",
        "ελλαδα": "ελλάδα",
        "ποτε": "ποτέ",
    }

    normalized = normalize_tagging_input("Η ΕΛΛΑΔΑ ΕΙΝΑΙ ΒΡΙΣΚΕΤΑΙ.", restorations)

    assert normalized == "Η ελλάδα είναι βρίσκεται."
    # Α key absent from the artifact is lowercased without a guessed accent.
    assert normalize_tagging_input("ΠΟΤΕ", {}) == "Ποτε"


def test_ambiguous_all_caps_word_is_never_accented() -> None:
    restorations = {"ειναι": "είναι"}

    assert normalize_tagging_input("ΠΟΥ ΠΟΤΕ ΚΑΝΕΙΣ", restorations) == "Που ποτε κανεις"


def test_an_ordinary_capitalised_sentence_start_is_untouched() -> None:
    source = "Ο Νίκος διαβάζει ιστορίες."

    assert normalize_tagging_input(source, {"ο": "ό"}) == source


def test_a_sentence_start_keeps_its_capital_so_the_tokenizer_does_not_merge() -> None:
    assert normalize_tagging_input("ΕΙΝΑΙ. ΚΑΝΕΙΣ", {"ειναι": "είναι"}) == "Είναι. Κανεις"


def test_a_sentence_start_after_an_opening_quote_keeps_its_capital() -> None:
    assert normalize_tagging_input("«ΚΑΝΕΙΣ»", {}) == "«Κανεις»"


def test_an_all_caps_acronym_inside_mixed_case_prose_stays_as_printed() -> None:
    source = "Η ΗΠΑ και το ΝΑΤΟ συζητούν."

    assert normalize_tagging_input(source, {}) == source


def test_a_run_of_all_caps_words_is_one_heading() -> None:
    assert normalize_tagging_input("ΗΠΑ ΝΑΤΟ", {}) == "Ηπα νατο"


def test_a_single_all_caps_word_after_a_newline_is_a_heading() -> None:
    assert normalize_tagging_input("κείμενο\nΒΕΡΘΕΡΟΣ", {}) == "κείμενο\nΒερθερος"


def test_a_mapping_that_would_shift_an_offset_is_ignored() -> None:
    assert normalize_tagging_input("καὶ", {"και": "καιι"}) == "καί"


def test_a_dictionary_accent_does_not_override_the_mechanical_fold() -> None:
    # Polytonic grave and perispomeni become acute; only an atonic dictionary
    # spelling overrides the mechanical fold.
    assert normalize_tagging_input("ψωμὶ", {"ψωμι": "ψώμι"}) == "ψωμί"


def test_a_title_case_polytonic_word_keeps_its_capital() -> None:
    assert normalize_tagging_input("Τὸ μοίρασε", {"το": "το"}) == "Το μοίρασε"


def test_a_polytonic_dictionary_word_restores_its_final_sigma() -> None:
    assert normalize_tagging_input("γειτονιᾶς", {"γειτονιασ": "γειτονιάσ"}) == "γειτονιάς"


def test_a_single_letter_uppercase_word_is_not_an_all_caps_run() -> None:
    assert normalize_tagging_input("Η", {"η": "ή"}) == "Η"


def test_restoration_uses_a_final_sigma_at_the_end_of_a_word() -> None:
    restorations = {"γειτονιασ": "γειτονιάσ"}

    assert normalize_tagging_input("ΓΕΙΤΟΝΙΑΣ.", restorations) == "Γειτονιάς."


def test_restoration_preserves_every_code_point_offset() -> None:
    source = "ΑΘΗΝΑ: ΠΟΤΕ ΘΑ ΑΝΟΙΞΕΙ ΤΟ ΝΕΟ ΜΟΥΣΕΙΟ; ΚΑΝΕΙΣ ΔΕΝ ΞΕΡΕΙ ΠΟΥ ΘΑ ΒΡΙΣΚΕΤΑΙ."
    restorations = {"ανοιξει": "ανοίξει", "βρισκεται": "βρίσκεται"}
    normalized = normalize_tagging_input(source, restorations)

    assert len(normalized) == len(source)
    for index, character in enumerate(source):
        assert (character.isupper() or normalized[index] == character) or character == "Σ"


def test_a_decomposed_text_whose_nfc_shifts_offsets_is_left_alone() -> None:
    source = "ψωμι\u0301"

    assert normalize_tagging_input(source, {}) == source


def test_a_decomposed_grave_folds_to_the_combining_acute() -> None:
    source = "ψωμι\u0300 και\u0300"
    normalized = normalize_tagging_input(source, {})

    assert normalized == "ψωμι\u0301 και\u0301"
    assert len(normalized) == len(source)
    assert monotonic_greek(source) == normalized


def test_a_decomposed_perispomeni_folds_to_the_combining_acute() -> None:
    source = "τη\u0342ς"
    normalized = normalize_tagging_input(source, {})

    assert normalized == "τη\u0301ς"
    assert len(normalized) == len(source)
    assert monotonic_greek(source) == normalized


def test_a_decomposed_acute_and_breathing_are_unchanged() -> None:
    source = "α\u0313\u0301"  # a decomposed smooth breathing and acute

    assert normalize_tagging_input(source, {}) == source


def test_normalisation_leaves_mixed_case_words_alone() -> None:
    source = "Ελλάδα Αθήνα iPhone"

    assert normalize_tagging_input(source, {"ελλαδα": "ελλάδα"}) == source


def test_every_uppercase_greek_letter_lowercases_to_one_code_point() -> None:
    for code_point in [*range(0x0391, 0x03AA), *range(0x0386, 0x0390), 0x03AA, 0x03AB]:
        character = chr(code_point)
        assert len(character.lower()) == 1, character


def test_polytonic_uppercase_letter_maps_to_one_monotonic_character() -> None:
    assert monotonic_greek("ἈΘΗΝΑ") == "ΑΘΗΝΑ"


def test_all_caps_and_polytonic_classification_uses_whole_words() -> None:
    assert is_all_caps_greek_word("ΕΛΛΑΔΑ")
    assert not is_all_caps_greek_word("Ελλάδα")
    assert not is_all_caps_greek_word("Η")
    assert not is_all_caps_greek_word("ΕΛΛΑΔΑς")
    assert has_polytonic("ψωμὶ")
    assert not has_polytonic("ψωμί")


def test_loader_reads_and_validates_the_committed_artifact() -> None:
    restorations = greek_accent_restorations()

    assert restorations["ειναι"] == "είναι"
    assert restorations["βρισκεται"] == "βρίσκεται"
    assert restorations["και"] == "και"
    assert "ποτε" not in restorations
    assert "που" not in restorations
    assert "αθηνα" not in restorations


def test_loader_rejects_an_unknown_version(tmp_path: Path) -> None:
    path = write_artifact(
        tmp_path,
        {"version": "greek-accent-restoration/0", "restorations": {"ειναι": "είναι"}},
    )

    with pytest.raises(ValueError, match="unknown version"):
        load_greek_accent_restoration(path)


def test_loader_rejects_an_empty_mapping(tmp_path: Path) -> None:
    path = write_artifact(tmp_path, valid_artifact())

    with pytest.raises(ValueError, match="no restorations"):
        load_greek_accent_restoration(path)


@pytest.mark.parametrize(
    ("key", "value"),
    [
        ("ΕΙΝΑΙ", "είναι"),  # not case-folded
        ("ειναι", "Είναι"),  # not case-folded
        ("ειναι ", "είναι"),  # whitespace
        ("ειναι", "ειμαι"),  # the value does not fold back to the key
        ("ει ναι", "εί ναι"),  # a multiword key
        ("ει1", "εί1"),  # not a word
    ],
)
def test_loader_rejects_a_malformed_record(tmp_path: Path, key: str, value: str) -> None:
    path = write_artifact(
        tmp_path, {"version": GREEK_ACCENT_RESTORATION_VERSION, "restorations": {key: value}}
    )

    with pytest.raises(ValueError, match="malformed Greek accent restoration"):
        load_greek_accent_restoration(path)


def test_loader_accepts_a_dictionary_style_mapping(tmp_path: Path) -> None:
    path = write_artifact(tmp_path, valid_artifact(ειναι="είναι", γειτονιασ="γειτονιάσ"))

    assert load_greek_accent_restoration(path) == {
        "ειναι": "είναι",
        "γειτονιασ": "γειτονιάσ",
    }


def test_committed_artifact_is_lowercase_and_nfc() -> None:
    for key, value in greek_accent_restorations().items():
        assert key == unicodedata.normalize("NFC", key).casefold(), key
        assert value == unicodedata.normalize("NFC", value).casefold(), value
