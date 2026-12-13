"""Shared command-line entry point for the Italian recovery measurements."""

from __future__ import annotations

import argparse
from collections.abc import Callable, Sequence
from pathlib import Path


def main(
    run: Callable[[Sequence[Path], Path], int],
    default_output: Path,
) -> int:
    """Parse one or more local input files and run the measurement.

    The measured books stay local; pass each with ``--input``. Exit statuses
    belong to the measurement module the entry point uses (0 written, 3 model
    unavailable, 2 invalid arguments).
    """
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--input",
        type=Path,
        action="append",
        required=True,
        help="local Italian prose file to measure (never committed); repeat for several texts",
    )
    parser.add_argument("--output", type=Path, default=default_output)
    args = parser.parse_args()
    return run(args.input, args.output)
