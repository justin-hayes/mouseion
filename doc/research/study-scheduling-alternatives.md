# Scheduling alternatives for an on-demand Study stream

**Research date:** 2026-12-07

**Question.** Study today schedules recognition cards as daily due queues
(see [Current Study, for reference](#current-study-for-reference)). What do
the primary literature, the source code of memory models, and shipped
products say about replacing the daily-due-queue *policy* with a stream the
learner pulls from, where each pull picks the best next item among reviews
and new words? Four sub-questions follow from that. (1) Which memory models
and pick-next policies exist, how do they treat new items versus reviews, and
when do they stop? (2) How do shipped products schedule? (3) Can meeting a
word while reading count as a review? (4) How does knowledge of a lemma
transfer to its other inflected forms and grammatical roles, and should
production cards such as cloze be interleaved with recognition cards? This is
research only: no design decisions for Mouseion.

**Method.** Four independent source reads, merged here. Every claim carries
the confidence tag of its original note. Tags:

- **[P]** primary text or code read this session (documents and source code
  at the pinned commits below; papers read in full or in the relevant
  sections).
- **[A]** abstract, catalog entry or publisher metadata only; nothing beyond
  the abstract is claimed.
- **[M]** from memory: recalled, not re-fetched. A lead to verify, not a
  citation.
- **[2]** secondhand: forum posts, a later paper's summary, an aggregator,
  an add-on author's statement.
- **UNVERIFIED** the source could not be retrieved or does not say.

Where a paper's claim comes from an abstract the tag is [A] even if the
original note called it "retrieved". Several papers were paywalled or
rate-limited (OUP *Applied Linguistics*, Cambridge, PubMed, ScienceDirect,
ACM, Crossref); those are [A] at best. Three papers were later read in full
and checked claim by claim (2026-12-07): Silva & Clahsen 2008 (the
*accepted manuscript* from repository.essex.ac.uk/271/, not the typeset
version; page numbers and any wording may differ from the published
article), Karpicke & Roediger 2008 (*Science* 319:966-968, published
version; the Supporting Online Material with N and methods was not read) and
Webb, Uchihara & Yanagisawa 2023 (*Language Teaching* 56(2):161-180 per the
paper's own "Cite this article" line; published, CC BY). Claims from memory
are collected in
the [Verification debt](#verification-debt) list, and none should be cited
before it is checked. Date of reads: 2026-12-07.

Source code, cloned or fetched on 2026-12-07:

| Repository | Commit |
| --- | --- |
| `open-spaced-repetition/fsrs-rs` | `e5d5a43b76df4fcc550247203ac53627d0720599` (2026-11-30) |
| `open-spaced-repetition/py-fsrs` | `cb8b14e5157d14e7f8e448be2e5cbb933197ff6c` (2026-11-29) |
| `open-spaced-repetition/srs-benchmark` | `57c0b0700c8a63cc7b68ffb9c8270271db8fd021` |
| `open-spaced-repetition/awesome-fsrs` wiki (the FSRS wiki's new home; `fsrs4anki.wiki` pages redirect there) | `3d7c3367becf19a078458780b74890ce2825b215` |
| `open-spaced-repetition/fsrs4anki` wiki | `01c6b1dd981ec8475ce2754e2c5f13e6e58e7403` |
| `maimemo/SSP-MMC` | `89a1423a8ac102cc85742f184177960c87837302` |
| `rddy/deeptutor` | `dfbf19a4a0cc2800404b4a74b246468e22263fa5` (README and a notebook only; the paper PDF was read separately) |
| `ankitects/anki` (main, 2026-12-07) | `725426cb317348e1406a35c9c9db1b0b413b8923` for the scheduler files in part 2. The `burying.rs` and `typeanswer.rs` reads in part 5 recorded no SHA; re-pin before citing. |
| `duolingo/halflife-regression` | `0041df0dcd436bf1b4aa7a17a020d9c670db70d8` (the form-aware note read the README at master with no SHA captured) |
| `LuteOrg/lute-v3` | `933d0840aede93b3999e6017ba7f5eba5e41206d` |

One source is Mouseion's own analysis of the Duolingo HLR traces (§4.7),
tagged **[own analysis, 2026-12-07]**; its scripts were run outside the
repository and are not kept.

Other sources are named where they are used: the Anki manual
(docs.ankiweb.net), supermemo.guru (Piotr Wozniak's wiki), vendor blogs and
FAQs (Duolingo, Math Academy, WaniKani, Clozemaster, Memrise), the LingQ,
Readlang and Clozemaster forums, and the papers cited in each part.

**Not reached.** Su et al. 2023 (TKDE), Novikoff et al. 2012 (PNAS), Mozer &
Lindsey 2016 and the Clement et al. bandit papers were not obtained. Also
not available as full text: Uchihara, Webb & Yanagisawa 2019 (*Language
Learning* 69(3); only an OSF supplement exists), Clahsen, Martzoukou &
Stavrakaki 2010, Webb 2005, Webb 2009 and Mondria & Wiersma 2004 (all
closed); the 2019 meta-analysis is known here only from its abstract and
from how Webb et al. 2023 describe it.
`help.supermemo.org` returned 403, LingQ's help centre did not load, and the
Readlang, Language Reactor and Memrise help pages are JS-only apps. No
first-party Lingvist or Glossika algorithm page was found. Search was limited
to what the tools could reach, so absence of a result is not proof of
absence.

## Current Study, for reference

Facts about Mouseion as built, for orientation only:

- **Memory model.** FSRS through go-fsrs v4 with default parameters, desired
  retention 0.9, and no optimiser
  ([`internal/study/scheduler.go`](../../internal/study/scheduler.go)).
- **Unit of memory.** One FSRS state per Study item (lemma + UPOS +
  discriminator), so all inflected forms of a lemma share one memory.
- **Selection.** Lexicographic tiers
  ([ADR 0156](../adr/0156-reading-driven-new-words.md)); reviews strictly
  before new-word batches of 10; 3 batches per day, with a backlog brake.
- **Reading.** Reading never changes Study progress (ADR 0156, decision 1).
- **Mature reviews** rotate Review contexts, preferring forms not yet shown
  ([ADR 0157](../adr/0157-mature-reviews-rotate-contexts.md)).
- **Card types.** Recognition only, two grades, no cloze
  ([Study](../features/study.md), out-of-scope list;
  [ADR 0029](../adr/0029-recognition-card-sentence-presentation.md) rejected
  cloze for the retired Prepared deck).
- **Grammatical roles** belong to Sentence study
  ([ADR 0110](../adr/0110-philological-reading-competence-boundary.md)).

## Answer

- **Memory models are interchangeable at the pull step.** FSRS computes
  retrievability R from stability S and elapsed time in closed form, and the
  stability gain of a successful review falls to about zero as R approaches
  1. So the value of a candidate review at the moment of a pull is
  computable. [P]
- **Published pick-next rules exist, but none is validated on a joint
  new-vs-review choice with real users.** The rules with a "pick next now"
  form are: nearest-to-threshold on predicted recall; the selection
  probability `(1 − m)/√q` (one RCT, about 50,000 learners); gain per unit
  time; and delta-of-future-recall (a small study). New-item introduction is
  in every case either a hard-coded rule (unseen first) or an emergent
  fallthrough (introduce when nothing is below threshold). [P]
- **The one result about pull-time new-item rates is a cliff.** Past a
  threshold rate, review backlog grows without bound and throughput
  collapses (theory plus one 15-minute MTurk session). [P]
- **No principled stopping rule for an endless stream was found.** Shipped
  products stop on a time target, an empty queue, or the end of a round. [P]
- **Incidental exposure as review has thin support.** One published system
  (Broccoli) models every exposure as a success, untested for its
  spaced-repetition layer. One product (Math Academy) credits fractional
  implicit repetitions along a hand-weighted graph, with a proprietary
  implementation. One lab study (Karpicke & Roediger 2008) found restudy
  after a first successful recall added nothing to one-week retention while
  continued retrieval added a lot, but for cued-recall word pairs, not
  reading. The 2023 meta-analysis of incidental learning covers only
  nearly-unknown words, not reinforcement of known ones. No fitted
  fractional-credit parameter was found. [P]/[A]
- **Transfer from a known lemma to its other forms is established for native
  readers and unsettled for L2 learners.** The one large first-party system
  (Duolingo) models each surface form with its feature bundle as a separate
  memory item. [P]/[A] Mouseion's own analysis of Duolingo traces found no
  detectable transfer from sibling-form practice (beginner, production,
  12 days). [own analysis]
- **Production practice has a larger per-item effect on both kinds of
  knowledge, at a time cost.** Products overwhelmingly keep a separate
  scheduling state per card type. No source gives a threshold of recognition
  strength before production pays off, or weights for crediting one card type
  from the other. [A]/[P]

## 1. Memory models and pick-next policies

### 1.1 Memory models

#### FSRS (DSR model)

Each card has three state variables: difficulty D in [1, 10], stability S,
and retrievability R, the recall probability at the current elapsed time. R
is computed from S and the elapsed time t, not stored. [P: awesome-fsrs wiki
`The-Algorithm.md`, `ABC-of-FSRS.md`]

FSRS descends from MaiMemo's DHP model. [P: wiki `The-Algorithm.md`]
Versions, per the same page:

- **v3 / v4 (17 parameters).** Forgetting curve R = (1 + t/(9S))⁻¹.
- **4.5.** A power curve with DECAY = −0.5 and FACTOR = 19/81.
- **5.** A same-day review rule and a different mean reversion for D.
- **6 (21 parameters).** The curve exponent w₂₀ is trainable:
  R(t, S) = (1 + factor·t/S)^(−w₂₀), with factor = 0.9^(−1/w₂₀) − 1. FSRS-6
  uses all same-day reviews.
- **7 (34 parameters; the wiki's newest).** Two stabilities, S_long and
  S_short, and a mixture of two forgetting curves. It accepts fractional-day
  intervals, and intervals are found iteratively rather than analytically.
  [P]

**Stability after a successful recall** is the formula that matters most for
a pull policy. Quoted from the v4 section, with SInc = S′/S:

S′ᵣ = S · (e^{w8} · (11−D) · S^{−w9} · (e^{w10(1−R)} − 1) · [w15 if Hard] ·
[w16 if Easy] + 1)

The wiki states four properties: SInc falls as D rises, falls as S rises
(saturation), rises as R falls, and is at least 1 for any success. [P: v4
section] FSRS-7 uses the same form, with S^{−w_{a+1}} and
e^{(1−R)·w_{a+2}} − 1. [P] py-fsrs (FSRS-6) implements the formula:
`_next_recall_stability`, `fsrs/scheduler.py:787-806` @cb8b14e. [P]

Read directly from the formula:

- At R → 1, e^{w10(1−R)} − 1 → 0, so SInc → 1. A review at near-perfect
  retrievability adds almost no stability, and a successful review at low R
  adds more.
- For late reviews S′ saturates at an upper limit that depends on the
  parameters. It does not grow linearly with delay, as in SM-2. [P: v4
  section, text beside the GeoGebra image]

**Lapses and difficulty.** v4 stability after a lapse is
S′f = w11 · D^{−w12} · ((S+1)^{w13} − 1) · e^{w14(1−R)}; py-fsrs also takes
the minimum with a same-day cap (`scheduler.py:768-785`). In FSRS-7 the lapse
formula has no D term and S′ ≤ S is enforced. [P] Difficulty in v4 and v5 is
D′ = D − w6(G−3) with mean reversion toward D₀(3) or D₀(4). FSRS-7 adds a
factor L = R + 0.1 on Again. [P]

**How parameters are fit.**

- The review log is grouped per card into sequences of (rating, interval),
  the DSR recurrence is run over each sequence with BPTT through the whole
  history, and the loss is binary cross-entropy between predicted R and the
  recall outcome (pass = 1, Again = 0), i.e. maximum likelihood. [P:
  awesome-fsrs `The-mechanism-of-optimization.md`]
- The srs-benchmark splits data with sklearn `TimeSeriesSplit` (train on
  older reviews, test on newer) and reports Log Loss, AUC and RMSE (bins).
  The data are about 10,000 Anki collections and 727M reviews. [P:
  srs-benchmark README @57c0b07]
- FSRS-7 fits all parameters jointly; earlier versions fit initial
  stabilities separately. A preset or deck split falls back to user-level
  parameters when it has too few reviews. [P]
- The srs-benchmark lists HLR, Ebisu v2, DASH (with MCM and ACT-R variants),
  SBD, GRU/LSTM, RWKV and others, and says FSRS-7 has lower log loss than
  FSRS-6 in time-series-split testing. The numeric ranking table was not
  extracted. [P]

**Reviews far from the target R.**

1. *Late review (R below target).* The wiki says "FSRS is also much better at
   scheduling cards that have been reviewed late". [P: `ABC-of-FSRS.md`]
2. *Early scheduling or high R.* SInc → 1; nothing breaks, the review is just
   worth little in the model's terms. [P by formula, derived]
3. *Time resolution.* Through FSRS-6, R is defined over integer-day
   intervals (py-fsrs computes R from `.days`, `scheduler.py:232-234`).
   FSRS-7 "can finally properly model the forgetting curve during same-day
   reviews, which no previous FSRS version was good at". [P: `The-Algorithm.md`
   FSRS-7 "Retrievability"]
4. *Training-data band.* The SBD preprint says training data "come from
   educational software where a scheduler decided the review intervals.
   Consequently, the data only cover a narrow band. A new scheduler searches
   the entire range, and the model has to extrapolate… The Lucas critique
   says that a model fit under one policy need not hold under another." [P:
   arXiv:2610.10548v1 §3.3] That is a claim about all such models, FSRS
   included. A pull policy would shift the distribution of R-at-review away
   from Anki-collected logs. No first-party FSRS document quantifies this.
   That FSRS's R-dependence is less reliable outside the trained band is [M].
5. *Which R to target depends on cost modelling.* Khajah et al. found
   practice near R = 0.40 best in simulation with no time cost [A].
   Eglington & Pavlik (2020) found that once recall time and failure-feedback
   time are included, the best threshold simulates at about 0.94, and an
   experiment supported 0.86 or above over lower thresholds [P: Discussion].
   In that model higher R means faster, cheaper trials.

#### Half-life regression (Settles & Meeder 2016) [P]

- p = 2^(−Δ/h), where Δ is the lag since last practice and h the half-life
  (§3, eq. 1). ĥ = 2^(Θ·x) (eq. 2), where x is a feature vector summarizing
  previous exposure. The §3.4 feature list was not read in detail; Reddy et
  al. 2017 describe HLR features as counts of attempts, correct and incorrect,
  plus item identity.
- Θ is fit by L2-regularized squared loss on (p, Δ, x) records. Each record
  is one session aggregate per student-word, not one trial ("a full
  lesson").
- Pimsleur and Leitner are special cases of eq. 2 with fixed weights.
- A six-week A/B test (about 1M Duolingo students), HLR versus Leitner: a
  slight rise in daily retention for overall activity and new lessons, and a
  significant *decrease* in practice-session retention, explained by students
  having practised "to keep the tree gold".
- Unlike FSRS, HLR has no difficulty state, and its stability does not depend
  on R at review.

#### Other models

- **DASH / generalized power law** (Lindsey et al. 2014; Mozer & Lindsey
  2016): logistic of ability, difficulty and log-count features of correct
  and total attempts in several time windows, with power-law decay. The exact
  form is in Reddy et al. 2017, Background eqs. 1-3 [P]. The abstract [A]
  reports +16.5% versus massed study and +10.0% versus one-size-fits-all
  spaced study in a middle-school course.
- **ACT-R style** (Pavlik & Anderson 2005) [A]: each practice adds a strength
  increment that decays as a power function of time, and "the decay rate for
  each presentation depends on the activation at the time of presentation".
  "This mechanism limits long-term benefits from further practice at higher
  levels of activation and produces the spacing effect." Conceptually the
  same as FSRS's low SInc at high R.
- **MCM** appears in Khajah et al. 2014 [A: abstract only], used with ACT-R
  to simulate review schedules. The expansion "multiscale context model" is
  [M].
- **Exponential forgetting with item difficulty and strength** (Reddy et al.
  2016): P[recall] = exp(−θ·d/s), tested on Mnemosyne logs (859,591
  interactions, 2,742 users) against IRT and logistic baselines. [P]

### 1.2 Pick-next policies

| Policy | Objective | Needs | "Pick next item now"? | New vs review? |
| --- | --- | --- | --- | --- |
| FSRS standard | Interval such that predicted R equals a fixed desired retention | DSR state per card | In principle: due = last review + interval(S, r); a threshold on R applied as a due date | No: separate daily new limit |
| FSRS CMRR / simulator | One global desired retention that minimizes workload / knowledge | Parameters, cost and rating stats, new per day, daily limits | Offline only | New per day is a fixed user input |
| SSP-MMC | Minimize expected cumulative review cost until half-life reaches a target | Markov memory model (difficulty, half-life) | Per-item interval lookup; no cross-item competition | No |
| Memorize | Minimize quadratic loss ½(1−m)² + ½q·u²; optimal reviewing rate u = q^(−½)(1−m) | Exponential or power-law forgetting, independent items | Samples review times per item; not selection | No (fixed set) |
| SELECT | Same loss, applied to per-session selection probability p = (1−m)/√q | Same as Memorize | Yes: an item-ranking rule within a session | Unseen first (manual rule) |
| Leitner Queue Network | Maximize throughput λ_out of mastered items under a review budget U | Exponential forgetting, static policy | Yes by construction: per review slot, review deck k with probability μ_k/(λ_ext+Σμ), else introduce a new item | Yes: the central subject |
| Deep RL (TRPO + GRU) | Maximize reward, e.g. expected number of items recalled | A simulator | Yes: "select the next item to review" | Not studied (n = 30 items, fixed) |
| Threshold (Lindsey / Khajah) | Choose the item with predicted recall nearest a threshold | Any recall predictor | Yes | Not handled |
| Efficiency threshold (Pavlik & Anderson 2008; Eglington & Pavlik 2020) | Maximize gain per unit time | Recall and time-cost model | Yes | Yes: introduce new items "when all other items are currently above the OET" |
| Delta-based (KARL) | Maximize p(recall at t+Δ \| study now) − p(recall at t+Δ \| no study) | A recall predictor that can be re-run with a hypothetical review | Yes | Not handled |

#### FSRS optimal retention and workload simulation [P]

- The wiki's "Optimal Retention" page (CMRR, Compute Minimum Recommended
  Retention) defines knowledge as Σ Rᵢ over learned cards and workload as
  minutes of study per day. Before Anki 24.04 the goal was to maximize
  knowledge; from 24.04 it minimizes workload / knowledge, found by Brent's
  method. The simulator's default target is `total_cost / total_memorized`
  over the learn span (`src/simulation.rs:568-585` @e5d5a43).
- The two forces: higher desired retention means shorter intervals and more
  reviews; lower means more forgetting and relearning. So workload has a
  minimum. The result is a *single global* number per user.

**Simulator scheduling logic** (`simulate_inner`, `src/simulation.rs:1820-2210`
@e5d5a43):

- Cards sit in a priority queue keyed `Reverse((effective_due_day, learn:
  bool, custom priority))`. Because `learn` is the second key and
  `false < true`, **on the same day reviews are processed before new cards**
  (`card_priority`, ~1926-1930; `CardPriority` at line 398). A review-priority
  callback can be supplied (`SimulatorConfig::with_review_priority`, ~654);
  the default is none.
- New cards are pre-created as `deck_size` cards whose `due` is
  `i / learn_limit` (~1900-1915): **new cards are released at a fixed
  `learn_limit` per day**.
- Limits: `learn_limit`, `review_limit`, `new_cards_ignore_review_limit` and
  `max_cost_perday` (seconds; default 1800.0). A card over a limit is pushed
  to the next day (~1983-2005).
- Rating probabilities and costs per state come from the user's history.

So FSRS's own optimizer treats new-card introduction as an exogenous
constant, not a decision variable.

**Cost ADR (adaptive desired retention)**: `src/cost_adr.rs` @e5d5a43. A
15-parameter policy that outputs a per-card, cost-conditioned desired
retention, trained with a population/generation-based search and compared
against a portfolio of 16 fixed desired-retention points. It is still an
interval policy. Only the README and constants were read, not the optimizer
body, and the reported results were not verified. [P: fsrs-rs README]

#### SSP-MMC (Ye, Su & Cao, KDD 2022)

- The abstract [A, via Semantic Scholar; ACM and maimemo.com returned 403 or
  empty] says it builds "a memory model with Markov property" and a scheduler
  "guaranteed to minimize the review cost by a stochastic shortest path
  algorithm", reports a 12.6% improvement over the state of the art, and says
  the scheduler is deployed in MaiMemo. Whether that improvement holds against
  FSRS was **not verified**.
- The algorithm was read from the authors' C++ (`algo/main.cpp` @89a1423)
  [P]. State is (difficulty d in 1..18, half-life h on a log grid, base 1.05,
  indices −30 to 122). The action is the next interval, from 1 day up to the
  interval where R = 0.3. Costs: `recall_cost = 3.0`, `forget_cost = 9.0`.
  Value iteration (up to 200,000 iterations, stopping at diff < 0.1)
  computes the minimum expected cost-to-go to the top half-life index. The
  half-life update uses fitted equations of the form
  h·(1 + e^3.81·d^−0.534·h^−0.127·(1−p)^0.97) on recall and a power-law drop
  on forgetting.
- It optimizes one item's cost to reach a target half-life and outputs a
  table `interval(d, h)`. It does not compare items and has no notion of new
  items. The FSRS wiki states the same lineage. [P]

#### Memorize (Tabibian et al. 2019, PNAS; read as arXiv:1712.01856v2) [P]

- Spaced repetition as a marked temporal point process with stochastic
  differential equations with jumps. Memory: R(t) = exp(−n(t)·Δ) with item
  forgetting rate n(t); recall multiplies n by (1−α), failure by (1+β).
- Loss ℓ = ½(1−m(t))² + ½·q·u(t)². Theorem 4: the optimal reviewing
  intensity is u*(t) = q^(−½)(1−m(t)). For multiple items (Theorem 5) the
  independence assumption gives one independent copy per item.
- The loss "does not directly place a hard constraint on number of reviews",
  so total daily workload is not controlled. The item set is fixed, items are
  assumed not to interact, and a *rate* is optimized, so the learner's actual
  session is unconstrained. Non-quadratic losses and large interventional
  experiments are listed as future work.

#### SELECT (Upadhyay et al. 2021, npj Sci Learn 6:26) [P]

The item most relevant to "pull one next".

- RCT of about 50,700 learners of a German driver's-permit app, Dec 2019 to
  Jul 2020. Arms: 'select' (n = 10,151), 'difficulty' (n = 34,029, circular
  easier-first order) and 'random' (n = 13,600); about 16.75M answers to
  about 1,900 questions in about 628,000 sessions.
- SELECT chooses which questions enter a session, while the learner chooses
  when and for how long to study. The optimal selection probability is
  p*ᵢ(t) = q^(−½)(1 − mᵢ(t)) (Eq. 2). In the trial "the app presents
  questions according the order given by the selection probability and the
  user chooses the size of the study session".
- In the 'select' arm, "as long as there were questions that the learner has
  not reviewed at least once, these were chosen first in order of initial
  difficulty, i.e., easier question first". **New-item introduction was a
  hard-coded priority rule, not an output of the optimization.**
- Results: median normalized empirical forgetting rate about 48% lower than
  random and about 40% lower than difficulty; about 69% longer remembered
  (abstract). Select learners were 50.6% more likely (median) to return
  within 4-7 days than random, but more likely to quit in the first two days.
- The memory model is an exponential curve with a half-life regression
  variant, not FSRS. The authors note the results are for paired-associate
  like question banks and one population.

#### Leitner Queue Network (Reddy, Labutov, Banerjee & Joachims 2016, arXiv:1602.07032v2) [P]

- A Leitner system as a queueing network. New items enter deck 1 at rate
  λ_ext chosen by the scheduler. Review instants are a Poisson process of
  rate U (the review frequency budget): λ_ext + Σ_k μ_k ≤ U. The objective is
  λ_out, the long-run rate of items leaving the last deck ("mastered").
- The general state-dependent scheduler is called intractable ("the state
  space of the system is very high dimensional"). The paper restricts to
  **static** policies: "for each review instance, with probability
  μ_k/(λ_ext + Σ_k μ_k), we review the oldest item in deck k; else, we
  introduce a new item." That is a pull-time randomized rule where each pull
  is either a review of deck k or a new introduction.
- Headline result: a **phase transition**. For a fixed review schedule there
  is a threshold λ_t. Past it, deck 1 accumulates an unbounded backlog and
  throughput "goes to 0". Simulation and an MTurk experiment (77,034 logs,
  331 users, 446 items, 15-minute sessions) reproduced the predicted shape.
  The mean-recall approximation gives a conservative lower bound on the
  threshold.
- Limits: a heuristic approximation; exponential forgetting with one global
  difficulty θ; review rates μ_k ∝ 1/k in the MTurk experiment; one 15-minute
  session, so only short-horizon behaviour was tested.

#### Deep RL (Reddy, Levine & Dragan 2017, workshop paper) [P]

A POMDP whose action is which of n items to show, observation is binary
recall, and reward is Σᵢ P[Zᵢ = 1 | s] (or its log). TRPO with a GRU policy,
trained on simulators from three memory models (EFC, HLR, GPL). n = 30 items,
T = 200 steps, 5 s per step; the item set is fixed. Results are competitive
with Leitner and a SuperMemo SM-3 variant, better on the GPL student, mixed
on EFC and HLR, and worse than THRESHOLD, which has oracle access to latent
parameters and is treated as a rough upper bound. Simulation only; the
authors say training from scratch on real students is infeasible. **No human
evidence.**

#### Threshold, myopic and greedy policies

- **Lindsey et al. 2014** [A]: personalized review with ACT-R plus
  individual-difference inference. The policy (**[M]**: the paper was not
  read) re-presents items with predicted recall below a threshold τ. Nioche
  et al. 2021 describe it: "it employs a threshold τ such that it presents
  the user with any item for which the predicted probability of recall falls
  below the threshold set… No planning is implemented." [P: arXiv:2102.04174
  related work]
- **Khajah, Lindsey & Mozer 2014** [A]: two heuristics near-optimal in
  ACT-R and MCM simulation: review material from μ weeks back, and review
  material whose predicted strength is closest to a threshold. Eglington &
  Pavlik report the best threshold in Khajah's simulations was
  P(recall) ≈ 0.40. [P: Eglington, Intro]
- **Hunziker et al. 2019** (arXiv:1805.08322v4) [P: abstract and
  introduction; body not read]: teaching multiple concepts to a forgetful
  learner. At each step the teacher picks one concept adaptively; a surrogate
  objective gives greedy performance bounds under two data-dependent
  properties, and the stochastic optimal policy is NP-hard in general.
  Nioche summarizes that "a myopic planner should perform at least as well as
  a non-myopic one" in this context. [P]
- **Nioche et al. 2021** [P: abstract and related work]: model-based POMDP
  planning with online fitting of an item-specific exponential forgetting
  model; N = 53 controlled study versus Leitner.
- **Eglington & Pavlik 2020** (npj Sci Learn 5:15) [P]: the clearest
  published statement of gain per unit time as the selection criterion. The
  efficiency of a trial is "the gain in retrievability at some final test
  divided by the time cost of the current practice", and "will vary as
  practice accumulates… depending on the number of prior practice attempts
  and their temporal spacing". Pavlik & Anderson 2008 [A] describe an
  algorithm that "dynamically maximizes learning by determining for each item
  when the balance between increasing temporal spacing… and decreasing
  temporal spacing… means that the item is at the spacing interval where
  long-term gain per unit of practice time is maximal".
- **KARL** (Shu et al. 2024, arXiv:2402.12291) [P]: the delta score is
  p_{t′}(f | study f at t) − p_{t′}(f | no study at t), computed by re-running
  the model as if the review had happened. The paper says threshold policies
  "will not schedule flashcards that KAR3L predicts a student cannot recall
  or forgot (i.e. predicted recall of 0)". In a small user study (27 users, 32
  six-day paths) KARL + Δ maintained accuracy and reduced recall time versus
  FSRS: a single small study.

#### Bandit formulations

Reddy 2017's related work mentions contextual-bandit tutor selection; it
could not be traced to a primary source. Nioche 2021 says Clement and
colleagues framed teaching as a multi-armed bandit [A: search snippet only];
that line (ZPDES-style) selects *activities*, not spaced reviews. No primary
bandit formulation of review-versus-new choice in a spaced-repetition memory
model was found. Two 2026 arXiv preprints (2608.11245, balancing new
knowledge against reinforcement on 23M records; 2608.17530, SM-2 for LLM
continual pre-training) surfaced as abstracts only; they were not evaluated
and are not relied on.

### 1.3 New versus review, and new-item cost

1. **A throughput cliff.** Reddy et al. 2016 prove, then confirm in an MTurk
   experiment, that raising the new-item rate past a threshold makes backlog
   grow without bound and learning rate collapse. The threshold depends on
   the review budget U and the schedule, so in a pull setting the rate of new
   pulls is the dangerous parameter. [P]
2. **Introduction as the fallthrough of a threshold rule.** Eglington &
   Pavlik: "The OET method also includes a natural mechanism for the critical
   issue of when to introduce new items—when all other items are currently
   above the OET." They practise "whichever item is nearest but < 0.90 recall
   probability". [P: Discussion, Methods] Neither they nor Pavlik & Anderson
   give a worked value function for a first exposure beyond the model's
   initial state (**[M]** whether either assigns one).
3. **A hard-coded "unseen first" rule** is the other common choice (SELECT's
   deployment). [P]
4. **Anki / FSRS take new-per-day as an independent user parameter.** The
   simulator takes `learn_limit` as input and does not optimize it; optimal
   retention is computed given a fixed new-card rate. [P]
5. **Interference.** Eglington & Pavlik remark that "in high OET conditions,
   there is likely to be less interference, because new items are gradually
   introduced": speculation, untested. [P]

**How the future workload of a new item is estimated (code).**
`WorkloadEstimator` in `fsrs-rs/src/simulation.rs` @e5d5a43 (struct at line
1169; `precompute_cost_matrix` ~1262-1335; `evaluate_new_card_cost`
1341-1376; `expected_workload` 1479-1489). [P]

- A state grid over (S, D, t): S log-spaced up to a midpoint and linear after
  (up to 365), D on a 0.3-step grid, t from 0 to `learn_span`.
- Backward dynamic programming for t = T−1 down to 0. For each (S, D) it takes
  the interval the policy would pick at the desired retention
  (`next_interval_with_fsrs`, rounded, at least 1 day), computes R at that
  interval, and weights Again by 1−R and Hard/Good/Easy by
  R · `review_rating_prob`. Cost(s, d, t) = Σ rating prob · (review cost for
  that rating + Cost(s′, d′, t + interval)), with review costs from
  `state_rating_costs[REVIEW]` in seconds.
- `evaluate_new_card_cost(w, first_rating_probs, due)` sums over the four
  possible first ratings (initial S and D, first interval, learning-state
  cost, weighted by `first_rating_prob`). It returns the **expected total
  study seconds from the new card's first rating to the end of the horizon**.
  `expected_workload` calls it with `due = 0`;
  `expected_workload_with_existing_cards` adds in-flight cards and
  not-yet-introduced cards (S = −∞, costed as new cards with
  `due = i / learn_limit`).
- **Assumptions.** Each review occurs exactly at its scheduled interval, so R
  at every review equals the desired retention up to rounding to whole days.
  A pull policy that reviews at other R is not represented. Per-card
  parameters in `existing_cards` are ignored: "This function always uses the
  provided global `parameters` slice."

### 1.4 When to stop

Nothing found gives a principled stopping rule for an endless pull stream.
What exists:

1. **Efficiency falls as the pool depletes.** Eglington & Pavlik show the
   value of a trial is gain divided by time, which varies as practice
   accumulates [P]. Stopping when the maximum efficiency drops below an
   opportunity cost is a natural reading, but the paper does not state it and
   uses a fixed 22-minute session. That stopping-rule reading is [M].
2. **Marginal return of repeated retrieval inside one session.** Rawson &
   Dunlosky 2011 [A]: initial-learning criterion (1-4 correct recalls) and
   relearning (1-5 later sessions) were "subadditive, such that the effects
   of initial learning criterion were strong prior to relearning but then
   diminished as relearning increased"; they prescribe 3 correct recalls
   initially, then 3 relearning sessions widely spaced. Karpicke & Roediger
   2008 [P: Table 1, Fig. 2, Discussion] show that dropping items from
   *testing* after a first successful recall hurts delayed recall (36% and
   33% recalled after one week, against about 80% when retrieval continued),
   while dropping them from *restudy* does not. The paper's own argument is
   about this stopping decision: "eliminating those items from repeated
   retrieval practice greatly reduces long-term retention". Both use
   fixed-length lab materials (40 Swahili-English pairs).
3. **Within the model.** SInc → 1 as R → 1 (§1.1), so a second review soon
   after the first adds little modelled stability. FSRS-6 and 7 treat
   same-day reviews separately (`S′ = S · e^{w17·(G−3+w18)} · S^{−w19}` in
   FSRS-6; py-fsrs `_short_term_stability`, `scheduler.py:699-716`). [P]
4. **Backlog and workload.** The Leitner Queue Network phase transition is
   the closest formal treatment of *long-run* diminishing returns from
   over-introducing, as opposed to within-session returns. The FSRS simulator
   caps cost per day with `max_cost_perday` (default 1800 s): a user budget,
   not a derived stopping point. [P]
5. **Engagement side effects.** SELECT raised return rates but also early
   quits in the first two days; HLR lowered practice-session retention. Both
   are behavioural, not memory, results. No evidence on session fatigue per
   se. [P]
6. Nothing on session length for review of already-known words specifically.
   The time-cost work (Pavlik & Anderson 2008 [A]; Eglington & Pavlik 2020
   [P]) is nearest.

### 1.5 Implications for an on-demand stream (facts, not decisions)

- Rules with published support that map to "pick next now": nearest-to-
  threshold on predicted R (Lindsey, Khajah, Eglington); `(1−m)/√q`
  (SELECT, one RCT, n ≈ 50k); gain per unit time (Pavlik & Anderson;
  Eglington & Pavlik; simulation plus an MTurk experiment); delta of future
  recall (KARL; small study). Only the first three have a track record beyond
  one paper.
- No published policy jointly and optimally chooses new versus review under a
  learned memory model with real-user validation. The closest are Reddy
  2016's static randomized rule and Eglington & Pavlik's fallthrough rule.
- FSRS can score a candidate review at pull time. R(t) is closed-form from
  (S, D, elapsed time), SInc as a function of R is closed-form and monotone,
  and `WorkloadEstimator` gives the expected total cost of a new card under
  on-schedule reviews, with the on-schedule assumption above.
- Reviews at R far from the target stay defined in the formulas, but no
  first-party calibration measurement at those R was found.
- Lemma-level "which words appear in the text I am about to read" is
  Broccoli's problem setting (part 3).

## 2. How products schedule

Duolingo, Math Academy, SuperMemo, Anki, the reading tools, WaniKani and
Clozemaster, from vendor documents, authors' own writing and pinned source.
Evidence is [P] unless tagged.

### Duolingo

- **Half-life regression (2016).** The student model tracks stats for "every
  word we've ever taught you" and predicts p = 2^(−Δ/h). "The best time to
  practice is when you are on the verge of forgetting (in other words, when ∆
  and h are close)." Predictions feed per-skill strength meters; the user is
  told "Once the meter slips to half-full… you know it's time to practice",
  taps a skill to see their weakest words and does a custom session, or taps
  "Practice Weak Skills". This is a **pull model with no due dates**: the
  system exposes a per-item recall probability and the user decides when to
  practise. [blog.duolingo.com/how-we-learn-how-you-learn/]
- HLR strength meters versus the old Leitner meters: +9.5% daily retention
  for practice sessions, +1.7% for lessons, +12% for overall activity. The
  first meters (2012) were Leitner-style (double the half-life on success,
  halve it on failure).
- The dataset README documents `delta` (seconds since the word was last
  seen) and `history_seen` / `history_correct`; records are per
  lesson/practice session, per word, with the proportion recalled.
  [duolingo/halflife-regression @0041df0]
- **Birdbrain (2020).** Estimates learner ability and exercise difficulty to
  predict whether a learner will get an exercise right; it "complements our
  other personalization system [HLR] that figures out how well a learner
  knows each particular word". Its output feeds the "Session Generator",
  which "crafts lessons from a wide pool of prospective exercises". About 20%
  of lessons were personalized in October 2020. New-versus-review mixing
  inside a session is not described.
- **Practice tab (2026-02-18).** On demand by type: Mistakes, Words, Speak,
  Listen; free on iOS and Android. How "recommended words" are chosen is not
  documented; whether it still uses HLR is **UNVERIFIED**.
- Not found: any first-party post on backlog after absence, or on implicit
  review from non-practice exposure.

### Math Academy

- **FIRe (Fractional Implicit Repetition)** (Skycak, justinmath.com HSRS
  article). A successful repetition on an advanced topic "flows backward" and
  credits the simpler topics it encompasses, weighted by the fraction of the
  simpler topic exercised; a failure flows forward and penalizes dependent
  topics. Credit is discounted because implicit repetitions "are often too
  early to count for full credit towards the next repetition". **Spaced
  Repetition Compression** "minimizes the number of reviews by choosing
  reviews and new lessons whose implicit repetitions knock out other due
  reviews (like dominoes)". The article says "While the specific
  implementation is proprietary". The encompassing weights are set by hand,
  on direct and key prerequisite edges. It is the only product here that
  systematically counts implicit exposure as review.
- **Behaviour** (mathacademy.com/faq, how-it-works). Students pick from "a
  set of learning tasks … which will range over a variety of topics, task
  type, and XP" (third-party posts say five choices a day; not first-party).
  The stop signal is a **daily XP goal** (recommended 20-40 XP per day, 3-5
  days per week; about 1 XP = 1 minute). Reviews are rare because "we're
  often able to knock them out implicitly". Quizzes about every 150 XP
  trigger reviews for wrong answers; a failed lesson is "served up again
  within a few days".
- **Absence.** The XP target is adjustable and the "student never loses their
  XP". After a long absence, Skycak (a first-party author comment) writes
  that without compression the "student will get absolutely crushed by a
  tsunami of review"; after 2-3 months off, "we just recommend they take a
  new diagnostic to refresh their knowledge profile", which "peels back their
  'knowledge frontier'". The backlog is not paid down; the learner is
  re-assessed.
- UNVERIFIED: the exact new-lesson versus review ratio rule (not published).

### SuperMemo (Piotr Wozniak, supermemo.guru)

- **Priority queue**: "an ordered sequence of pieces of knowledge sorted by
  their priority"; in incremental reading, "the dynamics of knowledge
  priority … is similar to the dynamics of knowledge stability in human
  memory".
- **Overload**: "the excess of the outstanding learning material in
  comparison to student's learning capacity. In incremental reading, overload
  is natural".
- **Postpone**: "reschedule outstanding repetitions to later dates with
  minimum cost to the retention of high-priority material".
  **Auto-postpone** "postpones the review of lower priority material (e.g.
  when running out of time)… delays for top priority material are minimized"
  (wiki last edited 2018-04-04). **Mercy** spreads outstanding repetitions
  into the future and also lets the learner work ahead (proposed by Andrzej
  Horodenski, 1992).
- **Mid-interval repetition** is a repetition "ahead of the optimum moment";
  **subset review** can evoke the spacing effect, "so only outstanding items"
  should be reviewed if the goal is retention.
- **Incremental reading** is a "funnel of knowledge": articles become
  extracts, then cloze deletions, then spaced repetition, in a priority-
  ordered queue (edited 2026-08-27).
- So SuperMemo is **still due-date based**, but responds to overload with
  priority-ordered postponement rather than a fixed quota.
- UNVERIFIED (`help.supermemo.org` returned 403): the exact auto-postpone
  algorithm, and whether reading a related extract counts as repetition of a
  linked item.

### Anki (manual and source @725426c)

- **A due queue with daily caps.** "New cards/day"; "If you study fewer than
  the limit, or miss a day, the next day the counts will be back to their
  original setting" (no carry-over). "Maximum reviews/day" "can save you from
  a heart attack when returning to Anki after taking a week off". By default
  the review limit also applies to new cards ("New cards ignore review
  limit" is optional). The manual advises: "If you have a backlog of overdue
  review cards… stop introducing new cards until you catch up". Study
  continues "until the cards to be shown for the day have run out", then a
  congratulations screen.
- **New costs future reviews.** "If you are consistently learning 20 new
  cards a day, you can expect your daily reviews to be roughly about 200
  cards/day."
- **Mix.** The New/review order option is mix, new first, or new after
  reviews. "Mix" is `Intersperser`, which spreads the shorter list evenly
  through the longer by length ratio: a static interleave, not an adaptive
  choice at each pull (`intersperser.rs`, `queue/builder/mod.rs`). Gather
  order is fixed: intraday learning, interday learning, review, then new.
- **Backlog and order.** Default "Due date, then random", oldest first: "no
  cards will be left waiting indefinitely, but … if you introduce new cards,
  their reviews won't appear until you've gotten through your backlog".
  Answering a late card "factors in that delay". With FSRS, review order can
  be ascending retrievability, recommended for large backlogs.
- **Pull tools.** Custom Study and filtered decks raise today's limits,
  review ahead, review forgotten cards, or preview new cards. "Review ahead"
  accounts for how early the review is but "is not appropriate for repeated
  use". A user-described pattern splits "just due" from "over due" and studies
  the backlog like new cards, a fixed number per day.
- **Load shaping.** FSRS reschedule-on-change is off by default because it
  "will often result in a large number of cards becoming due". **Easy Days**:
  after the interval is computed it is "adjusted by a small amount to change
  the due date", so it only shifts future intervals. The **load balancer**
  (`load_balancer.rs`) picks among days in the fuzz range, weighted toward
  days with fewer reviews: Normal 1.0, Reduced 0.5, Minimum 0.0001 weights,
  siblings pushed apart, maximum balanced interval 90 days. That these
  shipped in Anki 24.11 comes from the FSRS Helper add-on author's reply on
  the add-on's AnkiWeb page: [2]; not confirmed in release notes.
- **No implicit review.** Anki has no concept of incidental exposure.
  Burying siblings only prevents same-day duplicates.

### Reading-based tools

- **LingQ.** No first-party help page was read. Official forum evidence (user
  posts and replies, not staff statements): "LingQ's current design
  automatically moves untouched words to 'known' when finishing a lesson"
  (2023-11-18); a toggle exists only for page turn, not for finish lesson.
  [2: forum.lingq.com/t/finish-lesson-why-assume-un-clicked-words-are-known/110052]
  So exposure (reading past a word without clicking it) is treated as
  evidence of knowing, at an explicit page or lesson boundary. The thread
  reports the cost: inflated known counts, and "impossible to undo".
  UNVERIFIED: LingQ's official status descriptions and whether status changes
  feed a scheduled review.
- **Lute v3** (reading only; no scheduling). `mark_page_read(bookid,
  pagenum, mark_rest_as_known)` can call `set_unknowns_to_known`, creating
  Terms at status Well-Known for words still at status 0
  (`lute/read/service.py` L83-119, `routes.py` L99-108 @933d084). `routes.py`
  L213-214 and L233-234 move status 0 to 1; the surrounding handlers were not
  read, so that trigger is UNVERIFIED.
- **Readlang, Language Reactor**: UNVERIFIED. A search snippet of
  readlang.com says translated words "are saved and you can practice them
  with flashcards whenever you want" [2], which suggests an on-demand pull,
  but the rule is undocumented in what was readable.

### WaniKani, Clozemaster, Memrise, Lingvist

- **WaniKani** (Tofugu "SRS Stages"). Nine fixed stages (Apprentice 1-2 at 4 h
  and 8 h, then 1 d, 2 d, 1 wk, 2 wk, 1 mo, 4 mo, then Burned); review times
  are "rounded down to the beginning of the hour". Due-date based; lessons
  unlock when prerequisites reach Guru and are self-paced. Vacation mode and
  lesson-batch behaviour: UNVERIFIED (pages 404'd). No implicit review.
- **Clozemaster** (FAQ). **Play**: "new sentences. Some sentences you've
  already seen that are ready for review are also included with each round.
  As many as 5 ready-for-review sentences are randomly selected by default"
  (Pro can set zero). **Review**: only ready-for-review sentences. Fixed
  intervals of 1, 10, 30 and 180 days by consecutive-correct count. An
  on-demand, round-based stream with a fixed cap on reviews per round; no
  backlog message in the FAQ read.
- **Memrise**: a fixed ladder of 4 h, 12 h, 24 h, 6 d, 12 d, 48 d, 96 d,
  6 months, with a wrong answer returning the item to the first interval
  (support article, Aug 2024). Separate recognition/production tracks are not
  described.
- **Lingvist**: UNVERIFIED. No first-party algorithm page loaded.

### Comparison

| Product | Due dates vs on-demand | New/review balance | Backlog after absence | Stop signal | Implicit/incidental review |
| --- | --- | --- | --- | --- | --- |
| Duolingo (HLR / Birdbrain) | Pull. Per-word recall estimate drives strength meters and "weakest words" practice; no due queue | Not documented | No backlog concept; meters just decay. Not documented beyond that | None documented for Practice; the lesson ends. Daily goal/streak is outside what was read | Not documented. Each word in a lesson updates its student-model stats (`session_seen/correct` in the dataset) |
| Math Academy | Server picks a set of tasks; learner chooses among them. Due reviews are delivered inside it | Compression picks lessons and reviews whose implicit credit clears other due reviews; exact ratio proprietary | Re-diagnose and peel back the "knowledge frontier" instead of paying a backlog | Daily XP goal (about 1 XP = 1 min) | Yes, core: FIRe fractional credit flows down the encompassing graph, penalties flow up |
| SuperMemo | Due dates ("outstanding repetitions") plus a priority queue | Learner-driven; priority decides order | Auto-postpone / Postpone / Mercy push lower-priority items out; overload is expected | Not documented on the wiki pages read | Not documented (UNVERIFIED) |
| Anki (SM-2 and FSRS) | Due dates + daily caps; Custom Study / filtered decks for pull | Static ratio via Intersperser or new-first/last; new costs about 10 future reviews each | Review cap hides excess; oldest-first default; FSRS sorts by retrievability; late answers factor in the delay | Queue empty, then "congratulations" | None |
| LingQ | Not a scheduler in what was read; status-based | n/a | n/a | "Finish lesson" button | Yes: untouched words become Known on page turn (optional) or on finish lesson [2] |
| Lute | No scheduling; status-based | n/a | n/a | "Mark page read" | Optional: rest-as-known on page done; opening a word moves status 0 to 1 (trigger UNVERIFIED) |
| WaniKani | Due dates (fixed 9-stage SRS) | Lessons gated by prerequisites reaching Guru; no daily quota in the page read | Reviews accumulate; vacation mode not verified | Review queue empty | None |
| Clozemaster | On-demand rounds; reviews are due-gated | Up to 5 due reviews per Play round by default (Pro can change); Review mode is review-only | Not documented | Round ends | None |
| Readlang / Language Reactor / Memrise / Lingvist | UNVERIFIED | UNVERIFIED | UNVERIFIED | UNVERIFIED | UNVERIFIED |

### Patterns (observations only)

1. **Per-item recall probability is the shared primitive** behind the
   on-demand cases (Duolingo HLR, Anki FSRS retrievability sorting). Ranking
   by it makes a due date unnecessary for selection. Anki added it only as a
   review sort order, not as a stream.
2. **New-versus-review mixing is mostly static**: Anki interleaves by length
   ratio, Clozemaster caps due reviews per round, Math Academy's choice is
   proprietary. No first-party per-pull adaptive new-versus-review decision
   was found, apart from Birdbrain on difficulty.
3. **Backlog handling falls into four strategies:** cap and hide (Anki),
   priority postponement (SuperMemo), re-diagnose and peel back (Math
   Academy), and no backlog because selection is pull-based (Duolingo).
4. **New items create future review load** (about 10 reviews per new card per
   day at steady state, per Anki's manual); Math Academy compresses reviews
   through implicit credit instead.
5. **Stop signals are time-based or queue-based, not stream-based:** an XP
   target, an empty queue, the end of a lesson or round, or a manual finish
   button.
6. **Load-shaping features** (Easy Days, load balancer) shift future due
   dates and apply only to due-date schedulers.

## 3. Incidental exposure from reading as review

Gathered from parts 1 and 2, plus the primary research found for this
question. The primary academic basis is thin.

**Systems that credit exposure.**

- **Broccoli** (Aydin, Klein, Miribel & West, WWW 2020, arXiv:2104.07941) [P]
  is the closest published match. Words in text the user is already reading
  are translated inline. Strength is SuperMemo-style: R = 2^(−t/H), and on a
  "successful revision" H ← γH with γ = a·H^(−b)·c^(−R) + d, "based on
  SuperMemo's empirically fitted values".
  - On crediting exposure (§4.1): "In conventional spaced-repetition
    paradigms… it is explicitly observed whether a revision was successful or
    not… whereas in Broccoli this is not the case: we do not know if the user
    understood a translation in context. To circumvent this issue, we may
    simply model every exposure as successful. Although this is not true, it
    is not a problem in practice because all lemmas are affected equally by
    this simplification." That is **full-credit binary success, an
    acknowledged simplification, untested**.
  - Selection (§4.3): P = R + G − R·G, where G is a language-model
    "guessability" of the word in context, treated as independent of R.
    Priority = P · γ, and the k highest are chosen greedily.
  - Result: in a user study with one learning section between two
    table-based sections, Broccoli gave better short-term retention than
    table-based learning. In long-term tests (1-4 weeks, no revision between)
    it was "not significantly different" from the table conditions, at about
    30% correct against 20% chance. Those tests had no spaced revision, so the
    spaced-repetition layer was **not evaluated**.
  - Feasibility on Wikipedia and fiction: with high frequency coverage,
    lemmas are "typically (90% of the time) encountered at least every 10
    days", and any text contains many lemmas the tutor wants to revise. The
    constraint is that "the tutoring algorithm's natural rhythm [is] hampered
    by infrequently occurring words".
- **Math Academy FIRe** (part 2) [P]: fractional implicit credit along a
  hand-weighted encompassing graph, discounted when too early, proprietary.
  No first-party evidence of its accuracy; the knowledge components are
  topics, not words.
- **LingQ and Lute** (part 2): binary, status-based, applied at page or
  lesson boundaries; they do not schedule reviews. In LingQ's case [2].
- **Anki** has no incidental exposure; its manual warns that reviewing early
  earns little interval growth ("a card due tomorrow with a one day interval
  will remain due tomorrow if reviewed early").

**Evidence on what exposure is worth.**

- **Retrieval versus re-exposure.** Karpicke & Roediger 2008 (*Science*
  319:966-968) [P: abstract, Table 1, Fig. 2, Discussion]. Design: 40
  Swahili-English pairs (e.g. mashua-boat); every student studied and was
  tested (cued recall, mashua-?) until a pair was recalled once. After that,
  pairs were (ST) kept in both study and test, (SNT) dropped from study only,
  (STN) dropped from test only, or (SNTN) dropped from both. All four
  conditions had identical learning curves and predicted about 50% recall.
  One week later, final recall was about 80% in ST and SNT and 36% and 33%
  in STN and SNTN; the paper reports d = 4.03 for the pooled contrast,
  with non-overlapping score ranges (10-60% against 63-95%). The abstract's
  "repeated studying after learning had no effect on delayed recall, but
  repeated testing produced a large positive effect" is accurate. Three
  limits matter here. (a) The effect is for pairs *already recalled once*;
  the paper says nothing about the value of exposure to a word never yet
  retrieved. (b) The "study" trials re-presented a pair with its answer
  rather than a word in a reading context, and the criterion and final test
  were cued *recall*, not recognition. (c) Sample size and the exact
  procedure are in the Supporting Online Material, which was not read. That a
  rating-free reading encounter behaves like a restudy trial rather than a
  test trial is the survey's inference, not a result of the paper (the paper
  itself says further research is needed to generalise to other materials).
- **Incidental learning from reading is real but modest per exposure.**
  Uchihara, Webb & Yanagisawa 2019 (*Language Learning*) [A]: a meta-analysis
  of 45 effect sizes from 26 studies (N = 1,918) finds r = .34 between number
  of encounters and incidental learning, with moderators including spaced
  learning, engagement, learner vocabulary knowledge and test format. The
  full text is not available; the 2023 paper confirms only that the 2019
  analysis concerned repetition ("The effects of repetition on incidental
  vocabulary learning"), that its spaced/massed definition was reused, that
  older learners made better use of frequency effects, and that pseudoword
  targets produced larger frequency effects [P: Webb et al. 2023 §4.2, §4.7,
  §6.4.5, as secondhand description]. The figures 45, 26, 1,918 and .34 are
  not in the 2023 paper and stay [A].
- **Webb, Uchihara & Yanagisawa 2023** (*Language Teaching* 56(2):161-180)
  [P: abstract, §6-8, Tables 2-5]. Twenty-four studies gave 29 effect sizes
  (N = 2,771; 1,517 treatment, 1,254 control) on the first posttest; nine
  effect sizes (N = 741) had a follow-up posttest at a mean retention
  interval of 34.1 days. Studies had to be meaning-focused (reading,
  listening, reading while listening, viewing), with learners not told of a
  vocabulary test, no glossing or captions, a no-exposure control group, and
  target words of "little to none" prior knowledge (pseudowords, pilot
  testing or pretests). Gains are treatment minus control, so practice
  effects are removed.
  - *Overall.* Hedges' g = 1.14 (95% CI 0.86-1.41, k = 28; Vidal 2011 was
    dropped as an outlier) immediate and 0.93 (0.44-1.42, k = 9) delayed.
  - *Proportion of target words learned* (§7.2, Tables 2-3), immediate then
    delayed: overall 9-18% and 6-17% (the abstract). Reading 17% (k = 17)
    and 15% (k = 7); listening 15% and 13%; reading while listening 13%
    and 17% (k = 2 each); viewing 7% and 5%. The delayed reading-while-
    listening and listening intervals include zero or negative values.
    By test: form recognition 18% (k = 7) falling to 6% (k = 2, CI
    -.28 to .41); meaning recognition 15% (k = 22) then 17% (k = 7);
    meaning recall 9% (k = 9) then 12% (k = 4). The authors read the rises
    as likely practice effects of the immediate test.
  - *Moderators* (Tables 4-5; g first then follow-up). Mode of input was
    significant immediately (Q = 9.50, p = .023: reading 1.45, listening
    0.97, reading while listening 0.78, viewing 0.60) but not at follow-up
    (reading 0.96 in the text and 0.94 in Table 5; listening 0.76; only
    k = 2-3 for the other modes). Spaced treatment (several sessions) 1.51 against massed
    0.97 (p = .080) immediately and 1.71 against 0.58 (p = .013, k = 3 and
    5) at follow-up. Test format did not moderate g (immediate Q = 0.04,
    p = .983; form recognition 1.04, meaning recognition 1.10, meaning
    recall 1.08). Text for L2 learners 1.56 against 0.71 for L1 text;
    narrative 1.43 against expository 0.61; beyond-basic proficiency 1.40
    against basic 0.70 (p = .051).
  - *Encounters.* The 2023 coding scheme has no number-of-encounters
    variable, so it cannot say how many exposures are needed; the authors
    note that target words typically occur at "higher than normal
    frequencies". The paper does not give per-exposure gains.
  - *Scope.* Target words were low-frequency and (almost) unknown, so the
    result is first-time learning, not reinforcement of a known word. The
    authors find incidental gains smaller than intentional ones (39.4%
    meaning recall at delay in their 2020 meta-analysis, which they say is
    not directly comparable) and say lab results may be lower than in less
    controlled conditions, where learners can use dictionaries and other
    help (§8, §9). Their "form recognition" tests
    (e.g. lexical decision, multiple choice; §6.4.8) test recognition of a
    word's form, not of a known word met in a new inflected form.
- **Model-side hooks.** An ACT-R count-or-increment model treats each
  presentation as adding a trace whose gain falls when activation is already
  high [Pavlik & Anderson 2005, A]; HLR's features are counts of exposures,
  correct and incorrect [P]. None of these distinguishes retrieval from
  non-retrieval exposure.
- **Not found.** FSRS has no rating-free review concept: py-fsrs, fsrs-rs,
  the awesome-fsrs wiki and srs-benchmark were grepped for implicit, passive,
  incidental and unrated review without a relevant hit (same-day reviews are
  rated). No peer-reviewed memory model with a fitted fractional credit for a
  non-test exposure was found. No primary study of partial credit for
  incidental exposure in a spaced-repetition model was found.

## 4. Known words in new forms and grammatical roles

Evidence tags here follow the form-aware note: [P] read in full text or full
abstract, [A] search-result abstract or publisher metadata only, [M] memory,
[2] secondhand. Most psycholinguistic findings are on English, Dutch, German,
French, Italian or Spanish; no primary source on Modern Greek *L2
recognition* beyond an abstract stub was found. Several findings below are
for production or beginner learners and do not map directly to reading
recognition.

### 4.1 Does lexical knowledge transfer across inflected forms?

**Native speakers lean toward a shared lemma-level representation, including
for irregulars.**

- Crepaldi, Rastle, Coltheart & Nickels (2010), *J. Memory & Language*
  63(1):83-99 [P: abstract]. Masked priming: *fell* facilitates *fall* more
  than orthographic controls (*fill*) or unrelated words (*hope*). Orthographic
  sub-regularities do not explain it (*tell*-*tall* gave no priming). The
  authors place a second source of priming "at the lemma level, where
  inflected words (but not derived words) share their representation
  irrespective of orthographic regularity".
- Smolka, Zwitserlood & Rösler (2007), *JML* 57:325-347 [A]. Asks whether
  German participles are retrieved whole or via morphemes; the proposed model
  "predicts that all existing stems, regardless of whether they belong to a
  regular or an irregular participle, are accessed and activate their
  corresponding concepts". The experiments were not read; no effect sizes
  should be cited.
- Meunier & Marslen-Wilson (2004), *Language and Cognitive Processes*
  19(4):561-580 [A]. Priming on French verbs varying in regularity. A later
  paper's summary says it "suggested a single-mechanism to process all
  inflected forms" [2]. Which stem types primed how much was not verified.
- Feldman, Kostić et al. (2010), *Bilingualism: Language and Cognition*
  13(2):119-135 [A]: "reliable facilitation for regulars and patterns across
  verb type and task provided little support for a processing dichotomy…
  based on inflectional regularity in either native or non-native speakers."

**L2 evidence: more whole-form storage and weaker form relations.**

- Silva & Clahsen (2008), *Bilingualism: Language and Cognition* 11(2):245-260
  [P: accepted manuscript read in full, not the typeset version; abstract,
  §3-6, Tables 1-9]. L1 speakers showed masked priming for regular past tense
  and for -ness/-ity derived forms. Advanced L2 learners showed repetition
  priming but **no priming for inflected forms** and reduced priming for
  derived forms; adult L2 learners "rely more on lexical storage and less on
  combinatorial processing". English only; advanced learners only.
  - *Task.* Masked priming with lexical decision on the target (bare stem
    in capitals), prime in lower case for 60 ms (Exp. 1, 3, 4) or 30 ms
    (Exp. 2) after a 500 ms mask; a prime-target pair is Identity (pray -
    pray), Test (prayed - pray) or Unrelated (bake - pray). It measures
    whether an inflected prime speeds recognition of its stem, not whether a
    learner who knows the stem recognises or understands the inflected form.
  - *Stimuli.* 21 regular past-tense pairs, four-letter monosyllabic stems
    (Exp. 1, 2; all L2 participants passed a four-choice vocabulary test on
    the targets, so the stems were known); 21 -ness pairs (Exp. 3) and 21
    -ity pairs (Exp. 4). No irregular verbs.
  - *Participants* (Table 1). Exp. 1: 21 Mandarin-L1 and 21 German-L1
    learners; Exp. 2: 21 Japanese-L1; Exp. 3 and 4: 24 + 24 Mandarin and
    German each; 21-24 native controls each. First exposed to English after
    age 11 in a classroom; mean age 24-26; 10-19 months in the UK;
    Oxford Placement Test 166-170 of 200 ("advanced/proficient user"), the
    Japanese group IELTS 6.36 ("competent user"). The authors say they had
    not reached the highest proficiency.
  - *Effect pattern.* "No priming" means the Test prime gave *no
    facilitation over Unrelated*, not reduced facilitation. Exp. 1 mean RTs
    (ms), Identity / Test / Unrelated: L1 451 / 463 / 518; Chinese L2
    646 / 757 / 730; German L2 553 / 618 / 612. Test against Unrelated:
    L1 t = 3.66, p < .01; Chinese t = .49, p = .62; German t = .25,
    p = .81 (Table 3). Exp. 2 (30 ms): L2 Japanese 648 / 677 / 682, Test
    against Unrelated t = .429, p = .34. Derived forms were partial: -ness
    Chinese 642 / 745 / 842 and German 548 / 617 / 669, Test against
    Unrelated p < .01 and p = .02, Test slower than Identity (Table 7);
    -ity Chinese 696 / 768 / 883 and German 588 / 619 / 702 (Table 9; the
    German Test-Identity difference was not significant by items). Identity
    priming (about 70 ms at 60 ms, about 35 ms at 30 ms) was as large in L2
    as in L1, so slower L2 RTs do not explain the gap.
  - *L1 background.* The Chinese, German and Japanese groups did not differ;
    German (which has a regular past -te and -heit/-keit/-ität) was no more
    native-like. The authors read the result as whole-word storage of
    inflected forms in L2 (Ullman's declarative/procedural account) and note
    an alternative: incomplete L2 inflectional representations. Small
    samples, one language, regular -ed only.
- Clahsen, Martzoukou & Stavrakaki (2010), *Second Language Research*
  26(4):501-525 [A]. Four experiments on the Greek perfective past in
  intermediate-to-advanced L2 learners. Results not read; the closest primary
  source for the Greek aspect-stem concern and to be read in full before
  relying on it.
- Feldman et al. 2010 above is the counterweight: little evidence that L2
  speakers differ by regularity.

**Family size and applied views.**

- Mulder, Dijkstra, Schreuder & Baayen (2014), *JML* 72:59-84 [P: abstract].
  Primary family size facilitates lexical decision in English monolinguals;
  Dutch-English bilinguals show "strikingly similar" primary and secondary
  effects; simulations attribute them to discriminative learning. Family size
  concerns derivational and compound relatives more than inflection; no
  primary source maps it to "needs separate practice per inflected form".
  The original result is Schreuder & Baayen (1997) [M].
- Brown, Stoeckel, McLean & Stewart (2022), *Applied Linguistics* 43(3)
  [A; OUP blocked]. Definitions (lemma: base plus inflections within a POS;
  flemma: regardless of POS; word family adds derivations) and the conclusion
  "the most appropriate lexical unit may be the lemma or flemma". A
  counting-unit argument for vocabulary research; it argues that knowledge of
  inflections is often assumed rather than shown for lower-level learners, not
  that forms are learned independently.
- Schmitt & Zimmerman (2002), *TESOL Quarterly* 36(2):145-171 [2: via a
  ResearchGate snippet]: learners "typically knew some, but not all, members
  of a word family" (derivational; partial family knowledge is normal).

**What predicts a form is "distinct enough"?** No validated threshold was
found. Candidate predictors are inferences: stem allomorphy or irregularity
(Crepaldi against Silva & Clahsen); orthographic dissimilarity, since the
orthographic route does not carry irregular pairs; and form frequency (L2
frequency effects on inflected forms, e.g. Bowden et al. 2010, *Language
Learning* 60:44, Spanish verbs [M/2]).

### 4.2 Unit of memory

- **Knowledge component.** Koedinger, Corbett & Perfetti 2012 (*Cognitive
  Science* 36:757-798) [A]: "an acquired unit of cognitive function or
  structure that can be inferred from performance on a set of related tasks".
  Granularity is an empirical modelling choice. Cen/Koedinger/Junker's LFA
  and Corbett & Anderson 1995 BKT are [M].
- **Duolingo HLR** (Settles & Meeder 2016, ACL P16-1174; README) [P].
  - The unit is the **lexeme tag** "surface-form/lemma<pos>[<modifiers>...]",
    so `lee/leer<vblex><pri><p3><sg>` and `leo/leer<vblex><pri><p1><sg>` are
    different items. About 20,000 tags in the system (§3); a course teaches
    3,000-5,000 (Appendix A.1). Tags derive from Apertium morphology
    dictionaries plus Wiktionary. Wildcard tags (`<*sf>`, `<*numb>`) exist
    for a generic lexeme across forms.
  - Lexeme-tag indicator features "failed to improve predictions much, and in
    fact seemed to frustrate the student learning experience due to
    over-fitting" (§6). HLR with lexeme features was best or second best,
    closely followed by HLR without them (§4.2). The authors suggest denser,
    more generic features of tag components (part of speech, tense, gender,
    case) plus frequency and word length.
  - HLR is a single-item model; nothing is shared across items except through
    those feature weights.
- **SLAM 2018** (Settles, Brust, Gustafson, Hagiwara & Madnani, BEA W18-0506)
  [P]. The data give per-token UD tags (POS, morphological features,
  dependency labels). The baseline is an additive-factor / IRT-style model
  with user and token-ID weights, to which KCs can be added. Table 4
  (univariate mixed-effects estimates, one team): morphology features −.021,
  dependency labels −.011, POS −.008, surface form +.005, stem/root/lemma
  +.007, word frequency +.008, spaced-repetition features +.013. "Feature
  engineering had a much smaller impact than the choice of learning
  algorithm." Morphosyntactic features "actually seem to have weakly negative
  effects", which the authors explain by systematic parser error in the
  auto-generated features, not by morphology being irrelevant. Caveats:
  beginner-biased data and a production-style task (token-level errors in
  translation exercises), not recognition. SLAM shows generic tag features did
  not add predictive value; it does not test whether per-(lemma, form) memory
  is separate.
- **PFA** (Pavlik, Cen & Koedinger 2009, AIED) [A]: logistic model on per-KC
  prior successes and failures; HLR's `history_correct` / `history_seen`
  resemble it (an observation, not a claim in either paper).
- **Gap.** No paper fitting a shared-lemma plus per-form-offset memory model
  to L2 vocabulary logs was found.

### 4.3 Transfer and partial credit between related items

- Hunziker et al. 2019 (NeurIPS; arXiv:1805.08322v4) [P: abstract]: schedules
  multiple concepts under a time budget, with a framework "allowing the design
  of teaching schedules for different memory models", evaluated on a
  vocabulary app. The abstract does not mention inter-concept dependency; the
  body was not read.
- Academic analogues of cross-item credit (Pavlik & Anderson 2008; Lindsey et
  al. 2014 DASH, similar items; Tabibian et al. 2019) are [M]; whether any
  discusses relatedness-weighted credit is unverified. Math Academy FIRe is
  the product-side analogue (part 2).
- Support for scheduling a form separately: Silva & Clahsen and the L2
  whole-form-storage account (§4.1). That evidence is about automatic stem
  activation by an inflected prime (60 or 30 ms, regular English -ed),
  which the authors read as whole-form storage; it does not test learning or
  retention [P]. No paper measures "lemma review
  helped or did not help form X" in L2 vocabulary retention. Gap.
- Anki's sibling burying ("Bury new siblings": other new cards of the same
  note are hidden for the day) [2: via a search snippet of the manual] is the
  convention for not showing related items back to back, not a transfer model.

### 4.4 Grammatical role and construction effects

- Ellis & Ferreira-Junior (2009), *Annual Review of Cognitive Linguistics* 7
  [A]. Naturalistic L2 acquisition of verb-argument constructions (VL, VOL,
  VOO) is affected by the "frequency and frequency distribution of exemplars
  within each island of the construction". Ellis, O'Donnell & Römer's title
  (via a Semantic Scholar snippet): "Second language verb-argument
  constructions are sensitive to form, function, frequency, contingency, and
  prototypicality" [A]. This supports a verb's use in one frame being learned
  through frame-specific statistics. No transfer-across-frames experiment was
  read.
- Gries & Stefanowitsch 2004 (collostructional analysis), Nation 2001 and
  Read 1993 ("aspects of word knowledge") [M]: not fetched.
- Nothing read quantifies "knowing a word in one syntactic frame does not
  transfer to another" as a retention effect.

### 4.5 Products

First-party documentation of an algorithm that schedules a *known lemma* in a
*new form* was found for none of these; none claims to.

| Product | Unit | Evidence |
| --- | --- | --- |
| Duolingo | Lexeme tag = surface form + lemma + POS + morphology | [P] HLR README and paper |
| LingQ | Every surface form a separate "word" | [2] forum posts: "LingQ counts all variations of a word as separate words"; "quite deliberately refrains from any attempt at lemmatizing"; asked to merge forms: "No, that's not possible for now" (forum.lingq.com threads 372426, 159153, 1942599); staff versus user authorship not verified per post |
| Readlang | Each form a separate item | [2] forum.readlang.com "How to study languages where words have many forms": "Today each form is a separate word to Readlang"; its SRS "treats each different word form as a separate item"; a user-editable field lets the learner save the base form |
| Clozemaster | Inflected forms distinct | [2] user forum: it "considers different forms of a word (conjugations/declensions) to be distinct"; a staff reply says the frequency list "includes conjugated/declined/inflected forms"; not from docs |
| Anki | Note-level sibling burying | [2] see §4.3 |

### 4.6 Computable signals from Stanza output (inference, no direct source)

None is a validated predictor of L2 form-recognition failure.

- **Orthographic or phonological distance** between form and lemma, and
  between form and forms already seen (Levenshtein or normalized stem
  overlap). Motivated by Crepaldi (orthographic overlap does not explain
  irregular-pair priming) and Silva & Clahsen (L2 storage).
- **Suppletion or irregular-stem flag**: lemma not a prefix-compatible stem
  of the form, or form on a closed irregular list. Stanza gives lemma, UPOS
  and feats but no irregularity flag; derive it via a distance threshold or a
  morphological dictionary (Duolingo's tagger uses Apertium-style, HLR
  Appendix A.1).
- **Form frequency versus lemma frequency** (SLAM: surface form and frequency
  each had small positive effects; the HLR authors propose frequency and
  length as dense features).
- **Feature-bundle novelty**: whether the learner has seen this (lemma, UPOS,
  Tense/Aspect/Case/…) bundle. Duolingo's tag decomposition (HLR §6) is the
  nearest first-party analogue; its stated remedy for overfitting was dense
  component features rather than sparse form IDs.
- **Surprisal of the form given its lemma** (language-model probability in
  context): no paper links it to L2 form-recognition outcomes; exploratory.
- **Parser-error caution.** SLAM's authors attribute weak or negative
  morphology effects to systematic parse errors; Stanza feature errors on rare
  forms could do the same.

### 4.7 Own analysis: does practice on sibling forms predict recall? (Duolingo HLR data)

**[own analysis, 2026-12-07]** Mouseion's own computation, not a published
result. The scripts were run outside the repository and are not kept, so the
figures below cannot be reproduced from the repo. Treat them as a lead.

**Question.** Controlling for a form's own history and lag, does a learner's
earlier practice of *other* forms of the same lemma predict recall of this
form, and does that shrink for forms that differ more from the lemma?

**Data.** The Settles & Meeder 2016 learning traces (Harvard Dataverse
doi:10.7910/DVN/N8XJME, version 1, `learning_traces.13m.csv.gz`; column
definitions from the HLR README). It covers about 12 days (28 Feb to 12 Mar
2013) and six courses: de, en, es, fr, it, pt. Modern Greek is absent. The
outcome is `p_recall`, a session-level proportion of correct exercises.

**Filters.** From 12,854,226 rows (115,222 users): drop wildcard tags such as
`<*sf>` (-538,246); keep lemma/POS groups with at least two distinct forms in
that language (8,179,422 rows); exclude rows where a sibling was practised in
the same lesson (3,641,762 rows, because forms are co-taught). Final sample:
4,537,660 rows, 107,764 users, of which 1,724,849 had earlier sibling
practice. Base rate: mean `p_recall` 0.896, with 83.6% of rows at 1.0.

**Method.** A sibling is another `lexeme_id` with the same language, lemma and
POS (parsed from `surface/lemma<pos>...`). Exposure E means the user practised
a sibling at an earlier timestamp; later practice is used only in the placebo.
Estimators, all weighted by `session_seen`: coarsened exact matching on
language, POS group, history, lag and distinctness (user-cluster bootstrap
CIs); a logit GLM on a 25% user sample; and a linear probability model with
user and lexeme fixed effects, controlling for the HLR count features and lag,
with user-clustered SE. Distinctness is the normalised Levenshtein distance
between surface and lemma (58.6% of rows are identical), an irregular-stem
flag, and the distance to the nearest practised sibling; it enters as an
interaction with E.

**Results** (percentage points of `p_recall`, 95% CI).

- Matching alone gives -0.98 [-1.21, -0.79]; one-way fixed effects give -0.46;
  user plus lexeme fixed effects give **-0.11 [-0.18, -0.05]**. The estimate
  moves with the controls, so confounding by user and form is larger than any
  effect.
- Restricting to a form's first exposures (history at most 2): +0.15
  [-0.07, +0.36]. Restricting to targets whose prior exposure is inside the
  window with history at most 3: 0.00 [-0.18, +0.17].
- **Placebo.** Adding "a sibling is practised *later*" gives -0.17 [-0.23,
  -0.11], the same sign and size as earlier practice (-0.14). A memory effect
  should not run backwards, so the small residuals look like scheduling or
  selection.
- **Distinctness.** More distinct target forms were not less helped. The E x
  distinctness interaction is +0.65 [+0.46, +0.83] per unit of normalised
  distance and +0.29 [+0.16, +0.42] for the irregular flag, the opposite sign
  to "transfer shrinks as forms differ". The cleanest transfer test, the
  distance between the target and the nearest practised sibling among exposed
  rows, gives +0.04 [-0.41, +0.48]; whether the sibling was the lemma form
  itself gives +0.01 [-0.19, +0.21].
- **By language** (fixed-effects model): Italian +0.49 [+0.22, +0.77], German
  +0.05 [-0.11, +0.21]; also es +0.19, pt +0.53, en -0.38, fr -0.32. Matched
  Italian is +0.07 [-0.32, +0.39]. Italian nouns +0.38 [-0.01, +0.76], verbs
  +0.46 [-0.31, +1.24]; German nouns +0.35 [+0.13, +0.57], verbs +0.11
  [-0.33, +0.55]. All are at most about 1 pp and sit at the size of the
  placebo; no correction was made for the many subgroups.
- **Same lesson.** Including co-taught rows, a concurrent sibling is worth
  +0.57 pp. That is partly mechanical, since one session sees both forms, and
  is not a retention effect.

**Reading of the result.** No transfer from sibling-form practice to a form's
recall was detectable in this data, and distinctness did not modulate it. This
is an absence of detected effect with narrow CIs in the stated setting, not a
finding about how Mouseion should hold memory state; what it implies for the
unit of memory is an inference beyond the data.

**Limits.**

- Beginner learners and mostly production exercises (translation, typing). It
  says nothing about recognition while reading.
- `p_recall` is a session-level proportion with no item order, near a ceiling
  of about 0.9, so there are about 10 pp of headroom. Restricting to users
  below 0.85 accuracy still gave -0.68 [-0.92, -0.45].
- The 12-day window leaves practice before the window invisible, which biases
  toward zero; the restrictions above mitigate it but do not remove it.
- Duolingo's scheduler and curriculum generated the exposure, so it is not
  random; the placebo shows this matters.
- `nlev` is a crude orthographic proxy (umlaut plurals and irregular verbs
  are flagged alike), and the lexeme "forms" include POS-tag-specific
  entries such as gender-agreeing determiners.
- Italian is the smallest large course, so its intervals are wide. No Greek.

### 4.8 What the evidence supports

1. Native evidence supports a shared lemma node even for irregulars; L2
   evidence is weaker. The only L2 inflection priming result read in full
   (Silva & Clahsen 2008, English regulars; Chinese, German and Japanese L1
   advanced learners) shows no facilitation from inflected primes, with the
   stems known to the learners; it did not test irregulars or
   comprehension of the inflected form. Feldman et al. 2010 argues against
   regularity-based differences. So "lemma knowledge implies form
   recognition" is neither established nor refuted for L2.
2. The one first-party large-scale system (Duolingo) models forms as separate
   memory items and found sparse per-form indicators overfit; its authors
   recommend component-level features. No evidence that a shared-lemma-plus-
   form-offset model was tried.
3. Generic morphological features gave no gain in SLAM, with parse noise
   cited. A signal derived from Stanza features inherits that risk.
4. Form-level independence has partial support from L2 whole-form-storage
   accounts and from every product that treats forms separately, but that is
   design convention, not outcome evidence.
5. Grammatical-role effects have construction-level evidence only on
   acquisition of verb-argument patterns, not on retention transfer.
6. Mouseion's own analysis of the Duolingo traces (§4.7, [own analysis])
   found no detectable transfer from sibling-form practice to a form's
   recall, and no modulation by distinctness. The data are beginner,
   production-heavy and 12 days long, so reading and longer horizons remain
   open.

## 5. Interleaving production cards such as cloze

Tags: [P] retrieved document text or source code; [A] abstract only (all
papers in this part were read as abstracts at most); [M] memory; [2]
secondhand. The production note labelled its abstract reads "retrieved"; they
are tagged [A] here.

### 5.1 Receptive versus productive practice

- **Webb 2005** (SSLA 27(1)) [A]. Japanese EFL learners learned words by
  reading glossed sentences (receptive) or writing sentences (productive);
  each word was tested ten ways (five knowledge aspects, each receptively and
  productively). With equal time, reading was superior; with time set by task
  need, the writing task, which took longer, was more effective. The
  receptive/productive advantage depends on time cost.
- **Webb 2009** (RELC Journal) [A]. Word-pair learning in two directions.
  Productive learning gave larger gains in receptive and productive
  orthography and in productive knowledge of meaning, syntax and grammatical
  functions; receptive learning gave larger gains only in receptive knowledge
  of meaning. "If only one method is used, productive learning of word pairs
  might be more effective."
- **Mondria & Wiersma 2004** [M for claims]: productive learning yields good
  receptive knowledge as well, though less efficiently per unit of time; the
  combined condition was not clearly better than productive alone for the
  time spent.
- **Schneider, Healy & Bourne 2002** (JML) [M for claims; title retrieved]:
  practising in the harder L1→L2 direction, blocked versus mixed, gave better
  later performance and transfer. Details of the direction asymmetry are
  unverified.
- **Nation**, *Learning Vocabulary in Another Language* [M]: receptive and
  productive knowledge differ, productive is generally the smaller subset, and
  each form-meaning direction needs its own practice.
- **Testing effect.** Karpicke & Roediger 2008 [P: Fig. 2 and results text; the
  paper has no numbered sections]: with Swahili-English pairs, continued
  cued recall beat restudy for one-week retention (about 80% against
  33-36%), and restudy after a first success added nothing. All of its conditions used cued recall, so it does not
  compare recall with recognition formats. The wider Karpicke/Roediger
  literature [M]: recall formats tend to beat recognition formats, though
  Kang, McDermott & Roediger 2007 (test format × feedback) shows this is
  conditional on feedback [M].
- **Pashler, Zarow & Triplett 2003** (JEP:LMC 29(6)) [A]. Wider spacing of
  tests, with corrective feedback, lowers performance on the second test but
  improves a test a day or week later, even for items that produced errors:
  "the benefit of spacing overwhelms any possible harmful effect of producing
  errors."
- **Bjork 1994** "desirable difficulties" [M].

**Asymmetry.** The better-supported claim is that production practice
transfers to recognition more than the reverse (Webb 2009 [A]; Mondria &
Wiersma [M]). The transfer is incomplete: receptive meaning gains were the
one place receptive learning won. Production costs more time per item (Webb
2005 [A]).

### 5.2 When to introduce production

- **Errorful generation.** Kornell, Hays & Bjork 2009 (JEP:LMC) [A]:
  attempting an answer before seeing it enhanced later learning even when the
  attempt was necessarily unsuccessful. The authors conclude that "taking
  challenging tests-instead of avoiding errors-may be one key to effective
  learning". The materials were fictional facts and weak-associate pairs, not
  inflected forms of a known lemma.
- **Pretesting** (Richland, Kornell & Kao 2009) [M]; **generation effect**
  (Slamecka & Graf 1978) [M]; **Karpicke & Zaromb 2010** [M for claims]:
  retrieval from memory after studying matters more than merely generating
  from a cue. **Retrieval effort** (Pyc & Rawson 2009) [M]: successful but
  more effortful retrieval gives larger gains, so production success on a
  weakly known item is worth more than an easy recognition success, but that
  is not a licence to start production at zero receptive strength.
  **Bahrick et al. 1993** (spacing for foreign vocabulary) [M].
- **Threshold.** No source gave a numeric recognition strength before
  production pays off. "Recognition first" is a plausible heuristic, not an
  established result. Kornell (errorful attempts help even with no
  knowledge) cuts the other way, but with feedback after each attempt and
  production as a retrieval attempt, not a teaching event.

### 5.3 Cloze specifically

- **Cloze as a learning task versus a test.** The Clozemaster FAQ defines it
  as "commonly administered for the assessment of native and second language
  learning and instruction" [P], and still uses it as a learning game. SLA
  papers on cloze learning (Barcroft on sentence writing; Hulstijn & Laufer
  2001 involvement load, which predicts that need + search + evaluation
  raises retention) are [M].
- **Lemma hint versus none.** No primary study compares "give the lemma,
  produce the inflected form" against no hint. That is a gap. Giving the
  lemma plausibly reduces the task to morphology production while omitting it
  also tests lexical retrieval; that is inference.
- **Multiple choice versus typed.** Kang et al. 2007 [M] suggests recall
  formats give more benefit than recognition formats when feedback is given.
- **Anki cloze.** `{{c1::...}}` generates one card per cloze number, all
  siblings of one note [P: docs.ankiweb.net editing and studying].
- **Typed-answer checking in Anki** [P: docs.ankiweb.net/templates/fields,
  "Checking Your Answer"; `rslib/src/typeanswer.rs`]. `{{type:Field}}`
  compares typed text to the field and shows a diff; it "does not change how
  the cards are answered, so it's still up to you to decide how well you
  remembered". `{{type:nc:Field}}` ignores diacritics (the doc's examples
  include Arabic harakat and "élite"); `{{type:ci:Field}}` ignores case;
  modifiers combine. The diff is character-level (`difflib`
  `SequenceMatcher`) over NFC-normalized text, with a non-combining mode that
  strips combining marks.
  - Ignoring diacritics would accept an unaccented Greek word (or polytonic
    marks) and treat ä/ö/ü as a/o/u. Whether that is pedagogically acceptable
    is open. No primary research on typed-answer leniency was found.

### 5.4 Modelling recognition and production

- **Anki** [P]. A note generates sibling cards, each with its own scheduling
  state; the manual says siblings can be buried for the day. Burying is a
  per-deck option with separate toggles for new, review and interday-learning
  siblings; it never buries cards in learning, and studying a learning card
  buries its new and review siblings. Source (`burying.rs`,
  `get_and_update_bury_mode_for_note`): "a card with burying enabled will bury
  future siblings, but not itself". No state is shared across siblings in
  what was read; FSRS-specific code for cross-card coupling was not read, so
  this is "not found", not "confirmed absent". Deck options offer "Random
  note, then card type" and "Card type, then random" display orders to control
  sibling proximity.
- **HLR** [P: Duolingo blog; the paper body was not read for this question]:
  described at the *word* level, not per exercise type, so whether exercise
  type is a feature is unverified.
- **SLAM 2018** [A for this question]: the corpus is "history of errors made
  by learners" (7M words; English, Spanish, French). That exercise format
  (reverse translate, reverse tap, listen) was part of the data is [M]; so is
  the claim that shared-task models conditioned on it.
- **Crediting production as recognition evidence.** No primary source gives
  weights. The qualitative literature (Webb 2009 [A]) says productive
  learning yields both receptive and productive gains, but receptive-meaning
  gains from the productive route were not larger than from receptive
  training. Knowledge tracing with multiple skills per item was not retrieved.

### 5.5 Interleaving, task switching and difficulty

- **Wilson et al. 2019** (Nature Communications) [A: abstract passage]. For
  stochastic-gradient-descent learners on binary classification, "the optimal
  error rate for training is around 15.87% or, conversely, that the optimal
  training accuracy is about 85%". The derivation is for gradient-descent
  learners and binary tasks; extending it to human spaced repetition is an
  analogy. Spaced-repetition products tend to target about 90% retention,
  which is a different quantity (success at due time, not training
  difficulty).
- **Interleaving versus blocking** (Rohrer & Taylor 2007) [M]; **task-switching
  costs** (Monsell 2003) [M]. Neither was read, so no switching cost for
  flipping between recognition and production cards can be quantified.
- **Schneider et al. 2002** [M]: the nearest vocabulary-specific evidence that
  mixing conditions pays off later even though it slows acquisition.
- **Frustration and motivation.** No primary evidence. Kornell's "avoiding
  errors" language argues against error-avoidance as a goal but says nothing
  about learner motivation or dropout.

### 5.6 Products

- **Anki** [P]: cloze note type, type-in-the-answer, sibling burying;
  scheduling per card.
- **Clozemaster** [P]: sentences from Tatoeba; the blank is "the least common
  word in the sentence within the 10,000 (or as many as possible) most common
  words"; a "cloze-listening" mode plays the sentence before showing it; Play
  and Review modes. How it models production versus recognition, or whether
  typed versus multiple choice is separate, was not retrieved.
- **Memrise** [P]: fixed ladder (part 2); "words or sentences", with no
  separate recognition and production tracks described.
- **Duolingo** [P]: item-level half-life model; the current exercise-type mix
  was not retrieved.
- **Lingvist, Glossika**: not found (Lingvist's page 404'd; Glossika's blog
  mentions that "recognition and retrieval are different skills", a headline
  only).

### 5.7 What the evidence supports

1. Production practice builds both kinds of knowledge more per unit of
   knowledge, at a time cost [Webb 2005, 2009: A]. Time per card matters in
   any efficiency comparison.
2. An unsuccessful attempt followed by feedback is not harmful and can help
   [Kornell 2009, Pashler 2003: A], so a production card on an item with weak
   receptive strength is not obviously wrong. The evidence is not about
   inflected forms or learners who cannot start.
3. Common practice (Anki) is a separate scheduling state per card type with
   burying to keep siblings apart in a session [P]. Whether that beats shared
   state is untested in anything read.
4. Typed-answer checking has real design choices (diacritics, case, diff
   granularity), which Anki exposes per field [P]. For Greek and German the
   leniency setting decides whether an accent or umlaut error counts as a
   miss.
5. The 85% rule is a result about gradient-descent learners; using it to pick
   a card type is an extrapolation.

## Open questions

Deduplicated across the four source notes.

**Memory models and policies**

1. How well calibrated is FSRS (6 or 7) for reviews at R far from the
   scheduled value, in particular early reviews at R > 0.95 and long-overdue
   reviews at R < 0.5? srs-benchmark filters and splits data, but no
   stratified-by-R calibration result was located.
2. Does a gain-per-time criterion with FSRS as the memory model have any
   published evaluation? Eglington & Pavlik used an ACT-R style model; the
   KARL experiment compared a content-aware model against FSRS under a
   different policy.
3. Is there any study modelling marginal efficiency within a session as items
   deplete (a stopping rule)? None found.
4. SSP-MMC: the paper body (Markov memory model details, the 12.6%
   comparison baselines) was not accessed; only `algo/main.cpp` was. Su et
   al. 2023 (TKDE) and Novikoff et al. 2012 were not accessed either.
5. Cost ADR (fsrs-rs): the optimizer was not read and its published results
   were not verified.
6. Lindsey et al. 2014: the threshold form and how new material and review
   compete in the semester-long course were not read; only the abstract and
   secondary descriptions were available.
7. FSRS-7 is described in wiki pages dated through 2026; whether Anki has
   shipped it, or whether released parameters differ, was not checked.

**Products**

8. How does Duolingo choose "recommended words" in the Practice tab today,
   and does it still use HLR? No first-party post after 2020.
9. SuperMemo help-file detail (the auto-postpone algorithm; whether reading a
   related extract counts as repetition): `help.supermemo.org` returned 403.
10. Official LingQ documentation of status levels and the Known-on-finish
    behaviour; whether the LingQ, Readlang and Clozemaster forum posts cited
    are staff statements (none were checked against official docs).
11. Readlang, Language Reactor, Memrise and Lingvist scheduling rules
    (nothing first-party retrieved); WaniKani vacation mode and lesson-batch
    limits (page 404'd).
12. Anki: confirm in its release notes that the load balancer and Easy Days
    shipped in 24.11 (only the add-on author's statement was read), and read
    the manual page for them if one exists.
13. Math Academy: the numeric rule that picks lessons versus reviews, and any
    published evidence on implicit-credit accuracy.

**Incidental exposure**

14. Is there any fitted fractional-credit or exposure-versus-test weight for
    reading-in-context events in any memory model? None found. Places not
    searched: Duolingo's later publications, Ebisu docs, SuperMemo's
    incremental-reading material (first party, product side), and the
    Uchihara 2019 repetition meta-analysis and the spacing-of-encounters
    primary studies (the 2023 meta-analysis gives only a spaced-versus-massed
    contrast, no per-encounter gain; see §3). Is the value of an exposure to
    a word the learner *already knows* measured anywhere? Webb et al. 2023
    covers only nearly-unknown target words. Is there an academic
    analogue of relatedness-weighted spacing credit, and a first-party
    description of Math Academy FIRe beyond the author's articles?

**Forms and roles**

15. Is there any dataset or paper comparing lemma-level, form-level and
    (lemma, feature-bundle) KC models on L2 *reading* (recognition) outcomes?
    None found; HLR and SLAM data are production-heavy and beginner-biased.
    **Partly addressed** by Mouseion's own analysis of the HLR dataset (§4.7,
    [own analysis, 2026-12-07]): sibling-form practice did not predict a
    form's recall, and distinctness did not modulate it. Remaining gap: the
    data say nothing about recognition in reading, horizons beyond 12 days or
    Greek. Whether Duolingo's wildcard tags (`<*sf>`, `<*numb>`) credit any
    form of a lexeme was not inspected (they were dropped).
16. Full texts of Clahsen et al. 2010 (Greek perfective L2) and Meunier &
    Marslen-Wilson 2004 (French) are needed for Greek aspect stems and French
    irregular stem types; only abstracts were seen. Smolka et al. 2007 and
    later German irregular-verb studies: effect sizes, and whether stem-vowel
    change affects L2. Italian passato remoto: no primary source located
    (Orsolini & Marslen-Wilson 1997 [M]).

**Production**

17. Is there a study comparing lemma-hinted and unhinted cloze for
    inflected-form production? None found.
18. What recognition strength is needed before production helps? No
    threshold found.
19. How should a production success update a recognition memory state, and
    the reverse? No quantitative source found (search: knowledge tracing with
    multiple skills per item; per-format features in HLR and SLAM models).
20. Does mixing card types in one session cost accuracy or motivation for
    vocabulary learners? Unretrieved. Do typed-answer leniency rules
    (diacritics) change learning outcomes? No primary evidence found.

## Verification debt

Items tagged [M] that need checking against the papers before any is cited:

- *Memory and policy:* the expansion of MCM; Lindsey et al. 2014's policy
  details; Pavlik & Anderson 2008 value of a first exposure; the claim that
  FSRS is less reliable outside its trained R band; the stopping-rule reading
  of Eglington & Pavlik.
- *Forms and roles:* Pavlik & Anderson 2008, Lindsey et al. 2014 and
  Tabibian et al. 2019 on relatedness-weighted credit; Cen/Koedinger/Junker's
  LFA; Corbett & Anderson 1995; Nation 2001; Read 1993; Gries & Stefanowitsch
  2004; Schreuder & Baayen 1997; Bowden et al. 2010; Orsolini &
  Marslen-Wilson 1997.
- *Production:* Nation; Mondria & Wiersma 2004; Schneider, Healy & Bourne
  2002; Kang et al. 2007 (test format; Karpicke & Roediger 2008 is now
  verified but does not compare formats); Richland et
  al. 2009; Slamecka & Graf 1978; Karpicke & Zaromb 2010; Pyc & Rawson 2009;
  Bahrick et al. 1993; Bjork 1994; Hulstijn & Laufer 2001; Barcroft 2004;
  Laufer & Goldstein 2004; Rohrer & Taylor 2007; Monsell 2003; SLAM's use of
  exercise format.
