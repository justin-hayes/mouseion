# THROWAWAY: Reading workspace comparison

Question: should full Vocabulary Browse belong in Reading, and how should the
current book, reading actions, and preparation annotations sit beside it?

Primary source for **Explore Vocabulary Browse inside the current-book Reading
workspace**: https://github.com/justin-hayes/mouseion/issues/1571

Run `make prototype-reading`, then open
http://127.0.0.1:8107/reading?variant=B. Sign in as `fixture-learner`, password
`fixture-password`. No Postgres, NLP, River, or real learner data is used.

- A: sparse title page; Browse stays in Vocabulary.
- B: full Browse below the title page.
- C: compact book masthead; full Browse beside preparation/evidence margin.

The bottom switcher changes `?variant=A|B|C`. Its state selector exposes current,
between-books, no candidates, unavailable analysis, updating counts, and all
accounted-for states. Search, checkbox, and paging reuse server-rendered Browse
responses. Dense counts and learner states are **illustrative fixture data**;
they do not describe this book or its frozen snapshot. Concordance remains the
shipped UI; its redesign belongs to other decision tickets.

Mutations/uploads are blocked by the fixture-only HTTP wrapper. Lifecycle
confirmations simulate navigation into the chooser; refresh restores fixtures.
No prototype code is imported by the production command. This branch must not
be merged. Planning only: do not promote a winner into production.

Design calibration: retain the actual compiled stylesheet, Commissioner and
Literata fonts, cool-paper semantic tokens, real shell and native disclosures.
Change composition, not visual identity. A keeps whitespace; B keeps book
identity dominant; C prioritizes the inventory. No alternative-book list while
a book is current; all switching goes through a deliberate chooser.

Captured views: [A](reading_workspace_prototype_assets/a-sparse.jpg),
[B](reading_workspace_prototype_assets/b-below-book.jpg),
[C](reading_workspace_prototype_assets/c-working-desk.jpg),
[compact C](reading_workspace_prototype_assets/c-compact.jpg).

Validation: full `make lint` passed (using the main checkout's existing Python
venv). Browser-driven checks exercised desktop and compact rendering, native
prefix submission, second-page results, and the identity link into Concordance
with an explicit return carrying the applied Browse query. These are throwaway
layout checks, not production acceptance evidence. Existing small-fixture tests
were not run against the deliberately expanded inventory.

Known prototype limits: simulated between-books uses the existing switch
chooser's candidates, so the still-current fixture book is omitted even after
the simulated End; production End must leave that book eligible To Read. The
hidden-books disclosure explains the lifecycle direction, not a working hidden
state implementation. The import form is visible but uploads are rejected.
Concordance fixture occurrences cover only selected sample identities, so some
illustrative Browse rows open an empty Concordance.

Verdict: the learner selected **C — Working desk** and confirmed navigation,
compact disclosure, and action hierarchy. The canonical decision lives only in
the [ticket resolution](https://github.com/justin-hayes/mouseion/issues/1571#issuecomment-6060437210).
The compact capture is exploratory: the final agreement keeps deck status and
Prepare/Download visible while collapsing supporting notes; this refinement is
recorded in the resolution, not implemented here. Accepted product documentation
and production code remain unchanged. Exceptional navigation/recovery is now a
separate [decision ticket](https://github.com/justin-hayes/mouseion/issues/1578).
