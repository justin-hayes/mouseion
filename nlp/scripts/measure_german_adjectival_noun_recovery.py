#!/usr/bin/env python3
"""Generate precision evidence for German Adjectival-noun collision recovery.

Exit status:
- 0: the run completed and the report was written.
- 3: the German Stanza model is unavailable, so nothing was measured and no
  report was written. The committed report is left untouched. Callers that
  treat a missing model as acceptable must check for this status explicitly;
  any other non-zero status is a failure.
- 2: invalid arguments (argparse).

The measurement itself lives in mouseion_nlp.adjectival_noun_measurement.
"""

from __future__ import annotations

import argparse
from pathlib import Path

from mouseion_nlp.adjectival_noun_measurement import run

DEFAULT_GUTENBERG = Path("nlp/testdata/ner/de_die_judenbuche_excerpt.txt")
DEFAULT_SENTENCES = Path("nlp/testdata/german_adjectival_noun_sentences.txt")
DEFAULT_EVIDENCE = Path("nlp/testdata/german_adjectival_noun_recovery.json")
DEFAULT_OUTPUT = Path("doc/evidence/german-adjectival-noun-recovery-precision.md")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--gutenberg", type=Path, default=DEFAULT_GUTENBERG)
    parser.add_argument("--sentences", type=Path, default=DEFAULT_SENTENCES)
    parser.add_argument("--evidence", type=Path, default=DEFAULT_EVIDENCE)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    args = parser.parse_args()
    return run(args.gutenberg, args.sentences, args.evidence, args.output)


if __name__ == "__main__":
    raise SystemExit(main())
