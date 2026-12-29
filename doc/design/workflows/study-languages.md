# Study languages workflow

Status: **Canonical supporting workflow.** The filename keeps its earlier
"known vocabulary" wording so existing links resolve. [ADR 0136](../../adr/0136-study-replaces-known-vocabulary-and-prepared-deck.md)
retired Known vocabulary, the snapshot and Reserved vocabulary; knowing a word
now means it is **Mature** in [Study](../../features/study.md), and this page
covers only how study languages are derived and selected. Learner-facing copy
uses the terms in [`terminology.md`](../terminology.md).

## Goal

Keep runtime NLP capabilities, derived study languages, and the language a page
is showing distinct. No language preference needs to be configured: the
languages of the learner's Books define the available study languages, and the
address of a per-language page names the active study language
([ADR 0050](../../adr/0050-active-study-language.md)) instead of a stored
setting or a per-page picker.

The product behavior is defined primarily by:

- [Language Support](../../features/language-support.md)
- [Study](../../features/study.md)
- [ADR 0023: NLP capabilities](../../adr/0023-nlp-capabilities.md)
- [ADR 0024: Learner-owned catalogs and no administrator role](../../adr/0024-learner-owned-catalogs-no-admin.md)
- [Reading workflow](../../features/reading-workflow.md)

## Where a language shows

Reading is one page at `/reading` across every study language, with `?language=`
narrowing its book sections and their counts; its retired `/{language}/reading`
and `/{language}/library` addresses redirect there permanently. Study, Corpus,
Concordance and Sentence study stay per-language pages at `/{language}/study`,
`/{language}/corpus` and below (for example `/de/study`); their unprefixed
address redirects to the same page under the learner's last study language, and
`/study` (without a language) is the Study overview of every language. A learner
with no study language sees the Reading empty state, which says how to begin,
and every other unprefixed per-language page redirects to it. The language
switcher (`GET /study-language?lang=…`) goes to the same kind of page in the
chosen language. On Corpus pages (Vocabulary, Concordance, Sentence study and
Discarded and Marked known) it sits once beside the page title with its “Study
language” label visible and is not in the top bar; other per-language pages keep
it in the header with the label visually hidden (ADR 0213 §2). Reading has no
active study language, so the switcher is not shown there; the Catalog, a
Book's own pages, Activity and Devices have none either. The retired
`/known-vocab`, `/vocabulary/import` and import status
routes no longer exist; the `/{language}/vocabulary` addresses redirect to
Corpus.

## Study-language model

Three concepts remain distinct:

- **Available analysis language**: currently advertised as ready by the NLP
  service (capabilities);
- **Study language**: a language of one of the learner's Books that has a chosen
  language; the set is derived and never configured;
- **Active study language**: the study language of the per-language page in
  view, named by its address ([ADR 0050](../../adr/0050-active-study-language.md)).
  It is context, not configuration, and two pages open at once may each have
  their own.

A pushed Book's language comes from its Calibre metadata; a new push is the only
way that language changes. A change to a Book's language does not delete its
Study progress or derived history. Capability discovery does not create or
remove vocabulary data, and a degraded capability discovery does not erase the
derived languages but blocks unsupported new operations.

## Study status per language

Each study language has a **Study status** (Acquiring, Maintaining or Paused;
`CONTEXT.md`), set on its Study details page with `POST /study/status` and
shown on its Study overview row when not Acquiring. It governs whether Today
plans new words up to **New words a day** and whether the language counts
toward the cross-language totals; it never changes which languages exist.

## Knowledge and correction boundary

The only claim of knowledge is a Mature word in Study, which graded reviews earn
and a lapse can end. Finishing a Book, changing its language and analysis
refreshes change no vocabulary. A learner can mark a card's word as already
known, discard an item from Study, or report a card, each through Study itself
([Study](../../features/study.md)); nothing outside Study edits knowledge.
