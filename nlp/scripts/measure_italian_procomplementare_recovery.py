#!/usr/bin/env python3
"""Generate precision evidence for Italian opaque procomplementare recovery.

Exit status:
- 0: the run completed and the report was written.
- 3: the Italian Stanza model is unavailable, so nothing was measured and no
  report was written. The committed report is left untouched. Callers that
  treat a missing model as acceptable must check for this status explicitly;
  any other non-zero status is a failure.
- 2: invalid arguments (argparse).

The measured books stay local; pass each with ``--input``. The measurement
itself lives in mouseion_nlp.italian_procomplementare_measurement.
"""

from __future__ import annotations

from pathlib import Path

from mouseion_nlp.italian_procomplementare_measurement import run
from mouseion_nlp.italian_recovery_cli import main

DEFAULT_OUTPUT = Path("doc/evidence/italian-procomplementare-recovery-precision.md")


if __name__ == "__main__":
    raise SystemExit(main(run, DEFAULT_OUTPUT))
