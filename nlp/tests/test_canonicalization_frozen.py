"""Frozen canonical output for every registered canonicalization profile version."""

from __future__ import annotations

import json
from pathlib import Path

from mouseion_nlp.producer import canonical_lemma

FIXTURE = Path(__file__).parent.parent / "testdata" / "canonicalization_frozen.jsonl"


def _frozen_rows() -> list[dict[str, str]]:
    text = FIXTURE.read_text(encoding="utf-8")
    return [json.loads(line) for line in text.splitlines() if line.strip()]


def test_canonical_lemma_matches_every_frozen_profile_version() -> None:
    """Every stored analysis keeps the canonical lemma its profile version produced."""
    rows = _frozen_rows()
    assert rows, "the frozen canonicalization fixture must not be empty"
    mismatches = []
    for row in rows:
        got = canonical_lemma(row["language"], row["raw"], version=row["version"])
        if got != row["canonical"]:
            mismatches.append(
                f"{row['language']}/{row['version']} raw {row['raw']!r}: "
                f"canonical {got!r}, want {row['canonical']!r}"
            )
    assert not mismatches, "frozen canonical output changed:\n" + "\n".join(mismatches[:20])
