# Sketch Engine Simple, Lemma, and Word Search Semantics

**Research date:** 2026-10-08

**Scope:** Establish what Sketch Engine's concordance query types match, using
Sketch Engine's own documentation and first-party examples, to inform the
learner-facing Concordance lookup contract in
[#1573](https://github.com/justin-hayes/mouseion/issues/1573). This document
records facts and their limits. It does not choose Mouseion's search contract,
copy Sketch Engine's advanced UI, or specify CQL/phrase/Grammar behaviour.

**Ticket:** [#1572](https://github.com/justin-hayes/mouseion/issues/1572), under
map [#1569](https://github.com/justin-hayes/mouseion/issues/1569).

## Summary of Findings

- **Lemma search** matches every word form that belongs to one lemma. The
  input is the base form; typing an inflected form in lemma mode produces no
  result. Sketch Engine documents this for `goes` and allows only one lemma
  per lemma query.
- **Word-form search** matches exactly the typed form and does not expand to
  other forms of the lemma. The word-form attribute is documented as
  case-sensitive.
- **Simple search** is a guessing layer over the other modes. If the input is a
  lemma, it runs a lemma search with unspecified POS. If the input is a
  non-lemma word form, it runs a word-form search. Multiple space-separated
  lemmas become a sequence of lemma-expanded items. Simple search is documented
  as case-insensitive. Sketch Engine's own user guide describes these rules.
- **Lemma and POS ambiguity** is not resolved by simple search. A lemma with
  unspecified POS returns every POS sense of that lemma (the documented example
  is *bear* as animal and as verb). Narrowing requires an explicit POS, a
  `lempos` value, or CQL.
- **Case handling differs by mode.** Simple search is case-insensitive. Lemma
  is case-sensitive, except that the first word of a sentence is lowercased in
  the lemma attribute. Word form is case-sensitive. The `lemma_lc` attribute
  exists for case-insensitive analysis.
- **Multi-word input is mode-dependent.** Simple search treats several space-
  separated lemmas as a loose sequence of lemma-expanded items. The Word query
  type is documented as "a word form exactly as typed" and the Phrase query type
  as "a phrase composed of several tokens exactly as typed"; multi-token input
  under other modes is not documented here. A separate simple-search pipe
  feature lets one search include alternative words or phrases.
- **Language and corpus dependence is substantial.** Lemmas are produced by
  whatever lemmatizer the corpus used, and the documentation says lemma
  boundaries vary by language and corpus. Lemma coverage for German separable
  verbs is not documented by Sketch Engine (see Gaps).

## Source Hierarchy and Reading Method

Sketch Engine documentation is first-party (Lexical Computing). Quoted text
below was taken from the sources named. Pages that returned a fetch error or
were not directly fetchable are marked as read through search-result excerpts.
The method was limited to those excerpts plus the directly fetched pages; no
background reader was used, and no non-Sketch-Engine source was used for the
behavioural claims.

## Findings

### 1. Lemma and word form attributes

- A lemma is "the basic form of a word, typically the form found in
  dictionaries"; a lemma search of `go` finds `go, goes, went, going, gone`.
  ([Sketch Engine glossary: lemma](https://www.sketchengine.eu/glossary/lemma))
- "Lemma in Sketch Engine is case sensitive so City and city are two different
  lemmas." The lemma of a sentence-initial word "is always lowercased", so a
  lemma search for `city` also finds sentence-initial `City`, but not mid-
  sentence `City`. ([glossary: lemma](https://www.sketchengine.eu/glossary/lemma))
- "The concept of the lemma is not always clearly defined and may differ between
  languages (or even between two corpora in the same language)." Lemmatization
  is defined per corpus: "all corpora in the same language are processed using
  the same tools and therefore have the same lemmatization. Rare exceptions
  exist." ([glossary: lemma](https://www.sketchengine.eu/glossary/lemma))
- A word form "refers to one of the word forms that a lemma can take". "A search
  using word forms is a search which will only find the word form(s) that is
  typed in the input form. It will not find the other word forms belonging to
  the same lemma. The word form is case-sensitive: apple and Apple are two
  different word forms." ([glossary: word form](https://www.sketchengine.eu/glossary/word-form))
- `lemma_lc` is "a lemma converted to lowercase" and "is used for case
  insensitive searching". ([Sketch Engine glossary](https://www.sketchengine.eu/guide/glossary))
- `lempos` is "a combination of lemma and part of speech ... consisting of the
  lemma, hyphen and a one-letter abbreviation of the part of speech, eg. go-v".
  ([Sketch Engine glossary](https://www.sketchengine.eu/guide/glossary))

### 2. Query types in the Concordance (advanced tab)

The quick-start lesson lists the advanced query types
([Concordance – lesson](https://www.sketchengine.eu/quick-start-guide/concordance-lesson)):

- *Simple*: same as the basic tab's simple search.
- *Lemma*: "will find all word forms of the lemma (base form). Typing go will
  find go, goes, going, went, gone."
- *Phrase*: "will find a phrase composed of several tokens (words) exactly as
  typed. The result will not include other word forms."
- *Word*: "will find a word form exactly as typed."
- *Character*: finds tokens containing the characters.
- *CQL*: complex criteria using POS tags and regular expressions.

### 3. Simple search (user-guide rules)

The user guide's concordance-search page is the most detailed first-party
statement of the simple-search rules
([Concordance search – user guide](https://www.sketchengine.eu/user-guide/concordance-search?s);
read via search-result excerpt, not fetched in full):

- "if you type a lemma, it behaves as a lemma search with PoS: _unspecified_
  e.g. typing bear will find all forms, i.e. bear (animal) but also bear (verb),
  bore, born, bearing".
- "if you type a word form which is not a lemma, it behaves as word form search
  e.g. typing goes will only find examples of goes".
- "if you type two or more words which are lemmas, it will try to find all word
  forms e.g. typing drive them will find driving them, drove them, drives them,
  drive them".
- "if you type a word which contains a word form which is not a lemma, it behaves
  as the phrase search. e.g. typing goes home will only find examples of the
  phrase but not examples of went home".
- Apostrophe forms: "if you search a word or phrase containing an apostrophe, you
  have to type the part with the apostrophe separately", e.g. `Jane ‘s`, `he ‘s`.
  Contracted negatives are typed without a separate apostrophe, e.g. `must n’t`
  or `must not`.
- "Wild cards are allowed. The simple search is always case in sensitive. (There
  might be rare cases when the corpus author configured the corpus differently.)"
- The lemma mode "produces no result if the search word is not a lemma, e.g.
  typing goes produces no results", and "only one lemma is allowed, to search for
  a sequence of lemmas, use CQL".

The quick-start lesson gives the same simple-search behaviour in short form:
"If you type the lemma (base form), the simple search on the basic tab will
automatically search for all forms of the word. Typing go will find goes,
going, gone, went. If you type one of the word forms, e.g. goes, it will only
find that word." ([Concordance – lesson](https://www.sketchengine.eu/quick-start-guide/concordance-lesson))

The 2014 Sketch Engine paper "The Sketch Engine: Ten Years On" describes simple
search the same way: case-insensitive; "as searches for either word form or
lemma (so a search for catch finds catch, catching, catches, caught, and a
search for caught finds just caught)"; and, with more than one item separated by
spaces, a sequence. It also says users "can specify a lemma (with optional word
class, eg verb, noun, adjective) or a specific phrase or word form (with an
option to match for case)". ([The Sketch Engine: Ten Years On](https://www.sketchengine.eu/wp-content/uploads/The_Sketch_Engine_2014.pdf);
PDF not fetchable as text; read via search-result excerpt. Note that the paper
predates the current interface, and its "either word form or lemma" wording
conflicts in detail with the current user-guide rules above. The current
user-guide text is the more recent authority.)

### 4. Multi-word input and separators

- Simple search: multiple space-separated lemmas run as a loose sequence of
  lemma-expanded items (user guide; Ten Years On).
- Simple search: a multi-token string containing a non-lemma word form becomes
  a phrase search (user guide).
- Pipe in simple search: "The pipe (|) makes it possible to include individual
  words as well as phrases into the same search. This tip only works in the
  concordance simple search." ([Search for words and phrases in one step](https://www.sketchengine.eu/news/search-words-and-phrases-in-one-step);
  search-result excerpt, page updated 2026-07-31.)
- Double hyphen in simple search: "Type two hyphens (–) like this: multi–million
  and Sketch Engine will find multi-million, multimillion, multi million. ... This
  tip works in any language but only in the Simple concordance search ... It will
  not work with other search types."
  ([Searching for hyphenated, non-hyphenated and space-separated words in one step](http://fallenblue.org/index-886.html);
  mirror-hosted copy of the Sketch Engine news item, read via excerpt.)
- Phrase mode: "differences in spaces are ignored, i.e. in bed will produce the
  same results as in bed" (user-guide concordance-search excerpt).

Note: the quick tips are documented for simple search only. Their behaviour in
other modes is not claimed.

### 5. Case handling (summary)

| Mode        | Case documented                                                      |
|-------------|----------------------------------------------------------------------|
| Simple      | Insensitive (exceptions only if the corpus author configured it)     |
| Lemma       | Sensitive; sentence-initial word lemmas are lowercased               |
| Word form   | Sensitive ("apple" and "Apple" differ)                               |
| Phrase      | Sensitive ("buy an apple" differs from "by an Apple")                |
| `lemma_lc`  | Insensitive (attribute-level)                                        |

Sources: glossary lemma, glossary word form, user-guide concordance-search
excerpt, and the Concordance-search phrase description.

### 6. Lemma and POS ambiguity

- Simple search with an unspecified POS: "if the lemma corresponds to more than
  one PoS, ... all parts of speech will be included ... searching for bear with
  PoS: unspecified will find both examples of the animal as well as the verb to
  bear." (User-guide concordance-search excerpt.)
- Corpus tool background: "In a language such as English, many corpus words may
  be instances of more than one lemma ... The process of identifying, by computer,
  which part of speech applies in a particular context is called
  part-of-speech (POS) tagging." ([Corpus tools for lexicographers, Sketch Engine
  (2011) PDF](https://www.sketchengine.eu/wp-content/uploads/Corpus_tools_lexicographers_2011.pdf);
  search-result excerpt.) The same source says POS taggers struggle with `-ing`
  forms, which can be treated as verb lemmas, adjectives, or nouns, and that
  "many word sketches contain verb lemmas which would ideally not be there".
- Narrowing: the lemma query takes an explicit POS in lemma/lempos forms; a
  CQL query can combine `lemma` and `tag` (`[ lemma="test" & tag="N.*" ]`), per
  the CQL basics page ([CQL – basics](https://www.sketchengine.eu/documentation/cql-basics);
  search-result excerpt for the `tag` examples).
- The API documents `lpos` as "part of speech in notation '-n', '-v', …" and
  says that if a corpus has a `lempos` attribute and `lpos` is omitted, the most
  frequent `lpos` for the lemma is used automatically. ([Sketch Engine API
  methods](https://www.sketchengine.eu/documentation/methods-documentation);
  search-result excerpt.) This is an API default, not a documented
  concordance-UI rule, and it is noted here only as evidence of what the platform
  does by default.

### 7. Language and analyzer dependence

- Lemma quality depends on the lemmatizer used per language and corpus
  (glossary lemma; "Lemmatization" glossary entry).
- Agglutinating languages are called out as harder: "it may not be easy to decide
  how many affixes should be removed to produce a lemma"; sometimes a stem is used
  instead. ([glossary: lemma](https://www.sketchengine.eu/glossary/lemma))
- Example of lemma-level disagreement across languages: "in Sketch Engine, many,
  more, most are three different lemmas in English", while in Czech "mnoho, více,
  nejvíce share the same lemma hodně". ([glossary: lemma](https://www.sketchengine.eu/glossary/lemma))
- German corpora on Sketch Engine are tagged with TreeTagger in some cases.
  The GerManC corpus documentation says "the whole corpus was retagged with the
  standard tree-tagger analyzator", with lemma and `lempos` derived from
  TreeTagger output. ([GerManC corpus](https://www.sketchengine.eu/germanc-corpus);
  search-result excerpt.) This is one corpus's annotation pipeline, not a
  general statement about German corpora on the platform.

### 8. German examples and separable verbs

- No first-party Sketch Engine document found by the searches used here
  describes how German separable verbs (e.g. *anrufen*, *ruft ... an*) are
  lemmatized, or whether a lemma search for *anrufen* matches the split form
  *rufe ... an*. This is a gap, not a finding.
- The only German-specific separable-verb evidence located is third-party: the
  University of Tübingen WebLicht "SepVerb Lemmatizer" describes that "Separable
  verb lemmas are identified and merged into one lemma" and that the tool
  "uses MATE to produce lemmas, then uses parsing and part-of-speech annotations
  from the input to correct lemmas". ([WebLicht SepVerb Lemmatizer](https://talar.sfb833.uni-tuebingen.de/description/DATENZENTRUM/WebLichtWebServices/SepVerbLemmatizer.html);
  search-result excerpt.) This shows that separable-verb lemma merging is a
  known tooling problem. It does not show Sketch Engine behaviour.
- The German tagset in GerManC is STTS (see [GerManC corpus](https://www.sketchengine.eu/germanc-corpus)). No
  separable-verb rule is documented there.

## Capabilities Mouseion Cannot Assume

These are facts about what Sketch Engine relies on, not recommendations.

- **A lemmatized corpus.** Lemma search, `lempos`, and POS filtering depend on
  per-token lemma and tag attributes produced by an upstream analyzer. Mouseion
  can rely on its NLP service's lemma output for analyzed books, but the
  Sketch Engine lemma semantics assume a complete corpus-wide lemmatization of
  every token.
- **Query-time lemma normalization of typed input.** The documentation says a
  non-lemma typed word in simple search is treated as a word form, not
  lemmatized into a lemma search. It does not describe a separate step that
  maps an inflected typed form to its lemma; that step is not documented and
  should not be assumed as a Sketch Engine capability to copy.
- **Automatic POS disambiguation.** Simple search returns every POS of a lemma
  unless the user narrows; the documentation shows no automatic disambiguation
  step for the simple search.
- **Corpus-configured case behaviour.** The documentation says simple search is
  case-insensitive except where a corpus author configured otherwise, so
  case-insensitivity should not be assumed for every corpus.
- **Multi-word lemma sequences.** Sequences of lemma-expanded items rely on
  token-level lemmas for every token.
- **Simple-search pipe and hyphen tricks.** These are documented only for
  Sketch Engine's simple-search form and are not known to be portable.

## Explicit Limits

- Sketch Engine's documentation is product documentation. It describes
  behaviour as observed in the product, not an internal specification of the
  matching engine; the lemma and word-form definitions are documented as
  attributes, and their SQL-equivalent behaviour is not stated.
- The user-guide concordance-search page and the Ten Years On paper use slightly
  different wording for simple search (paper: "either word form or lemma";
  current guide: lemma-or-form decided by whether the input is itself a lemma).
  The current guide is treated as authoritative here; the difference was not
  resolved by a primary test against the live product.
- The user-guide and quick-start excerpts were read from search-result text, not
  full-page fetches, for the simple-search rules. Their exact wording should be
  rechecked against the live pages before quoting in a product document.
- The Ten Years On PDF could not be fetched as text; excerpts only.
- German separable-verb behaviour is not documented by Sketch Engine in any
  source reached. It was not tested against the live product, which requires a
  login and corpus access that this research did not use.
- Behaviour of the lemma/word/phrase attributes is taken from documentation.
  No live query was run.
- Lemma quality for German, Greek, or Italian in Mouseion's own NLP output is
  outside this document's scope. Mouseion's Stanza lemmas are not Sketch Engine
  lemmas.
- No decision is made here about Mouseion's learner-facing search contract,
  the handling of inflected-form input, or the unmatched/ambiguous-lemma UI.

## Implications for #1573 (for the human decision, not a recommendation)

- Sketch Engine separates two things the learner may not separate: "the lemma"
  (typed base form, expanded to all forms) and "the form" (typed exact form,
  no expansion). Simple search tries to pick one from the input; the lemma
  mode refuses an inflected form.
- Ambiguity surfaces as multiple POS senses under one lemma with unspecified POS.
  Narrowing is an explicit, separate action.
- Case-insensitive simple search is the documented default; sentence-initial
  lemma rules are an edge case the documentation calls out.
- Multi-word input is a sequence in simple mode, a phrase when a non-lemma form
  is present, and a CQL construct otherwise. The learner-facing equivalent of
  this split is an open design question.
- Separable-verb handling is undocumented in first-party sources and must be
  decided by Mouseion's own tests against its analyzer output.

## Sources

1. Sketch Engine glossary, *lemma*: https://www.sketchengine.eu/glossary/lemma
2. Sketch Engine glossary, *word form*: https://www.sketchengine.eu/glossary/word-form
3. Sketch Engine glossary (index, incl. lemma_lc, lempos, lemmatization, stem): https://www.sketchengine.eu/guide/glossary
4. Sketch Engine user guide, *Concordance search* (read via excerpt): https://www.sketchengine.eu/user-guide/concordance-search?s
5. Sketch Engine quick-start lesson, *Concordance – lesson*: https://www.sketchengine.eu/quick-start-guide/concordance-lesson
6. Sketch Engine user guide, *Concordance – a tool to search a corpus*: https://www.sketchengine.eu/user-guide/concordance (fetched; no query-type detail on that page)
7. Kilgarriff et al., *The Sketch Engine: Ten Years On* (2014, PDF; read via excerpt): https://www.sketchengine.eu/wp-content/uploads/The_Sketch_Engine_2014.pdf
8. Sketch Engine, *Search for words and phrases in one step* (news, excerpt): https://www.sketchengine.eu/news/search-words-and-phrases-in-one-step
9. Sketch Engine, *Searching for hyphenated, non-hyphenated and space-separated words in one step* (mirror excerpt): http://fallenblue.org/index-886.html
10. Sketch Engine, *CQL – basics*: https://www.sketchengine.eu/documentation/cql-basics (excerpt)
11. Sketch Engine, *API methods* (lpos default): https://www.sketchengine.eu/documentation/methods-documentation (excerpt)
12. Sketch Engine, *GerManC corpus*: https://www.sketchengine.eu/germanc-corpus (excerpt)
13. Lexical Computing / Sketch Engine, *Corpus tools for lexicographers* (2011, PDF; excerpt): https://www.sketchengine.eu/wp-content/uploads/Corpus_tools_lexicographers_2011.pdf
14. University of Tübingen WebLicht, *SepVerb Lemmatizer* (third party; excerpt): https://talar.sfb833.uni-tuebingen.de/description/DATENZENTRUM/WebLichtWebServices/SepVerbLemmatizer.html

Fetch failures during research (not cited as evidence): `https://www.sketchengine.eu/documentation/simple-query/` (404),
`https://www.sketchengine.eu/glossary/lemma-lc` (404).

## Gaps for follow-up

- Live-product check (login required): run simple, lemma, word, and phrase queries
  for *gehen*, *ging*, *anrufen*, *rufe ... an*, and a POS-ambiguous lemma on a
  German corpus; record the observed matches. This would settle the separable-
  verb question and the sentence-initial case rule empirically.
- Full-text fetch of the user-guide concordance-search page and the Ten Years On
  paper to replace the excerpt-based quotations.
