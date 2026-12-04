# Design principles

Mouseion is a calm, serious, scholarly reading environment. Its interface should
be:

- text- and book-centered rather than dashboard-centered;
- information-rich but calm;
- serious but approachable;
- restrained rather than decorative;
- consistent across connected workflows;
- explicit about what evidence, projections, and suggestions mean.

Prioritize:

1. learner intention;
2. clarity;
3. accessibility;
4. consistency;
5. information hierarchy;
6. visual ornament.

Prefer reducing or demoting interface elements when the learner's primary task
remains clear. Book identity and reading context should visually dominate
application chrome and analysis metrics.

## Learner intention and preparation evidence

Learner intention determines what to read; analysis informs what preparation is
available. Vocabulary coverage describes current vocabulary evidence only. They must
not turn low preparation cost into a recommendation about what the learner ought
to read, imply difficulty or predicted outcome, or impose an order on To Read
books.

Reading presents To Read Books in title order. Every To Read Book is its own
entry; its coverage is evidence, never an order or a next Book, and the optional
most-readable sort is the learner's choice. The learner can read a Book next,
remain between Books, or return to Reading. Mouseion supports a reading life; it
does not plan one.

## Commitment and continuation

Reading opens with one Current reading hero above the four bucket sections
(Started, On hold, To Read and Read). Reading state follows Device facts:
starting, setting aside and finishing are distinct, reversible where
appropriate, and none needs a confirmation because none changes vocabulary.
Completion is a durable history fact, not a workflow bucket or claim of
vocabulary mastery. A Device's Reading status starts a Read Book again while
earlier completions keep their history.

## Epistemic honesty

Keep reading history, preparation activity, vocabulary knowledge, and analysis
evidence distinct. Finishing current reading changes no vocabulary: the one
claim of knowledge is a **Mature** word in Study, which graded reviews earn and
a lapse can end. Identify current, stale, incomplete, or unavailable evidence
plainly.

Never collapse lexical coverage, structural signals, evidence quality, and
learner desire into one score. Always identify whether evidence is current,
projected, scoped, token-weighted, stale, incomplete, or unavailable.

## Honest figures, local time, and reading elsewhere

Show only figures the system has measured. A duration, count or percentage that
is unknown is absent or named unavailable, never estimated to fill a slot, and a
sample value is never shipped as data.

Show times in the learner's local time (Europe/Berlin), not UTC. Codes, stages,
attempts and UTC timestamps are technical detail and sit behind a "Technical
details" disclosure; the learner-facing line says what happened and what, if
anything, to do next.

Reading happens in KOReader. Mouseion has no in-app reader, so no screen offers
to open a Book for reading; a Book's page says where it is read.
