#!/usr/bin/env python3
"""Generate the Study frequency tables from the pinned wordfreq release.

The tables are committed under internal/domain/studyfrequency and embedded in
the server (ADR 0160 decision 7). wordfreq's data does not change, so the tables
never need refreshing; the pinned version and this script are the source of
truth. Run `make study-frequency-tables`, and `make verify-study-frequency-tables`
to reproduce the committed bytes.

Each table maps a case-folded surface form to its Zipf frequency, one
`form<TAB>zipf` line per form, sorted by form. Modern Greek uses wordfreq's
small list; the other covered languages use its large list.

Forms below Zipf 2.0 are omitted to keep the tables small. Such a form carries
less than a tenth of the Zipf 3.0 floor (100 of 1,000 per billion). An identity
can therefore differ from the full-data answer only when about ten or more of
its rare forms sum across the floor, and then the omission cuts the word rather
than admitting it.
"""

import argparse
import importlib.metadata
import math
import pathlib
import sys

PINNED_WORDFREQ = "3.1.1"
LANGUAGES = {"de": "large", "it": "large", "fr": "large", "el": "small"}
# Forms below this Zipf score are omitted. The floor is Zipf 3.0; 10^2 is a
# tenth of 10^3, so roughly ten omitted forms are needed to move a sum across.
CUTOFF = 2.0
OUTPUT_DIR = (
    pathlib.Path(__file__).resolve().parent.parent
    / "internal"
    / "domain"
    / "studyfrequency"
)


def fold(form: str) -> str:
    """The one case fold the domain uses: trimmed, lowercased, sigma folded."""
    return form.strip().lower().replace("ς", "σ")


def zipf_frequency(freq: float) -> float:
    """A wordfreq probability as a Zipf score, per billion words."""
    return math.log10(freq * 1e9)


def table_bytes(language: str, wordlist: str) -> bytes:
    import wordfreq

    rows: dict[str, float] = {}
    for word, frequency in wordfreq.get_frequency_dict(language, wordlist).items():
        zipf = zipf_frequency(frequency)
        if zipf < CUTOFF:
            continue
        form = fold(word)
        if form:
            rows[form] = max(rows.get(form, 0.0), zipf)
    return "".join(f"{form}\t{rows[form]:.2f}\n" for form in sorted(rows)).encode()


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--check", action="store_true", help="fail when the committed tables differ"
    )
    args = parser.parse_args()

    version = importlib.metadata.version("wordfreq")
    if version != PINNED_WORDFREQ:
        print(
            f"wordfreq {PINNED_WORDFREQ} is required; found {version}", file=sys.stderr
        )
        return 1

    stale = []
    for language, wordlist in LANGUAGES.items():
        generated = table_bytes(language, wordlist)
        path = OUTPUT_DIR / f"{language}.txt"
        committed = path.read_bytes() if path.exists() else None
        if committed != generated:
            stale.append(language)
            if not args.check:
                path.write_bytes(generated)
    if args.check and stale:
        print(
            "committed Study frequency tables differ for: " + ", ".join(stale),
            file=sys.stderr,
        )
        print(
            "run `make study-frequency-tables` and commit the result", file=sys.stderr
        )
        return 1
    if not args.check:
        print("wrote " + ", ".join(f"{language}.txt" for language in LANGUAGES))
    return 0


if __name__ == "__main__":
    sys.exit(main())
