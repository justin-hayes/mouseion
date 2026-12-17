"""Whole-corpus invariants shared by the opt-in golden replays.

Each check is a pure function over the captured Stanza document and the
producer's output, so the invariants run in default CI through unit tests that
need no provisioned models.
"""

from __future__ import annotations

import unicodedata
from dataclasses import dataclass
from typing import Any

from mouseion_nlp.italian_tables import ITALIAN_CONTRACTIONS
from mouseion_nlp.producer import french_clitic_split

# The UPOS classes Go's OccurrenceEligible admits as vocabulary.
VOCABULARY_UPOS = frozenset({"ADJ", "ADV", "NOUN", "VERB"})
# Producer-synthesized tokens that never came from an analyzer word. Every
# exemption a replay applies is named here; nothing is exempted silently.
RAW_LEMMA_EXEMPTIONS = frozenset(
    {
        "italian-unsplit-contraction-component",
        "french-imperative-clitic-split-component",
    }
)
ITALIAN_SPLIT_EXEMPTION = "italian-unsplit-contraction-component"
FRENCH_SPLIT_EXEMPTION = "french-imperative-clitic-split-component"


@dataclass(frozen=True)
class TokenCheck:
    """One emitted token's raw-lemma verdict."""

    sentence_index: int
    token_index: int
    start: int
    end: int
    member: int
    passed: bool
    detail: str
    exemption: str | None = None


@dataclass(frozen=True)
class MultiwordCheck:
    """One Multiword token's contraction-component verdict."""

    sentence_index: int
    start: int
    end: int
    member: int
    passed: bool
    detail: str


@dataclass(frozen=True)
class SourceTextCheck:
    """One source-text slice verdict."""

    scope: str
    start: int | None
    end: int | None
    member: int
    passed: bool
    detail: str


class CapturedProducer:
    """A Producer wrapper exposing the Stanza Document its last analyze returned."""

    def __init__(self, pipeline_factory: Any, documents: list[Any]) -> None:
        from mouseion_nlp import Producer

        self._producer = Producer(pipeline_factory=pipeline_factory)
        self._documents = documents
        self.document: Any = None

    def warmup(self, language: str) -> None:
        self._producer.warmup(language)

    def model_version(self, language: str) -> str:
        return self._producer.model_version(language)

    def analyze(self, text: str, language: str, *args: Any, **kwargs: Any) -> Any:
        before = len(self._documents)
        artifact = self._producer.analyze(text, language, *args, **kwargs)
        assert len(self._documents) == before + 1, "the wrapper must see one pipeline call"
        self.document = self._documents[-1]
        return artifact


@dataclass(frozen=True)
class _AnalyzerWord:
    raw_lemma: str
    upos: str
    span: tuple[int, int]


@dataclass(frozen=True)
class _AnalyzerToken:
    span: tuple[int, int]
    text: str
    words: tuple[_AnalyzerWord, ...]


def _clean_lexical_surface(surface: str) -> str:
    """Mirror textmatch.CleanLexicalSurface for source-text spans."""
    surface = surface.strip()
    if not surface:
        return ""
    runes = list(surface)
    start, end = 0, len(runes)

    def is_edge_decoration(character: str) -> bool:
        return character not in {"'", "\u2019"} and unicodedata.category(character)[0] in {
            "P",
            "S",
        }

    while start < end and is_edge_decoration(runes[start]):
        start += 1
    while end > start and is_edge_decoration(runes[end - 1]):
        end -= 1
    if start == end:
        return surface
    return "".join(runes[start:end])


def _word_span(word: Any, token: Any) -> tuple[int, int]:
    start = getattr(word, "start_char", None)
    end = getattr(word, "end_char", None)
    if start is None:
        start = getattr(token, "start_char", None)
        if start is None:
            start = 0
    if end is None:
        end = getattr(token, "end_char", None)
        if end is None:
            end = start + len(getattr(word, "text", "") or "")
    return int(start), int(end)


def _usable_raw_lemma(word: Any) -> str | None:
    """Return the analyzer lemma the producer keeps, or None when it drops the word."""
    raw = getattr(word, "lemma", None) or getattr(word, "text", "")
    primary = next((part.strip() for part in raw.split("|") if part.strip()), "")
    return raw if primary else None


def _analyzer_tokens(document_sentence: Any) -> list[_AnalyzerToken]:
    tokens: list[_AnalyzerToken] = []
    for token in getattr(document_sentence, "tokens", ()):
        words: list[_AnalyzerWord] = []
        for word in getattr(token, "words", ()):
            raw = _usable_raw_lemma(word)
            if raw is None:
                continue
            words.append(
                _AnalyzerWord(
                    raw_lemma=raw,
                    upos=str(getattr(word, "upos", "") or ""),
                    span=_word_span(word, token),
                )
            )
        if not words:
            continue
        start = min(word.span[0] for word in words)
        end = max(word.span[1] for word in words)
        tokens.append(
            _AnalyzerToken(
                span=(start, end),
                text=str(getattr(token, "text", "") or ""),
                words=tuple(words),
            )
        )
    return tokens


def _span_member(spans: list[tuple[int, int]]) -> list[int]:
    seen: dict[tuple[int, int], int] = {}
    members = []
    for span in spans:
        members.append(seen.get(span, 0))
        seen[span] = seen.get(span, 0) + 1
    return members


def _tokens_by_multiword(sentence: Any) -> dict[int, Any]:
    membership: dict[int, Any] = {}
    tokens = list(sentence.tokens)
    for multiword in sentence.multiword_tokens:
        first = multiword.first_word_ordinal
        last = multiword.last_word_ordinal
        for ordinal in range(max(0, first), min(len(tokens), last + 1)):
            membership[ordinal] = multiword
    return membership


def _output_units(sentence: Any) -> list[tuple[str, list[int], tuple[int, int], Any]]:
    """Return the sentence's output tokens grouped by observed Multiword token."""
    tokens = list(sentence.tokens)
    membership = _tokens_by_multiword(sentence)
    units: list[tuple[str, list[int], tuple[int, int], Any]] = []
    index = 0
    while index < len(tokens):
        token = tokens[index]
        multiword = membership.get(index)
        if multiword is not None and multiword.first_word_ordinal == index:
            indices = [
                ordinal
                for ordinal in range(index, multiword.last_word_ordinal + 1)
                if ordinal < len(tokens)
            ]
            units.append(
                (
                    "multiword",
                    indices,
                    (multiword.location.start_offset, multiword.location.end_offset),
                    multiword,
                )
            )
            index = multiword.last_word_ordinal + 1
            continue
        span = (token.location.start_offset, token.location.end_offset)
        units.append(("token", [index], span, None))
        index += 1
    return units


def _folded_contraction(written: str) -> str:
    folded = unicodedata.normalize("NFC", written).casefold()
    return folded.replace("\u2019", "'")


def _overlapping_doc_tokens(
    doc_tokens: list[_AnalyzerToken], cursor: int, span: tuple[int, int]
) -> tuple[list[_AnalyzerToken], int]:
    start, end = span
    while cursor < len(doc_tokens) and doc_tokens[cursor].span[1] <= start:
        cursor += 1
    matched: list[_AnalyzerToken] = []
    index = cursor
    while index < len(doc_tokens) and doc_tokens[index].span[0] < end:
        if doc_tokens[index].span[1] > start:
            matched.append(doc_tokens[index])
        index += 1
    return matched, index


def _raw_lemma_token_check(  # noqa: PLR0913 - the address and verdict are one result
    sentence_index: int,
    token_index: int,
    start: int,
    end: int,
    member: int,
    expected: str | None,
    observed: str,
    *,
    exemption: str | None = None,
    context: str = "",
) -> TokenCheck:
    if exemption is not None:
        return TokenCheck(
            sentence_index,
            token_index,
            start,
            end,
            member,
            True,
            f"{exemption}: {context}",
            exemption,
        )
    passed = expected is not None and observed == expected
    detail = (
        f"raw_lemma {observed!r} != {expected!r}"
        if expected is not None
        else f"raw_lemma {observed!r} has no matching analyzer word"
    )
    if context:
        detail = f"{context}; {detail}"
    return TokenCheck(sentence_index, token_index, start, end, member, passed, detail)


def _check_multiword_unit(  # noqa: PLR0913 - the unit and its output tokens are one check
    sentence_index: int,
    unit: tuple[str, list[int], tuple[int, int], Any],
    sentence: Any,
    doc_tokens: list[_AnalyzerToken],
    cursor: int,
    members: list[int],
    language: str,
) -> tuple[list[TokenCheck], int]:
    _kind, indices, span, multiword = unit
    tokens = list(sentence.tokens)
    matched, next_cursor = _overlapping_doc_tokens(doc_tokens, cursor, span)
    results: list[TokenCheck] = []
    if len(matched) != 1:
        for ordinal in indices:
            token = tokens[ordinal]
            results.append(
                _raw_lemma_token_check(
                    sentence_index,
                    ordinal,
                    token.location.start_offset,
                    token.location.end_offset,
                    members[ordinal],
                    None,
                    token.raw_lemma,
                    context=f"multiword {multiword.written_form!r} matches {len(matched)} analyzer tokens",
                )
            )
        return results, next_cursor
    doc_token = matched[0]
    if len(doc_token.words) == len(indices):
        for ordinal, word in zip(indices, doc_token.words, strict=True):
            token = tokens[ordinal]
            results.append(
                _raw_lemma_token_check(
                    sentence_index,
                    ordinal,
                    token.location.start_offset,
                    token.location.end_offset,
                    members[ordinal],
                    word.raw_lemma,
                    token.raw_lemma,
                )
            )
        return results, next_cursor
    if (
        language == "it"
        and len(doc_token.words) == 1
        and len(indices) > 1
        and _folded_contraction(multiword.written_form) in ITALIAN_CONTRACTIONS
    ):
        for ordinal in indices:
            token = tokens[ordinal]
            results.append(
                _raw_lemma_token_check(
                    sentence_index,
                    ordinal,
                    token.location.start_offset,
                    token.location.end_offset,
                    members[ordinal],
                    None,
                    token.raw_lemma,
                    exemption=ITALIAN_SPLIT_EXEMPTION,
                    context=multiword.written_form,
                )
            )
        return results, next_cursor
    if (
        language == "fr"
        and len(doc_token.words) == 1
        and len(indices) > 1
        and french_clitic_split(multiword.written_form, doc_token.words[0].upos) is not None
    ):
        for ordinal in indices:
            token = tokens[ordinal]
            results.append(
                _raw_lemma_token_check(
                    sentence_index,
                    ordinal,
                    token.location.start_offset,
                    token.location.end_offset,
                    members[ordinal],
                    None,
                    token.raw_lemma,
                    exemption=FRENCH_SPLIT_EXEMPTION,
                    context=multiword.written_form,
                )
            )
        return results, next_cursor
    for ordinal in indices:
        token = tokens[ordinal]
        results.append(
            _raw_lemma_token_check(
                sentence_index,
                ordinal,
                token.location.start_offset,
                token.location.end_offset,
                members[ordinal],
                None,
                token.raw_lemma,
                context=(
                    f"multiword {multiword.written_form!r} has "
                    f"{len(indices)} output words from {len(doc_token.words)} analyzer words"
                ),
            )
        )
    return results, next_cursor


def _check_single_token_unit(  # noqa: PLR0913 - the unit and its output token are one check
    sentence_index: int,
    unit: tuple[str, list[int], tuple[int, int], Any],
    sentence: Any,
    doc_tokens: list[_AnalyzerToken],
    cursor: int,
    members: list[int],
) -> tuple[list[TokenCheck], int]:
    _kind, indices, span, _multiword = unit
    ordinal = indices[0]
    token = list(sentence.tokens)[ordinal]
    matched, next_cursor = _overlapping_doc_tokens(doc_tokens, cursor, span)
    start = token.location.start_offset
    end = token.location.end_offset
    if not matched:
        return [
            _raw_lemma_token_check(
                sentence_index,
                ordinal,
                start,
                end,
                members[ordinal],
                None,
                token.raw_lemma,
                context="no analyzer word spans this token",
            )
        ], next_cursor
    expected = matched[0].words[0].raw_lemma
    context = ""
    if len(matched) == 1 and len(matched[0].words) == 1:
        expected = matched[0].words[0].raw_lemma
    elif len(matched) == 1:
        # A spurious multiword split the producer collapses keeps the first
        # analyzer word's identity; its raw lemma is that word's lemma.
        expected = matched[0].words[0].raw_lemma
        context = "collapsed analyzer split"
    else:
        # A compound the producer re-merges came from one of the analyzer words.
        candidates = {word.raw_lemma for doc_token in matched for word in doc_token.words}
        if token.raw_lemma in candidates:
            return [
                _raw_lemma_token_check(
                    sentence_index,
                    ordinal,
                    start,
                    end,
                    members[ordinal],
                    token.raw_lemma,
                    token.raw_lemma,
                    context="merged analyzer words",
                )
            ], next_cursor
        expected = " / ".join(sorted(candidates))
        context = "merged analyzer words"
    return [
        _raw_lemma_token_check(
            sentence_index,
            ordinal,
            start,
            end,
            members[ordinal],
            expected,
            token.raw_lemma,
            context=context,
        )
    ], next_cursor


def raw_lemma_checks(document: Any, sentences: list[Any], language: str) -> list[TokenCheck]:
    """Check every emitted token's raw lemma against the analyzer document."""
    results: list[TokenCheck] = []
    doc_sentences = list(getattr(document, "sentences", ()))
    for sentence_index, sentence in enumerate(sentences):
        tokens = list(sentence.tokens)
        spans = [(token.location.start_offset, token.location.end_offset) for token in tokens]
        members = _span_member(spans)
        doc_sentence = (
            doc_sentences[sentence_index] if sentence_index < len(doc_sentences) else None
        )
        doc_tokens = _analyzer_tokens(doc_sentence) if doc_sentence is not None else []
        cursor = 0
        for unit in _output_units(sentence):
            if unit[0] == "multiword":
                unit_results, cursor = _check_multiword_unit(
                    sentence_index,
                    unit,
                    sentence,
                    doc_tokens,
                    cursor,
                    members,
                    language,
                )
            else:
                unit_results, cursor = _check_single_token_unit(
                    sentence_index,
                    unit,
                    sentence,
                    doc_tokens,
                    cursor,
                    members,
                )
            results.extend(unit_results)
    return results


def contraction_component_checks(
    sentences: list[Any], contractions: frozenset[str] | set[str]
) -> list[MultiwordCheck]:
    """Check no contraction component may ever become vocabulary."""
    results: list[MultiwordCheck] = []
    for sentence_index, sentence in enumerate(sentences):
        tokens = list(sentence.tokens)
        multiwords = list(sentence.multiword_tokens)
        spans = [
            (multiword.location.start_offset, multiword.location.end_offset)
            for multiword in multiwords
        ]
        for multiword, member in zip(multiwords, _span_member(spans), strict=True):
            folded = _folded_contraction(multiword.written_form)
            if folded not in contractions:
                continue
            failures = []
            for ordinal in range(multiword.first_word_ordinal, multiword.last_word_ordinal + 1):
                if not 0 <= ordinal < len(tokens):
                    failures.append(f"missing component ordinal {ordinal}")
                    continue
                token = tokens[ordinal]
                if token.pos in VOCABULARY_UPOS:
                    failures.append(
                        f"component {token.surface!r} is {token.pos} "
                        f"(raw_lemma {token.raw_lemma!r})"
                    )
            results.append(
                MultiwordCheck(
                    sentence_index,
                    multiword.location.start_offset,
                    multiword.location.end_offset,
                    member,
                    not failures,
                    f"{multiword.written_form!r}: " + "; ".join(failures) if failures else "",
                )
            )
    return results


def source_text_checks(text: str, sentences: list[Any]) -> list[SourceTextCheck]:
    """Check sentence, Multiword-token and word spans slice the source text."""
    results: list[SourceTextCheck] = []
    sentence_failures: list[str] = []
    for sentence in sentences:
        start = sentence.location.start_offset
        end = sentence.location.end_offset
        sliced = text[start:end] if 0 <= start <= end <= len(text) else None
        if sliced != sentence.text:
            sentence_failures.append(
                f"span [{start}, {end}) slices {sliced!r} != sentence text {sentence.text!r}"
            )
    results.append(
        SourceTextCheck(
            "boundary",
            None,
            None,
            0,
            not sentence_failures,
            "; ".join(sentence_failures),
        )
    )

    for sentence in sentences:
        tokens = list(sentence.tokens)
        spans = [(token.location.start_offset, token.location.end_offset) for token in tokens]
        token_members = _span_member(spans)
        multiwords = list(sentence.multiword_tokens)
        mwt_spans = [
            (multiword.location.start_offset, multiword.location.end_offset)
            for multiword in multiwords
        ]
        for multiword, member in zip(multiwords, _span_member(mwt_spans), strict=True):
            start = multiword.location.start_offset
            end = multiword.location.end_offset
            sliced = text[start:end] if 0 <= start <= end <= len(text) else None
            failures = []
            if sliced != multiword.written_form:
                failures.append(
                    f"multiword span [{start}, {end}) slices {sliced!r} != "
                    f"written form {multiword.written_form!r}"
                )
            results.append(
                SourceTextCheck(
                    "multiword",
                    start,
                    end,
                    member,
                    not failures,
                    "; ".join(failures),
                )
            )
        covered: set[int] = set()
        for multiword in multiwords:
            covered.update(range(multiword.first_word_ordinal, multiword.last_word_ordinal + 1))
        for ordinal, token in enumerate(tokens):
            if ordinal in covered:
                continue
            start = token.location.start_offset
            end = token.location.end_offset
            sliced = text[start:end] if 0 <= start <= end <= len(text) else None
            cleaned = _clean_lexical_surface(sliced) if sliced is not None else None
            failures = []
            if cleaned != token.surface:
                failures.append(
                    f"token span [{start}, {end}) slices {sliced!r} (cleaned {cleaned!r}) "
                    f"!= surface {token.surface!r}"
                )
            results.append(
                SourceTextCheck(
                    "token",
                    start,
                    end,
                    token_members[ordinal],
                    not failures,
                    "; ".join(failures),
                )
            )
    return results
