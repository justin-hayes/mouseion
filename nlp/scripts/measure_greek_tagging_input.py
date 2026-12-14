#!/usr/bin/env python3
"""Generate precision evidence for Greek tagging-input normalisation.

Exit status:
- 0: the run completed and the report was written.
- 3: the Greek Stanza model is unavailable, so nothing was measured and no
  report was written. The committed report is left untouched. Callers that
  treat a missing model as acceptable must check for this status explicitly;
  any other non-zero status is a failure.
- 2: invalid arguments (argparse).

The measured novel stays local; pass it with ``--input``. The committed golden
corpus's all-caps and polytonic records are measured beside it. The measurement
itself lives in mouseion_nlp.greek_tagging_input_measurement.
"""

from __future__ import annotations

import argparse
from pathlib import Path

from mouseion_nlp.greek_tagging_input_measurement import run

DEFAULT_CORPUS = Path("nlp/tests/testdata/greek_golden_corpus.json")
DEFAULT_OUTPUT = Path("doc/evidence/greek-tagging-input-normalisation.md")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--input",
        type=Path,
        required=True,
        help="local Modern Greek prose file to measure (never committed)",
    )
    parser.add_argument("--corpus", type=Path, default=DEFAULT_CORPUS)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    args = parser.parse_args()
    return run(args.input, args.corpus, args.output)


if __name__ == "__main__":
    raise SystemExit(main())
