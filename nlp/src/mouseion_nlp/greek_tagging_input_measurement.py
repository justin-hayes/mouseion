"""Measure Greek tagging-input normalisation on headings and polytonic text.

The measurement replays the local Modern Greek novel sample through the product
``Producer`` and adds the committed golden corpus's all-caps and polytonic
records, so a report covers the two inputs ADR 0188 §6 names. It records the
normalised tagger input beside the analyzer's lemma and UPOS, whether every
source offset and surface survived, and a reviewed verdict for each distinct
row. The novel stays local; the report commits its source and SHA-256 plus the
reviewed sample of rows.
"""

from __future__ import annotations

import hashlib
import json
import sys
import unicodedata
from dataclasses import dataclass, field, replace
from pathlib import Path
from typing import Any

from .greek_normalization import (
    greek_accent_restorations,
    has_polytonic,
    is_all_caps_greek_word,
    normalize_tagging_input,
)
from .producer import Producer, SourceDocument

SOURCE_TITLE = "Βέρθερος: Μυθιστόρημα"
SOURCE_URL = "https://www.gutenberg.org/ebooks/36850"
GENERATOR_COMMAND = (
    "PYTHONPATH=nlp/src:gen/python .venv/bin/python "
    "nlp/scripts/measure_greek_tagging_input.py --input <local Greek prose>"
)
EXIT_OK = 0
EXIT_SKIPPED = 3
SPOT_CHECK_LIMIT = 80
COUNT_TABLE_RULE = "| --- | ---: |"
# The corpus records this measurement adds beside the local sample: the
# all-caps headings (or-02, or-03) and the polytonic sentence (or-07).
CORPUS_ENTRY_IDS = ("or-02", "or-03", "or-07")
CORPUS_SOURCE = "golden corpus"


@dataclass(frozen=True)
class NormalisationRow:
    """One all-caps or polytonic token, with its normalised input and analysis."""

    source: str
    sentence_number: int
    start: int
    end: int
    surface: str
    normalized: str
    raw_lemma: str
    canonical_lemma: str
    upos: str
    kind: str
    offset_preserved: bool
    false_positive: bool = False


@dataclass(frozen=True)
class Measurement:
    """Deterministic counts and rows extracted from the measured sources."""

    sentence_count: int
    token_count: int
    all_caps_count: int
    polytonic_count: int
    restored_count: int
    unaccented_count: int
    offset_preserved_count: int
    spot_checks: tuple[NormalisationRow, ...]
    reviewed_sources: bool
    reviewed_rows: int
    reviewed_false_positives: int
    reviewed_all_caps: int = 0
    reviewed_polytonic: int = 0
    false_positive_all_caps: int = 0
    false_positive_polytonic: int = 0


@dataclass
class _Tally:
    """Running counts and rows accumulated while measuring the sources."""

    rows: list[NormalisationRow] = field(default_factory=list)
    sentence_count: int = 0
    token_count: int = 0


def _accented(value: str) -> bool:
    """Report whether a written word carries a combining accent or diaeresis."""
    return any(
        unicodedata.combining(character) for character in unicodedata.normalize("NFD", value)
    )


def _kind(surface: str) -> str | None:
    """Return the normalisation a written token needs, if any."""
    if has_polytonic(surface):
        return "polytonic"
    if is_all_caps_greek_word(surface):
        return "all-caps"
    return None


def collect(
    source: str,
    original_text: str,
    corpus: Any,
    *,
    restorations: dict[str, str] | None = None,
) -> list[NormalisationRow]:
    """Return one row per all-caps or polytonic token in an analyzed corpus."""
    table = greek_accent_restorations() if restorations is None else restorations
    normalized_text = normalize_tagging_input(original_text, table)
    rows: list[NormalisationRow] = []
    seen: set[tuple[int, int]] = set()
    for sentence_number, sentence in enumerate(corpus.sentences, start=1):
        for token in sentence.tokens:
            start = token.location.start_offset
            end = token.location.end_offset
            kind = _kind(token.surface)
            if kind is None or (start, end) in seen:
                continue
            seen.add((start, end))
            rows.append(
                NormalisationRow(
                    source=source,
                    sentence_number=sentence_number,
                    start=start,
                    end=end,
                    surface=token.surface,
                    normalized=normalized_text[start:end],
                    raw_lemma=token.raw_lemma,
                    canonical_lemma=token.canonical_lemma,
                    upos=token.pos,
                    kind=kind,
                    offset_preserved=(
                        original_text[start:end] == token.surface
                        and len(normalized_text) == len(original_text)
                    ),
                )
            )
    return rows


def measure(  # noqa: PLR0913 - the rows and review inputs are one measurement
    corpus_rows: list[list[NormalisationRow]],
    *,
    sentence_count: int,
    token_count: int,
    reviewed_source_hashes: dict[str, str] | None = None,
    source_hashes: dict[str, str] | None = None,
    reviewed_false_positives: frozenset[tuple[str, int, str]] | None = None,
    spot_check_limit: int = SPOT_CHECK_LIMIT,
) -> Measurement:
    """Aggregate collected rows and apply the committed reviewer verdicts.

    ``reviewed_false_positives`` holds ``(source, sentence number, surface)``
    triples for sampled rows a reviewer judged a false analysis. A source whose
    hash does not match its reviewed hash is measured but not judged, so a
    regeneration never re-judges rows it did not see.
    """
    verdicts = reviewed_false_positives or frozenset()
    sources = source_hashes or {}
    reviewed = reviewed_source_hashes or {}
    reviewed_sources = bool(reviewed) and all(
        sources.get(source) == digest for source, digest in reviewed.items()
    )
    tally = _Tally(sentence_count=sentence_count, token_count=token_count)
    for rows in corpus_rows:
        for row in rows:
            false_positive = (
                reviewed_sources
                and (
                    row.source,
                    row.sentence_number,
                    row.surface,
                )
                in verdicts
            )
            tally.rows.append(replace(row, false_positive=false_positive))
    sampled = _spot_checks(tally.rows, spot_check_limit)
    all_caps = [row for row in tally.rows if row.kind == "all-caps"]
    polytonic = [row for row in tally.rows if row.kind == "polytonic"]
    return Measurement(
        sentence_count=tally.sentence_count,
        token_count=tally.token_count,
        all_caps_count=len(all_caps),
        polytonic_count=len(polytonic),
        restored_count=sum(
            row.kind == "all-caps" and _accented(row.normalized) for row in all_caps
        ),
        unaccented_count=sum(
            row.kind == "all-caps" and not _accented(row.normalized) for row in all_caps
        ),
        offset_preserved_count=sum(row.offset_preserved for row in tally.rows),
        spot_checks=sampled,
        reviewed_sources=reviewed_sources,
        reviewed_rows=len(sampled) if reviewed_sources else 0,
        reviewed_false_positives=sum(row.false_positive for row in sampled),
        reviewed_all_caps=sum(row.kind == "all-caps" for row in sampled),
        reviewed_polytonic=sum(row.kind == "polytonic" for row in sampled),
        false_positive_all_caps=sum(
            row.kind == "all-caps" and row.false_positive for row in sampled
        ),
        false_positive_polytonic=sum(
            row.kind == "polytonic" and row.false_positive for row in sampled
        ),
    )


def _spot_checks(rows: list[NormalisationRow], limit: int) -> tuple[NormalisationRow, ...]:
    """Return a deterministic reviewed sample: one per surface, then first rows."""
    selected: list[NormalisationRow] = []
    seen: set[tuple[str, str]] = set()
    for row in rows:
        key = (row.source, row.surface.casefold())
        if key in seen:
            continue
        selected.append(row)
        seen.add(key)
        if len(selected) >= limit:
            return tuple(selected)
    chosen = {id(row) for row in selected}
    for row in rows:
        if id(row) in chosen:
            continue
        selected.append(row)
        if len(selected) >= limit:
            break
    return tuple(sorted(selected, key=lambda row: (row.source, row.sentence_number, row.start)))


@dataclass(frozen=True)
class ReportProvenance:
    """The source and tooling details rendered into a measurement report."""

    sources: tuple[tuple[str, str, str], ...]
    stanza_version: str
    generator_command: str


def render_report(measurement: Measurement, provenance: ReportProvenance) -> str:
    """Render the committed Markdown evidence report."""
    lines = [
        "# Greek Tagging-Input Normalisation Precision Evidence",
        "",
        "This report is generated by the real Mouseion NLP producer. It measures",
        "the ADR 0188 §6 normalisation of the tagger's input: polytonic characters",
        "fold to monotonic, and an all-caps word lowercases with its accent restored",
        "only from the committed, dictionary-derived unique-mapping table. Every",
        "source surface and offset below is the original text's; the analyzer's",
        "lemma and UPOS are what the tagger made of the normalised input.",
        "",
        "## Provenance",
        "",
    ]
    lines.extend(
        f"- Source: [{title}]({url}) — SHA-256 `{digest}`"
        for title, url, digest in provenance.sources
    )
    lines.extend(
        [
            f"- Stanza version: `{provenance.stanza_version}`",
            f"- Regenerate: `{provenance.generator_command}`",
            "- The measured novel is not committed; the SHA-256 above identifies the",
            "  local copy. The corpus rows come from the committed golden corpus.",
            "  An unavailable Stanza Greek model makes the generator print `SKIP`,",
            "  exit with status 3 and write no report; this committed report is then",
            "  left unchanged.",
            "",
            "## Counts",
            "",
            "| Measure | Count |",
            COUNT_TABLE_RULE,
            f"| Sentences | {measurement.sentence_count} |",
            f"| Tokens | {measurement.token_count} |",
            f"| All-caps tokens | {measurement.all_caps_count} |",
            f"| … with a restored accent | {measurement.restored_count} |",
            f"| … left unaccented (ambiguous or unknown) | {measurement.unaccented_count} |",
            f"| Polytonic tokens | {measurement.polytonic_count} |",
            f"| Tokens whose surface and offset survived | {measurement.offset_preserved_count} |",
        ]
    )
    if measurement.reviewed_rows:
        precision = (
            100
            * (measurement.reviewed_rows - measurement.reviewed_false_positives)
            / measurement.reviewed_rows
        )
        lines.extend(
            [
                f"| Spot-check rows reviewed | {measurement.reviewed_rows} |",
                f"| False positives in the reviewed rows | {measurement.reviewed_false_positives} |",
                f"| Precision on the reviewed rows | {precision:.1f}% |",
            ]
        )
    else:
        lines.extend(
            [
                "| Spot-check rows reviewed | 0 |",
                "| Precision | not claimed (these are not the reviewed sources) |",
            ]
        )
    lines.extend(
        [
            "",
            "| Kind | Reviewed | False positives | Precision |",
            "| --- | ---: | ---: | ---: |",
        ]
    )
    for kind, reviewed, false_positives in (
        ("all-caps", measurement.reviewed_all_caps, measurement.false_positive_all_caps),
        ("polytonic", measurement.reviewed_polytonic, measurement.false_positive_polytonic),
    ):
        if measurement.reviewed_sources and reviewed:
            precision = 100 * (reviewed - false_positives) / reviewed
            lines.append(f"| {kind} | {reviewed} | {false_positives} | {precision:.1f}% |")
        else:
            lines.append(f"| {kind} | 0 | 0 | not claimed |")
    lines.extend(
        [
            "",
            "A row is one token whose written form is all-caps or polytonic. The",
            "normalised column is the exact text the tagger read at the token's",
            "source offset; the analysis columns are the analyzer's raw lemma, the",
            "emitted canonical lemma and the UPOS. The reviewed verdict asks whether",
            "that lemma and UPOS are the correct reading of the original sentence.",
            "The sample is deterministic: one occurrence of every distinct surface,",
            "then rows in source order up to the cap; it is not a token-weighted",
            "estimate. The novel is a 1922 katharevousa translation whose own note",
            "says its tonic system was changed to monotonic, so its all-caps",
            "headings, not its running text, are what this report measures; the",
            "polytonic rows come from the reviewed golden corpus. The verdicts are",
            "the committed reviewer judgement, bound to the sources' SHA-256; a",
            "regeneration reproduces the counts but never re-judges them.",
            "",
            "## Decision",
            "",
            "This ticket ships the tagging-input normalisation. Polytonic words get",
            "the mechanical fold (grave and perispomeni to acute, breathings and iota",
            "subscript dropped); an atonic word takes the dictionary's unaccented",
            "spelling instead (καὶ → και, τὸ → το, στὰ → στα) because the tagger",
            "otherwise loses it. An all-caps word keeps a sentence-initial capital so",
            "the Greek sentence-boundary merge does not read it as a continuation.",
            "The fallback (an all-caps sentence without terminal punctuation is not",
            "vocabulary evidence) was not implemented because it cannot reach the",
            "punctuated all-caps targets this ticket must repair: or-02 ends with a",
            "period and or-03 with a question mark and a period. The remaining false",
            "positives are accepted limits of the pinned tagger rather than of the",
            "input: an ambiguous key is deliberately left unaccented (ΠΟΥ, ΚΑΝΕΙΣ,",
            "τὸ), the source has a typographical error, a Katharevousa form is",
            "outside the index, and Greek has no pinned NER for a name.",
            "",
            "Four reviewed golden-corpus targets still do not match their reviewed",
            "label and stay allowlisted as accepted model limits: the ambiguous",
            "all-caps keys ΚΑΝΕΙΣ and ΠΟΥ, the contextual pronoun τὸ, and the modal",
            "ΘΑ (AUX against the reviewed PART). The ticket decided the input for",
            "the first three and removed their pending-policy markers; ΘΑ stays a",
            "reviewed model limit. The all-caps mediopassive ΒΡΙΣΚΕΤΑΙ now reaches",
            "#3951's βρίσκομαι recovery and its allowlist record is gone. A",
            "decomposed (NFD) source is left as it is rather than recomposed,",
            "because recomposition would move every later source offset.",
            "",
            "## Reviewed Spot Checks",
            "",
            "| Source | Sentence | Surface | Normalised input | Analyzer | Canonical | Verdict |",
            "| --- | ---: | --- | --- | --- | --- | --- |",
        ]
    )
    for row in measurement.spot_checks:
        surface = row.surface.replace("|", "\\|")
        normalized = row.normalized.replace("|", "\\|")
        if not measurement.reviewed_sources:
            verdict = "not reviewed"
        else:
            verdict = "false positive" if row.false_positive else "ok"
        lines.append(
            f"| {row.source} | {row.sentence_number} | `{surface}` | `{normalized}` | "
            f"{row.upos} `{row.raw_lemma}` | `{row.canonical_lemma}` | {verdict} |"
        )
    lines.append("")
    return "\n".join(lines)


def run(input_path: Path, corpus_path: Path, output_path: Path) -> int:
    """Measure the local sample and the corpus's all-caps and polytonic records."""
    text = input_path.read_text(encoding="utf-8")
    sample_sha = hashlib.sha256(text.encode("utf-8")).hexdigest()
    corpus_sha = hashlib.sha256(corpus_path.read_bytes()).hexdigest()
    producer = Producer()
    try:
        producer.warmup("el")
    except Exception as error:  # noqa: BLE001 - model availability is the gate
        print(f"SKIP: Greek Stanza model unavailable: {error}", file=sys.stderr)
        return EXIT_SKIPPED

    sources: list[tuple[str, str, str]] = [
        (SOURCE_TITLE, SOURCE_URL, sample_sha),
        (CORPUS_SOURCE, str(corpus_path), corpus_sha),
    ]
    corpus = json.loads(corpus_path.read_text(encoding="utf-8"))
    artifacts = [("sample", text, SOURCE_TITLE)]
    for entry in corpus["strings"]:
        if entry["id"] in CORPUS_ENTRY_IDS:
            artifacts.append((CORPUS_SOURCE, entry["text"], f"corpus:{entry['id']}"))
    rows: list[list[NormalisationRow]] = []
    sentence_count = 0
    token_count = 0
    for source, original, identifier in artifacts:
        artifact = producer.analyze(
            original,
            "el",
            SourceDocument(id=identifier, source_identifier=identifier, title=source),
        )
        rows.append(collect(source, original, artifact))
        sentence_count += len(artifact.sentences)
        token_count += sum(len(sentence.tokens) for sentence in artifact.sentences)
    measurement = measure(
        rows,
        sentence_count=sentence_count,
        token_count=token_count,
        reviewed_source_hashes={
            SOURCE_TITLE: REVIEWED_SAMPLE_SHA256,
            CORPUS_SOURCE: REVIEWED_CORPUS_SHA256,
        },
        source_hashes={SOURCE_TITLE: sample_sha, CORPUS_SOURCE: corpus_sha},
        reviewed_false_positives=REVIEWED_FALSE_POSITIVES,
    )
    report = render_report(
        measurement,
        ReportProvenance(
            sources=tuple(sources),
            stanza_version=producer.model_version("el"),
            generator_command=GENERATOR_COMMAND,
        ),
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(report, encoding="utf-8")
    print(f"Wrote {output_path}")
    return EXIT_OK


# The reviewed sources' SHA-256 values. The generator writes the hashes into the
# report; set these after the first reviewed run binds the verdicts.
REVIEWED_SAMPLE_SHA256 = "8b6f28d9345d2ee6fe53eeceb6dc0fa3195b2086644051c87abcec3f6997a24e"
REVIEWED_CORPUS_SHA256 = "0ae7270e9fed751ffcd795c66258fddd29aa5db2ee5931609a5c4fac249026cf"
# Rows a reviewer judged a false analysis, keyed by (source, sentence number,
# surface). A regeneration never re-judges them.
REVIEWED_FALSE_POSITIVES: frozenset[tuple[str, int, str]] = frozenset(
    {
        # Headings the table cannot accent (their bare key is not a unique form).
        ("sample", 10, "ΕΓΚΥΚΛΟΠΑΙΔΙΚΗ"),
        # The source prints ΒΙΒΙΒΛΙΟΘΗΚΗ (one Λ too few), so no accent applies.
        ("sample", 10, "ΒΙΒΙΒΛΙΟΘΗΚΗ"),
        # A Katharevousa form the index does not place; the tagger says PROPN.
        ("sample", 14, "ΜΕΤΑΦΡΑΣΙΣ"),
        ("sample", 19, "ΒΕΡΘΕΡΟΣ"),
        # "ΒΙΒΛΙΟΝ ΠΡΩΤΟΝ"/"ΔΕΥΤΕΡΟΝ": the ordinal is adjectival, the tagger says ADV.
        ("sample", 20, "ΠΡΩΤΟΝ"),
        ("sample", 847, "ΔΕΥΤΕΡΟΝ"),
        # "ΤΕΛΟΣ" ends the book ("end"), not the adverb "τέλος" (finally).
        ("sample", 1671, "ΤΕΛΟΣ"),
        # The key is ambiguous, so the policy leaves these unaccented and the
        # tagger reads the wrong word; the reviewed labels are accepted limits.
        ("golden corpus", 1, "τὸ"),
        ("golden corpus", 2, "ΚΑΝΕΙΣ"),
        ("golden corpus", 2, "ΠΟΥ"),
    }
)
