#!/usr/bin/env python3
"""Generate the Named-entity recognition probe report.

Exit status:
- 0: every model was measured and the report was written.
- 3: at least one Stanza model is unavailable, so nothing was measured and no
  report was written. The committed report is left untouched. Callers that
  treat a missing model as acceptable must check for this status explicitly;
  any other non-zero status is a failure.
- 2: invalid arguments (argparse).

Pass ``--download`` to fetch the three pinned NER packages into ``--model-dir``
first; without it the models must already be provisioned there.
"""

from __future__ import annotations

from mouseion_nlp.ner_measurement import main

if __name__ == "__main__":
    raise SystemExit(main())
