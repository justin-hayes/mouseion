"""Whole-corpus invariants shared by the opt-in golden replays.

Each check is a pure function over the captured Stanza document and the
producer's output, so the invariants run in default CI through unit tests that
need no provisioned models.
"""

from __future__ import annotations

import unicodedata
from collections.abc import Callable
from dataclasses import dataclass
from typing import Any

from mouseion_nlp.italian_tables import ITALIAN_CONTRACTIONS
from mouseion_nlp.producer import french_clitic_split

# The UPOS classes Go's OccurrenceEligible admits as vocabulary.
VOCABULARY_UPOS = frozenset({"ADJ", "ADV", "NOUN", "VERB"})
# Named exemptions for producer-synthesized tokens that never came from an
# analyzer word; nothing is exempted silently.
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


def capturing_pipeline_factory(pipeline_factory: Any, documents: list[Any]) -> Any:
    """Wrap a pipeline factory so each analyze call records its Document."""

    def factory(language: str) -> Any:
        pipeline = pipeline_factory(language)

        def run(text: str) -> Any:
            document = pipeline(text)
            documents.append(document)
            return document

        return run

    return factory


@dataclass(frozen=True)
class _AnalyzerWord:
    raw_lemma: str
    upos: str
    span: tuple[int, int]


@dataclass(frozen=True)
class _AnalyzerToken:
    span: tuple[int, int]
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
        tokens.append(_AnalyzerToken(span=(start, end), words=tuple(words)))
    return tokens


def _span_members(spans: list[tuple[int, int]]) -> list[int]:
    seen: dict[tuple[int, int], int] = {}
    members = []
    for span in spans:
        members.append(seen.get(span, 0))
        seen[span] = seen.get(span, 0) + 1
    return members


def _multiword_by_ordinal(sentence: Any) -> dict[int, Any]:
    membership: dict[int, Any] = {}
    tokens = list(sentence.tokens)
    for multiword in sentence.multiword_tokens:
        first = multiword.first_word_ordinal
        last = multiword.last_word_ordinal
        for ordinal in range(max(0, first), min(len(tokens), last + 1)):
            membership[ordinal] = multiword
    return membership


@dataclass(frozen=True)
class _OutputUnit:
    multiword: Any | None
    indices: tuple[int, ...]
    span: tuple[int, int]


def _output_units(sentence: Any) -> list[_OutputUnit]:
    """Return the sentence's output tokens grouped by observed Multiword token."""
    tokens = list(sentence.tokens)
    membership = _multiword_by_ordinal(sentence)
    units: list[_OutputUnit] = []
    index = 0
    while index < len(tokens):
        token = tokens[index]
        multiword = membership.get(index)
        if multiword is not None and multiword.first_word_ordinal == index:
            indices = tuple(
                ordinal
                for ordinal in range(index, multiword.last_word_ordinal + 1)
                if ordinal < len(tokens)
            )
            units.append(
                _OutputUnit(
                    multiword=multiword,
                    indices=indices,
                    span=(multiword.location.start_offset, multiword.location.end_offset),
                )
            )
            index = multiword.last_word_ordinal + 1
            continue
        units.append(
            _OutputUnit(
                multiword=None,
                indices=(index,),
                span=(token.location.start_offset, token.location.end_offset),
            )
        )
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


@dataclass(frozen=True)
class _TokenAddress:
    sentence_index: int
    token_index: int
    start: int
    end: int
    member: int


def _token_address(
    sentence_index: int, tokens: list[Any], members: list[int], ordinal: int
) -> _TokenAddress:
    token = tokens[ordinal]
    return _TokenAddress(
        sentence_index,
        ordinal,
        token.location.start_offset,
        token.location.end_offset,
        members[ordinal],
    )


def _raw_lemma_token_check(
    address: _TokenAddress,
    expected: str | None,
    observed: str,
    *,
    exemption: str | None = None,
    context: str = "",
) -> TokenCheck:
    if exemption is not None:
        passed = expected is None or observed == expected
        detail = f"{exemption}: {context}"
        if not passed:
            detail = f"{detail}; raw_lemma {observed!r} != component lemma {expected!r}"
        return TokenCheck(
            address.sentence_index,
            address.token_index,
            address.start,
            address.end,
            address.member,
            passed,
            detail,
            exemption,
        )
    passed = expected is not None and observed == expected
    if passed:
        return TokenCheck(
            address.sentence_index,
            address.token_index,
            address.start,
            address.end,
            address.member,
            True,
            "",
        )
    detail = (
        f"raw_lemma {observed!r} != {expected!r}"
        if expected is not None
        else f"raw_lemma {observed!r} has no matching analyzer word"
    )
    if context:
        detail = f"{context}; {detail}"
    return TokenCheck(
        address.sentence_index,
        address.token_index,
        address.start,
        address.end,
        address.member,
        False,
        detail,
    )


def _check_multiword_unit(  # noqa: PLR0913 - the unit and sentence context are one check
    sentence_index: int,
    unit: _OutputUnit,
    sentence: Any,
    doc_tokens: list[_AnalyzerToken],
    cursor: int,
    members: list[int],
    language: str,
) -> tuple[list[TokenCheck], int]:
    indices = unit.indices
    multiword = unit.multiword
    tokens = list(sentence.tokens)
    matched, next_cursor = _overlapping_doc_tokens(doc_tokens, cursor, unit.span)
    if len(matched) != 1:
        return [
            _raw_lemma_token_check(
                _token_address(sentence_index, tokens, members, ordinal),
                None,
                tokens[ordinal].raw_lemma,
                context=(
                    f"multiword {multiword.written_form!r} matches {len(matched)} analyzer tokens"
                ),
            )
            for ordinal in indices
        ], next_cursor
    doc_token = matched[0]
    if len(doc_token.words) == len(indices):
        return [
            _raw_lemma_token_check(
                _token_address(sentence_index, tokens, members, ordinal),
                word.raw_lemma,
                tokens[ordinal].raw_lemma,
            )
            for ordinal, word in zip(indices, doc_token.words, strict=True)
        ], next_cursor
    folded = _folded_contraction(multiword.written_form)
    exemption: str | None = None
    expected_by_ordinal: dict[int, str] = {}
    if (
        language == "it"
        and len(doc_token.words) == 1
        and len(indices) == 2
        and folded in ITALIAN_CONTRACTIONS
    ):
        exemption = ITALIAN_SPLIT_EXEMPTION
        preposition, _article = ITALIAN_CONTRACTIONS[folded]
        expected_by_ordinal = {indices[0]: preposition, indices[1]: "il"}
    elif (
        language == "fr"
        and len(doc_token.words) == 1
        and len(indices) > 1
        and french_clitic_split(multiword.written_form, doc_token.words[0].upos) is not None
    ):
        exemption = FRENCH_SPLIT_EXEMPTION
    if exemption is not None:
        return [
            _raw_lemma_token_check(
                _token_address(sentence_index, tokens, members, ordinal),
                expected_by_ordinal.get(ordinal),
                tokens[ordinal].raw_lemma,
                exemption=exemption,
                context=multiword.written_form,
            )
            for ordinal in indices
        ], next_cursor
    detail = (
        f"multiword {multiword.written_form!r} has {len(indices)} output words from "
        f"{len(doc_token.words)} analyzer words"
    )
    return [
        _raw_lemma_token_check(
            _token_address(sentence_index, tokens, members, ordinal),
            None,
            tokens[ordinal].raw_lemma,
            context=detail,
        )
        for ordinal in indices
    ], next_cursor


def _check_single_token_unit(  # noqa: PLR0913 - the unit and sentence context are one check
    sentence_index: int,
    unit: _OutputUnit,
    sentence: Any,
    doc_tokens: list[_AnalyzerToken],
    cursor: int,
    members: list[int],
) -> tuple[list[TokenCheck], int]:
    ordinal = unit.indices[0]
    tokens = list(sentence.tokens)
    token = tokens[ordinal]
    address = _token_address(sentence_index, tokens, members, ordinal)
    matched, next_cursor = _overlapping_doc_tokens(doc_tokens, cursor, unit.span)
    if not matched:
        return [
            _raw_lemma_token_check(
                address,
                None,
                token.raw_lemma,
                context="no analyzer word spans this token",
            )
        ], next_cursor
    if len(matched) == 1:
        doc_token = matched[0]
        context = "" if len(doc_token.words) == 1 else "collapsed analyzer split"
        return [
            _raw_lemma_token_check(
                address,
                doc_token.words[0].raw_lemma,
                token.raw_lemma,
                context=context,
            )
        ], next_cursor
    # A compound the producer re-merges keeps the analyzer word its dictionary
    # part of speech names, falling back to the last fragment.
    parts = [doc_token.words[0] for doc_token in matched if len(doc_token.words) == 1]
    if len(parts) == len(matched):
        source = next(
            (word for word in reversed(parts) if word.upos == token.pos),
            parts[-1],
        )
        expected = source.raw_lemma
    else:
        expected = None
    return [
        _raw_lemma_token_check(
            address,
            expected,
            token.raw_lemma,
            context="merged analyzer words",
        )
    ], next_cursor


def raw_lemma_checks(document: Any, sentences: list[Any], language: str) -> list[TokenCheck]:
    """Check every emitted token's raw lemma against the analyzer document."""
    results: list[TokenCheck] = []
    doc_sentences = list(getattr(document, "sentences", ()))
    for sentence_index, sentence in enumerate(sentences):
        tokens = list(sentence.tokens)
        spans = [(token.location.start_offset, token.location.end_offset) for token in tokens]
        members = _span_members(spans)
        doc_sentence = (
            doc_sentences[sentence_index] if sentence_index < len(doc_sentences) else None
        )
        doc_tokens = _analyzer_tokens(doc_sentence) if doc_sentence is not None else []
        cursor = 0
        for unit in _output_units(sentence):
            if unit.multiword is not None:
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
    folded_contractions = {_folded_contraction(form) for form in contractions}
    results: list[MultiwordCheck] = []
    for sentence_index, sentence in enumerate(sentences):
        tokens = list(sentence.tokens)
        multiwords = list(sentence.multiword_tokens)
        spans = [
            (multiword.location.start_offset, multiword.location.end_offset)
            for multiword in multiwords
        ]
        for multiword, member in zip(multiwords, _span_members(spans), strict=True):
            folded = _folded_contraction(multiword.written_form)
            if folded not in folded_contractions:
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
        token_members = _span_members(spans)
        multiwords = list(sentence.multiword_tokens)
        mwt_spans = [
            (multiword.location.start_offset, multiword.location.end_offset)
            for multiword in multiwords
        ]
        for multiword, member in zip(multiwords, _span_members(mwt_spans), strict=True):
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


def check_entry_invariants(  # noqa: PLR0913 - the entry, replay and key callback are one check
    entry_id: str,
    text: str,
    artifact: Any,
    document: Any,
    language: str,
    contractions: frozenset[str] | set[str],
    replay: Any,
    key: Callable[[str, int | None, int | None, int, str], tuple],
) -> None:
    """Report every whole-corpus invariant through a replay's check machinery."""
    sentences = list(artifact.sentences)
    for check in raw_lemma_checks(document, sentences, language):
        replay.check(
            key("token", check.start, check.end, check.member, "raw_lemma"),
            f"token {check.start}:{check.end} member {check.member}: {check.detail}",
            check.passed,
        )
    for check in contraction_component_checks(sentences, contractions):
        replay.check(
            key("multiword", check.start, check.end, check.member, "contraction"),
            f"multiword {check.start}:{check.end} member {check.member}: {check.detail}",
            check.passed,
        )
    for check in source_text_checks(text, sentences):
        replay.check(
            key(check.scope, check.start, check.end, check.member, "source_text"),
            check.detail,
            check.passed,
        )
