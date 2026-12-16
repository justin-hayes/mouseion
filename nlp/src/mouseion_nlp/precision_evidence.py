"""Shared rules for when a precision evidence report may claim a percentage.

A recovery report's reviewed sample supports a precision figure only when it
contains at least ``MIN_REVIEWED_REWRITES`` reviewed rewrites and every lemma
on the rule's closed list has at least one reviewed rewrite. Otherwise the
report states ``insufficient sample`` with the count or lemmas that fell short.
"""

from __future__ import annotations

from collections.abc import Iterable
from dataclasses import dataclass

MIN_REVIEWED_REWRITES = 15
INSUFFICIENT_SAMPLE = "insufficient sample"


@dataclass(frozen=True)
class PrecisionSample:
    """The reviewed sample a report may turn into a precision percentage."""

    reviewed_rewrites: int
    false_positives: int
    listed_lemmas: tuple[str, ...] = ()
    reviewed_lemmas: tuple[str, ...] = ()
    minimum: int = MIN_REVIEWED_REWRITES

    @property
    def has_enough_rewrites(self) -> bool:
        """Report whether the reviewed sample reaches the minimum size."""
        return self.reviewed_rewrites >= self.minimum

    @property
    def uncovered_lemmas(self) -> tuple[str, ...]:
        """Return the closed-list lemmas with no reviewed rewrite."""
        covered = set(self.reviewed_lemmas)
        return tuple(lemma for lemma in self.listed_lemmas if lemma not in covered)

    @property
    def sufficient(self) -> bool:
        """Report whether the sample supports a precision percentage."""
        return self.has_enough_rewrites and not self.uncovered_lemmas

    @property
    def percent(self) -> float | None:
        """Return the precision percentage, or None when the sample is thin."""
        if not self.sufficient or not self.reviewed_rewrites:
            return None
        return 100 * (self.reviewed_rewrites - self.false_positives) / self.reviewed_rewrites

    @property
    def shortfall(self) -> str:
        """Describe the count and uncovered lemmas that fall short."""
        reasons: list[str] = []
        if not self.has_enough_rewrites:
            reasons.append(f"{self.reviewed_rewrites} of {self.minimum} reviewed rewrites")
        if self.uncovered_lemmas:
            names = ", ".join(f"`{lemma}`" for lemma in self.uncovered_lemmas)
            reasons.append(
                f"{len(self.uncovered_lemmas)} of {len(self.listed_lemmas)} listed lemmas "
                f"have no reviewed rewrite: {names}"
            )
        return "; ".join(reasons)

    def cell(self) -> str:
        """Return the report table cell: a percentage or the insufficient sample."""
        if not self.sufficient:
            return f"{INSUFFICIENT_SAMPLE} ({self.shortfall})"
        percent = self.percent
        return f"{percent:.1f}%"


def assess_precision(
    reviewed_rewrites: int,
    false_positives: int,
    *,
    listed_lemmas: Iterable[str] = (),
    reviewed_lemmas: Iterable[str] = (),
    minimum: int = MIN_REVIEWED_REWRITES,
) -> PrecisionSample:
    """Assess whether a reviewed sample supports a precision percentage."""
    return PrecisionSample(
        reviewed_rewrites=reviewed_rewrites,
        false_positives=false_positives,
        listed_lemmas=tuple(sorted(set(listed_lemmas))),
        reviewed_lemmas=tuple(sorted(set(reviewed_lemmas))),
        minimum=minimum,
    )
