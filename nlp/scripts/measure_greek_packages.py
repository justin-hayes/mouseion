#!/usr/bin/env python3
"""Generate the Modern Greek POS and lemma package measurement report.

Exit status:
- 0: the run completed and the report was written.
- 3: a Greek package checkpoint is unavailable, so nothing was measured and no
  report was written. The committed report is left untouched. Callers that
  treat a missing model as acceptable must check for this status explicitly;
  any other non-zero status is a failure.
- 2: invalid arguments (argparse).

The measurement itself lives in mouseion_nlp.greek_package_measurement.
"""

from __future__ import annotations

import argparse
from pathlib import Path

from mouseion_nlp.greek_package_measurement import DEFAULT_CORPUS, DEFAULT_OUTPUT, run


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--corpus", type=Path, default=DEFAULT_CORPUS)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    args = parser.parse_args()
    return run(args.corpus, args.output)


if __name__ == "__main__":
    raise SystemExit(main())
