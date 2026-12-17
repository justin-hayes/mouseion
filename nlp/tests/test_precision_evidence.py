"""Shared gate for recovery precision evidence reports."""

from __future__ import annotations

from mouseion_nlp.precision_evidence import (
    MIN_REVIEWED_REWRITES,
    assess_precision,
    precision_policy_lines,
)


def test_a_sample_below_the_minimum_claims_no_percentage() -> None:
    sample = assess_precision(MIN_REVIEWED_REWRITES - 1, 0)

    assert sample.sufficient is False
    assert sample.percent is None
    assert sample.cell() == ("insufficient sample (14 of 15 reviewed rewrites)")
    assert "%" not in sample.cell()


def test_a_listed_lemma_without_a_reviewed_rewrite_claims_no_percentage() -> None:
    sample = assess_precision(
        20,
        1,
        listed_lemmas=("farcela", "starci", "volerci"),
        reviewed_lemmas=("starci", "volerci"),
    )

    assert sample.sufficient is False
    assert sample.percent is None
    cell = sample.cell()
    assert cell == (
        "insufficient sample (1 of 3 listed lemmas have no reviewed rewrite: `farcela`)"
    )
    assert "%" not in cell


def test_both_shortfalls_are_named_in_the_insufficient_sample() -> None:
    sample = assess_precision(
        2,
        0,
        listed_lemmas=("farcela", "starci"),
        reviewed_lemmas=("starci",),
    )

    cell = sample.cell()

    assert "2 of 15 reviewed rewrites" in cell
    assert "1 of 2 listed lemmas have no reviewed rewrite: `farcela`" in cell
    assert "%" not in cell


def test_a_covering_sample_at_the_minimum_claims_precision() -> None:
    sample = assess_precision(
        MIN_REVIEWED_REWRITES,
        1,
        listed_lemmas=("farcela", "starci"),
        reviewed_lemmas=("farcela", "starci"),
    )

    assert sample.sufficient is True
    assert sample.cell() == "93.3%"


def test_an_unreviewed_input_also_refuses_a_percentage() -> None:
    sample = assess_precision(0, 0, listed_lemmas=("farcela",))

    cell = sample.unreviewed_cell("this input is not the reviewed corpus")

    assert cell == (
        "insufficient sample (0 of 15 reviewed rewrites; 1 of 1 listed lemmas "
        "have no reviewed rewrite: `farcela`; this input is not the reviewed corpus)"
    )
    assert "%" not in cell


def test_the_policy_prose_states_the_minimum_and_closed_list_rule() -> None:
    plain = " ".join(precision_policy_lines())
    listed = " ".join(precision_policy_lines(listed_lemmas=True))

    assert f"at least {MIN_REVIEWED_REWRITES} rewrites are reviewed" in plain
    assert f"at least {MIN_REVIEWED_REWRITES} rewrites are reviewed" in listed
    assert "every lemma on the rule's closed list has a reviewed rewrite" in listed
