# Mouseion product design

This directory is the durable source of truth for Mouseion's cross-feature user
experience and reusable interface rules. It describes how accepted product
behavior is organized and presented to learners; it does not replace feature
specifications or architecture decision records.

## Document responsibilities

Use the narrowest durable artifact that owns the decision:

- [`../product.md`](../product.md) summarizes the present product and pipeline.
- [`../features/`](../features/) defines feature behavior, motivation, scope, and
  acceptance requirements.
- [`../adr/`](../adr/) records significant product-boundary and architecture
  decisions and their rationale.
- This directory defines current information architecture, workflow continuity,
  terminology, visual and interaction principles, and reusable UI rules.
- GitHub issues define bounded implementation work. Planning alternatives and
  unaccepted exploration remain outside the repository, as described by
  [`../documentation-governance.md`](../documentation-governance.md).

When documents disagree, follow the precedence in [`../../AGENTS.md`](../../AGENTS.md)
and surface a material conflict rather than silently choosing one.

## Index

### Direction

- [`principles.md`](principles.md) — project design priorities.
- [`experience-direction.md`](experience-direction.md) — desired product
  character: a digital scholarly reading desk.

### Source artifact

- [`redesign/`](redesign/README.md) — the dated "Lesepult" design handoff
  (December 2026) that the current frontend implements: the handoff plan
  ([`HANDOFF.md`](redesign/HANDOFF.md)), the token values
  ([`tokens.json`](redesign/tokens.json)) and the per-screen artboards
  (`designs/*.dc.html`, desktop, mobile and dark). It is kept as it was handed
  over and is not updated; the documents below describe the implemented
  design and take precedence where the code differs from the artboards.
- [`reading-all-languages/`](reading-all-languages/README.md) — the dated
  design handoff (December 2026) for one Reading page across every study
  language: the handoff plan ([`HANDOFF.md`](reading-all-languages/HANDOFF.md))
  and its mockups, kept as handed over. ADR 0155 records the decision, not
  yet implemented; the folder's README lists where it departs from the
  handoff.

### Product structure

- [`information-architecture.md`](information-architecture.md) — the shipped
  destinations (Reading, Study, Corpus, Catalog), the account menu and
  supporting pages, routes and per-language addresses.
- [`terminology.md`](terminology.md) — canonical learner-facing language.
- [`screen-inventory.md`](screen-inventory.md) — canonical screen goals,
  routes, transitions and states.
- [`roadmap.md`](roadmap.md) — historical record of the first design-system
  rollout, superseded by the Lesepult redesign; not a plan.

### Workflows

- [`workflows/acquisition-to-library.md`](workflows/acquisition-to-library.md) —
  Acquisition to Reading: Calibre push and Classical Add, preparation into
  Reading, Book detail and the KOReader Reading feed.
- [`workflows/book-analysis.md`](workflows/book-analysis.md) —
  the Book analysis lifecycle: the ensure-once analysis trigger, updates and
  recovery.
- [`../features/reading-workflow.md`](../features/reading-workflow.md) — shipped
  To Read, Current reading, Device-driven reading state and Read history.
- [`../features/vocabulary-browse-and-concordance.md`](../features/vocabulary-browse-and-concordance.md)
  — Corpus Vocabulary across Books, Book detail's word summary, Concordance and Sentence study.
- [`../features/study.md`](../features/study.md) — Study, the only vocabulary
  workflow.
- [`../features/devices.md`](../features/devices.md) — Devices & sync,
  KOReader and the Reading feed.
- [`../features/basic-poetry-support.md`](../features/basic-poetry-support.md)
  — accepted, implementation-pending source-line, attribution and explicit
  source-update contract; reusable presentation target in
  [`components.md`](components.md#accepted-source-line-presentation-target).
- [`workflows/study-languages.md`](workflows/study-languages.md)
  — how study languages are derived and how per-language addresses select one.
- [`workflows/learning-campaign.md`](workflows/learning-campaign.md) and
  [`workflows/catalog-sync.md`](workflows/catalog-sync.md) — retired stubs
  kept so links resolve; they describe no current behavior.

Additional workflow documents should be added only when a cross-screen journey
has durable rules that cannot be understood from the screen inventory and its
feature specification.

### Historical design evidence

- [`corpus-campaign-horizon-discovery.md`](corpus-campaign-horizon-discovery.md)
  preserves the discovery reasoning that preceded the frozen architecture. Its
  Corpus / Campaign / Reading Horizon learner model is superseded.

Historical evidence is not rewritten to resemble the accepted answer. Add a
short status note and a link to the canonical document when an assumption is
superseded.

### System

- [`design-system.md`](design-system.md) — the CSS build and the role of
  Tailwind and daisyUI, design tokens and dark mode, typography, sizes,
  responsive behavior, and accessibility foundations.
- [`components.md`](components.md) — the shared building blocks (header,
  account menu, activity pill, Status pill, Comprehension bar, step progress,
  empty state, ready notice) and the page patterns, with their content rules,
  variants, states, focus, keyboard, announcement and responsive contracts.

## Required workflow questions

Before changing a workflow, document or confirm:

1. What is the learner trying to accomplish?
2. What is the starting state and desired outcome?
3. What is the primary path?
4. What questions must each screen answer?
5. Which existing pattern should be reused?
6. What are the loading, empty, error, disabled, success, historical, and
   degraded states?
7. How does the workflow behave with a keyboard, assistive technology, a narrow
   viewport, delayed JavaScript, or failed enhancement?
8. Which feature document or ADR owns the underlying product behavior?

## Maintenance rules

Update the relevant design document when a frontend change:

- adds, removes, renames, or reorders a primary destination;
- changes an end-to-end workflow or the next action after a state transition;
- introduces or changes learner-facing terminology;
- introduces a reusable visual or interaction pattern;
- changes the meaning or presentation of status, progress, errors, empty states,
  or consequential actions;
- changes responsive or accessibility behavior shared by more than one screen.

Do not copy complete feature requirements into design documents. Link to the
owning feature or ADR and document only the cross-feature experience rule. When
an accepted design direction conflicts with a current contract, record the
mismatch explicitly and require planner/ADR reconciliation; do not silently
invent domain behavior or disguise the mismatch as copy. Keep shipped-state
claims synchronized with implementation, and label target design direction as
such until it ships. Do not use this directory for speculative mockups or
session notes.
