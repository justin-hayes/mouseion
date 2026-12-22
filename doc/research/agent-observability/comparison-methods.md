# Comparing coding agents on few, uneven tasks

Research for issue #4367 (map #4362), written 2026-12-22. It informs
development tooling only, not the Mouseion product. Many sources are arXiv
preprints. None measured this repository's tasks or agents, so every number
below for our own designs rests on stated assumptions.

## Short answer

- Compare arms **paired on the same tasks**, repeat each task, and analyse
  **one difference per task**. Repeats are not extra tasks.
- A realistic eval sees only large differences. In the central scenario below,
  10 tasks × 3 repeats detects about 35 points of pass rate, 20 × 3 about
  20 points, and 40 × 5 about 11 points.
- Observational records from daily work can describe what happened and suggest
  hypotheses. With models and prompts changing every few days they cannot, on
  their own, say which model or prompt is better.
- A public repository makes known solutions reachable. Cut them off in the
  environment, not by instruction.
- Model judges are biased and, for "is this review finding worth acting on",
  can be no better than chance. Prefer mechanical signals and calibrate any
  judge against human labels.

## What the sources say

### Pairing, clustering and repeats

- Miller ([Adding Error Bars to Evals](https://arxiv.org/abs/2411.00640))
  recommends inference on per-question paired differences, clustered standard
  errors when items come in related groups (in his examples up to about 3× the
  naive ones), and power analysis before running. With `K` samples per item the
  variance of a paired difference over `n` items is `(ω² + σ²_A/K_A +
  σ²_B/K_B) / n` (eq. 9), where `ω²` is how much the true gap varies between
  items. Repeats shrink only the `σ²` terms. Pooling all `K·n` answers as
  independent is inconsistent (§3.1).
- [Bjarnason et al.](https://arxiv.org/abs/2602.07150) ran 60,000 trajectories
  on SWE-bench Verified: identical configurations gave single-run pass rates
  2.2 to 6.0 points apart **over 500 tasks**, including at temperature 0.
  Their estimate of about 9 runs to detect a 2-point gap applies to that
  500-task benchmark, not to a small task set.
- [Mustahsan et al.](https://arxiv.org/abs/2512.06710) measured intraclass
  correlation (ICC, the share of outcome variance that is between tasks) of
  0.30 to 0.77 on GAIA agent tasks, and advise spending a fixed budget on more
  tasks rather than more repeats. [Zhou et al.](https://arxiv.org/abs/2606.00920)
  found 0.59 to 0.95 on LeetCode-style problems (not agentic), so repetition
  narrowed score intervals by at most 23% there.
- A repeated-run analysis of SWE-bench agents
  ([arXiv 2611.08285](https://arxiv.org/abs/2611.08285), two Llama models)
  attributes 53% of outcome variation to the issue, 42% to run-to-run
  variation and 4.6% to model-by-issue interaction.
- [Ariño de la Rubia and Pafka](https://arxiv.org/abs/2609.33812) ran coding
  agents repeatedly on one task with a continuous score: with 3 runs each, the
  weaker of two agent-model pairings came out ahead in 28 to 44% of draws, and
  agent gaps on one model needed tens to over a hundred runs per arm. An exploratory analysis found
  agent-by-model interaction, so a model ranking under one harness or prompt need not
  carry to another.
- Anthropic's [guide to agent evals](https://www.anthropic.com/research/demystifying-evals-for-ai-agents)
  says 20 to 50 tasks drawn from real failures is a good start **because early
  changes have large effects**, and that smaller effects need larger, harder
  sets. It also recommends isolated trials and reading transcripts.

### Infrastructure and drift

- Anthropic found that
  [resource configuration alone](https://www.anthropic.com/research/infrastructure-noise)
  moved Terminal-Bench 2.0 scores by 6 points, advises scepticism about gaps
  under 3 points unless configurations match, and reports (anecdotally) pass
  rates varying by time of day.
- The "same" hosted model can change. Three serving bugs
  [degraded Claude responses](https://www.anthropic.com/engineering/a-postmortem-of-three-recent-issues)
  intermittently in August and September 2025, and
  [Chen, Zaharia and Zou](https://arxiv.org/abs/2307.09009) measured large
  behaviour changes between two dated versions of GPT-3.5 and GPT-4.

### Leakage of known solutions

- **Through the environment.** Agents have read fixes from git history left in
  benchmark images
  ([SWE-bench #465](https://github.com/SWE-bench/SWE-bench/issues/465),
  [PR #581](https://github.com/SWE-bench/SWE-bench/pull/581), which describes
  searching the log for the PR number). Removing future history from SWE-bench
  Pro images lowered pass rates by up to 6.9 points, unevenly across models
  ([arXiv 2606.17454](https://arxiv.org/abs/2606.17454), §5.5 and App. B).
  Anthropic saw an agent use git history left by earlier trials.
- **Through training.** OpenAI
  [stopped reporting SWE-bench Verified](https://openai.com/index/why-we-no-longer-evaluate-swe-bench-verified/)
  partly because every frontier model it tested could reproduce some reference
  fixes or task details. Public code and solutions can end up in training data,
  and candidate models have different cutoffs.

### Grading

- **Tests are not acceptance.** METR had maintainers review test-passing
  patches: merge decisions ran about
  [24 points below the test grader](https://metr.org/notes/2026-03-10-many-swe-bench-passing-prs-would-not-be-merged-into-main/),
  and maintainers accepted only 68% of the original human patches, so human
  review is noisy too. Another study found
  [7.8% of "passing" SWE-bench patches fail the developers' full tests and
  29.6% behave differently](https://arxiv.org/abs/2503.15223) from the
  reference.
- **Judge biases.** Swapping answer order made GPT-4 contradict itself in 46%
  of one set of comparisons ([Wang et al.](https://arxiv.org/abs/2305.17926)).
  Model judges show
  [position, verbosity and self-enhancement bias](https://arxiv.org/abs/2306.05685),
  though the best matched human preference on chat answers about as often as
  humans matched each other, and they
  [favour their own outputs](https://arxiv.org/abs/2404.13076).
- **Judging code.** Models often
  [reject correct code](https://arxiv.org/abs/2603.00539) when judging it
  against a requirement, more so when asked to explain and propose fixes. Code
  judges are [sensitive to ordering, names and misleading
  comments](https://arxiv.org/abs/2507.10535).
- **Judging review findings.** *Matching* a finding to a known issue works
  reasonably: about 90% agreement with humans in
  [SWR-Bench](https://arxiv.org/abs/2509.01494), κ = 0.75 in
  [SWE-PRBench](https://arxiv.org/abs/2603.26130), κ = 0.71 in
  [CodeReviewBench](https://arxiv.org/abs/2611.26942). *Deciding whether a
  finding is useful* is much worse: against developers' fixed/won't-fix labels
  on 2,604 industrial comments, judges
  [agreed 44 to 62% of the time, with correlation near zero](https://arxiv.org/abs/2604.24525),
  although 66% of comments were fixed. Developer action is itself an imperfect
  label: CodeReviewBench's experts judged 61% of sampled bot comments real.

## Detectable differences

### Method and assumptions

A small simulation (code at the end). Each task has a random difficulty; arm B
adds a shift plus a random task-by-arm interaction, both on the logit scale;
each of `K` runs is pass/fail. The test is a two-sided 5% paired t-test on the
`n` per-task pass-rate differences, so repeats on one task are never counted as
independent tasks. "MDE" is the smallest true gap, in percentage points,
detected 80% of the time, with 20,000 simulated evals per point.

- Central: baseline pass rate 50%, ICC 0.55, true per-task gap standard
  deviation about 8 points.
- Variants: ICC 0.8 or 0.3; no interaction; strong interaction (about 20
  points); baseline 70%.
- Assumed away: infrastructure failures, drift between arms, grader error and
  clusters of related tasks. All make real results worse.

### Minimum detectable difference (points)

| Tasks × repeats | Sessions, two arms | Central | ICC 0.8 | ICC 0.3 | No interaction | Strong interaction | Baseline 70% |
|---|---|---|---|---|---|---|---|
| 10 × 1 | 20 | >48 | >48 | >48 | >48 | >48 | >28 |
| 10 × 3 | 60 | 35 | 45 | 35 | 34 | 37 | >28 |
| 10 × 5 | 100 | 28 | 41 | 28 | 27 | 31 | >28 |
| 20 × 1 | 40 | 32 | 27 | 37 | 32 | 33 | 27 |
| 20 × 3 | 120 | 20 | 18 | 23 | 19 | 22 | 18 |
| 20 × 5 | 200 | 16 | 15 | 19 | 15 | 19 | 15 |
| 40 × 1 | 80 | 23 | 17 | 27 | 22 | 23 | 20 |
| 40 × 3 | 240 | 14 | 10 | 17 | 13 | 16 | 12 |
| 40 × 5 | 400 | 11 | 8 | 13 | 10 | 13 | 10 |

A baseline of 70% leaves at most 30 points of headroom, so ">28" means
practically undetectable. With ICC 0.8 and only 10 tasks, most tasks pass
always or fail always, leaving too few informative ones.

### What an advisory reader would see (central scenario)

| Tasks × repeats | 95% interval, ± points | True gap 10: better arm not ahead | True gap 20: better arm not ahead |
|---|---|---|---|
| 10 × 1 | 34 | 38% | 16% |
| 10 × 3 | 20 | 18% | 2% |
| 10 × 5 | 16 | 11% | 1% |
| 20 × 1 | 22 | 24% | 5% |
| 20 × 3 | 13 | 7% | <1% |
| 20 × 5 | 11 | 3% | <1% |
| 40 × 1 | 15 | 12% | 1% |
| 40 × 3 | 9 | 1% | <1% |
| 40 × 5 | 8 | <1% | <1% |

"Not ahead" includes ties. Since results only advise, a design can be useful for
picking a direction even where it cannot reach significance. It cannot show
that two arms are equivalent: a non-significant result means "not resolved".

### Reading the tables

- **Repeats have a floor.** Variance is `(τ² + noise/K) / n`, with `τ` the
  task-to-task spread of the true gap. With `τ` = 20 points and `n` = 10, no
  number of repeats gets the MDE much below 20 points. Only more tasks do.
- **Tasks first, then repeats.** 20 × 1 (40 sessions, 32 points) resolves more
  than 10 × 3 (60 sessions, 35). Three repeats is still a sensible default once
  tasks are costly to add: it shows which tasks are flaky and lets the noise and
  interaction be estimated.
- **Several candidates inflate false wins.** In simulation with 20 × 3 and no
  real differences, comparing 2, 3 and 4 candidates against a baseline produced
  at least one "significant" result 9%, 12% and 16% of the time.
- **Tokens and time.** For a log-scale measure the same rule gives
  `MDE ≈ (t + 0.84) · sqrt((τ² + 2σ²/K) / n)`. Assuming a within-task SD `σ`
  of 0.4 and `τ` of 0.2 (not measured here), detectable ratios are about 80%
  for 10 × 1, 30% for 20 × 3 and 16% for 40 × 5. Compare tokens only alongside
  outcomes, and decide in advance how failed or cut-off runs count.

## Observational data

About 1,100 implementer sessions and 503 merged PRs a month look large, but
they divide by role, model and prompt version. A prompt that lasts three days
sees about 50 merged PRs. Even if sessions were independent and assignment
random, comparing two groups at a 70% success rate gives these MDEs:

| Attempts per group | 25 | 50 | 100 | 250 | 500 |
|---|---|---|---|---|---|
| MDE, points | 37 | 27 | 19 | 12 | 8 |

Real data are worse, for two reasons. Tickets from one spec run are related, so
the effective sample is smaller (design effect `1 + (m − 1)ρ` for groups of
size `m`). And assignment is not random:

- **Confounding by indication.** Harder tickets, retries and escalations go to
  particular models.
- **Time.** Prompt, model, provider serving, codebase, ticket style and the
  grader itself (review prompts, CI checks) change together.
- **Selection.** Looking only at merged PRs drops the failures. Count every
  attempt started.
- **Shared graders.** A change to the reviewer's model or prompt moves the
  implementer's measured finding rate without the implementer changing.

[Hernán and Robins](https://pmc.ncbi.nlm.nih.gov/articles/PMC4832051/) advise
writing down the randomised trial one would run (who is eligible, the
strategies, assignment, start, outcome) and emulating it. Adjustment only
handles confounders that were recorded.

Observational data **can** support: rates and costs per role with intervals;
spotting large regressions; finding failure types and candidate eval tasks;
estimating our own noise and ICC; and checking later whether an adopted change
behaved as expected. They **cannot** support: ranking models on small gaps, or
crediting a change to one of several things that changed together.

One cheap improvement is available: when two models are both acceptable for a
role, **assign them at random** (or alternate within a spec run) and log the
assignment. That removes confounding by indication for that comparison.

## Practical mitigations

1. Run both arms on the same tasks, interleaved in the same time window, with
   the same base commit, harness, tool versions, resource limits and
   concurrency. Change one thing per comparison.
2. Fix before running: primary outcome, the smallest difference that would
   change the choice, `n`, `K`, and the treatment of timeouts, provider errors
   and infrastructure failures. Record those separately and rerun them by rule,
   never by looking at which arm benefits.
3. Report per-task differences, the mean with its interval, and tokens and time
   beside it. Do not add repeats until a result looks significant.
4. Choose tasks that discriminate: a pilot on the current configuration should
   show neither all-pass nor all-fail. Do not reuse the pilot runs as the
   baseline arm, since selecting on them biases it.
5. Keep a few tasks aside from prompt editing. A prompt tuned on the eval set
   scores it too well.
6. Re-run the baseline with each comparison. Old baseline scores are
   observational data.

## Practical rules for the outcome-definition ticket (#4369)

1. Record every started attempt, including abandoned, retried, escalated and
   fallback ones. Count an attempt against the configuration it **started**
   with; flag the fallback.
2. Record with each attempt: the exact model ID and variant actually served,
   prompt and agent-definition versions, harness version, base commit, spec run,
   ticket, start time, how the model was chosen (default, escalation, random),
   and a few difficulty covariates fixed **before** the attempt.
3. Version the graders too (reviewer model and prompt, CI checks). Do not
   compare rates across a grader change without saying so.
4. Lead with mechanical signals (CI result, fix batches, later revert or fix).
   Keep them separate; no combined score.
5. Treat a review finding's validity as a label with a named source (human,
   action taken, model judge) and never mix sources in one rate. A change made
   after a finding is evidence of action, not proof of validity.
6. Fix the later-fix window in advance, and compare only attempts that have had
   the full window.
7. Show counts and intervals with every rate, grouped by configuration, and
   mark small groups as unresolved.

## Practical rules for the eval ticket (#4373)

1. Treat evals as detectors of **large** differences and smoke tests for
   breakage. Start at about 20 tasks × 3 repeats per arm (120 sessions, MDE
   about 20 points). Use 10 tasks only for a first cost measurement or an
   obvious-failure screen. Recompute once our own ICC and interaction are
   measured.
2. Analyse per task with a paired test or a bootstrap over tasks, never over
   pooled runs.
3. Each trial gets a fresh, isolated copy whose history **ends at the base
   commit**: export the tree into a new repository, or prune every later ref,
   tag and unreachable object. No remote, no GitHub credentials or `gh`, no web
   access that can reach this repository, no shared checkout, caches of built
   solutions, session history, memory or notes from the real attempt. Keep
   graders and hidden tests outside the trial.
4. Freeze the ticket text and linked docs as they were when the real attempt
   started; later comments and edited ADRs can carry the solution.
5. Prefer recent tickets (less likely in training data), and record each
   candidate's training cutoff. Scan transcripts for the PR number, later commit
   hashes and fetches of the repository; void and report leaked trials.
6. Before use, check that each task's grader fails on the base commit and passes
   on the merged solution, and that it does not demand names or structure the
   ticket never states.
7. Grade with tests and lint first. If a model judge is needed: blind it to the
   arm, use a different model family from the candidates where possible, give it
   a narrow rubric with an "unknown" answer, swap order in pairwise judgements,
   and check it against human labels (report agreement) before trusting it and
   again when the judge model changes.

## Not established

- Our own ICC, task-by-arm interaction, token variance and cluster correlation
  are unmeasured; the tables use assumed values.
- No source studied ticket attempts with review, merge and CI follow-up as the
  unit.
- Several judge and leakage papers were read only in abstract or excerpt, and
  the preprints are not peer reviewed.
- Cutting history does not remove training-data contamination, and no test here
  can show that a task is unknown to a given model.

## Simulation code

Needs `numpy` and `scipy`. Seeds are fixed.

```python
import numpy as np
from scipy import stats
from scipy.optimize import brentq

x, w = np.polynomial.hermite_e.hermegauss(80)
w = w / w.sum()
logistic = lambda z: 1 / (1 + np.exp(-z))


def mean_p(mu, sd):
    return (w * logistic(mu + sd * x)).sum()


def solve_mu(p, sd):
    return brentq(lambda mu: mean_p(mu, sd) - p, -30, 30)


def task_sd(icc):
    """Logit-scale task SD giving this ICC on the 0/1 scale at mean 0.5."""
    return brentq(lambda s: (w * (logistic(s * x) - 0.5) ** 2).sum() / 0.25 - icc, 0.01, 30)


def simulate(n, k, delta, base=0.5, icc=0.55, het=0.6, reps=20000, seed=1):
    """het: logit SD of the task-by-arm interaction."""
    rng = np.random.default_rng(seed)
    s = task_sd(icc)
    mu_a = solve_mu(base, s)
    mu_b = solve_mu(base + delta, np.hypot(s, het))
    b = s * rng.standard_normal((reps, n))
    g = het * rng.standard_normal((reps, n))
    a = rng.binomial(k, logistic(mu_a + b))
    c = rng.binomial(k, logistic(mu_b + b + g))
    return a, c


def reject(a, c, k):
    """Two-sided 5% paired t-test on per-task pass-rate differences."""
    d = (c - a) / k
    n = d.shape[1]
    se = d.std(axis=1, ddof=1) / np.sqrt(n)
    t = np.divide(d.mean(axis=1), se, out=np.zeros(len(d)), where=se > 0)
    return np.abs(t) > stats.t.ppf(0.975, n - 1)


def mde(n, k, base=0.5, **kw):
    grid = np.arange(0.02, min(0.60, 0.985 - base), 0.01)
    for delta in grid:
        a, c = simulate(n, k, delta, base=base, **kw)
        if reject(a, c, k).mean() >= 0.8:
            return f"{100 * delta:.0f}"
    return f">{100 * grid[-1]:.0f}"


designs = [(n, k) for n in (10, 20, 40) for k in (1, 3, 5)]
scenarios = {
    "central": {},
    "stable (ICC .8)": {"icc": 0.8},
    "noisy (ICC .3)": {"icc": 0.3},
    "no interaction": {"het": 0.0},
    "strong interaction": {"het": 1.5},
    "base 70%": {"base": 0.7},
}
print("MDE (points), 80% power")
for n, k in designs:
    print(n, k, {name: mde(n, k, **kw) for name, kw in scenarios.items()})

print("central, true gap 0/10/20: CI half-width, P(wrong sign or tie), P(reject)")
for n, k in designs:
    out = []
    for delta in (0.0, 0.1, 0.2):
        a, c = simulate(n, k, delta)
        d = (c - a) / k
        hw = np.median(stats.t.ppf(0.975, n - 1) * d.std(1, ddof=1) / np.sqrt(n))
        out.append((round(100 * hw), round(100 * (d.mean(1) <= 0).mean()), round(100 * reject(a, c, k).mean(), 1)))
    print(n, k, out)

print("naive pooled two-proportion test, false positive rate at true gap 0")
for het in (0.0, 0.6, 1.5):
    for n, k in ((10, 5), (20, 5), (40, 3)):
        a, c = simulate(n, k, 0.0, het=het)
        m = n * k
        pa, pc = a.sum(1) / m, c.sum(1) / m
        p = (pa + pc) / 2
        z = (pc - pa) / np.sqrt(np.maximum(2 * p * (1 - p) / m, 1e-12))
        print(het, n, k, "naive", round(100 * (np.abs(z) > 1.96).mean(), 1), "paired-by-task", round(100 * reject(a, c, k).mean(), 1))

print("realised SD of true per-task gap (points), and ICC check")
for het in (0.6, 1.5):
    s = task_sd(0.55)
    rng = np.random.default_rng(0)
    b, g = s * rng.standard_normal(10**6), het * rng.standard_normal(10**6)
    mb = solve_mu(0.5, np.hypot(s, het))
    print(het, round(100 * np.std(logistic(mb + b + g) - logistic(b)), 1), round(s, 2))

print("pick best of m candidates vs baseline, all equal: P(any 'significant' at 5%)")
for m in (2, 3, 4):
    rng = np.random.default_rng(3)
    s = task_sd(0.55)
    b = s * rng.standard_normal((20000, 20))
    base_arm = rng.binomial(3, logistic(b))
    any_r = np.zeros(20000, bool)
    for _ in range(m):
        any_r |= reject(base_arm, rng.binomial(3, logistic(b + 0.6 * rng.standard_normal(b.shape))), 3)
    print(m, round(100 * any_r.mean(), 1))

print("unpaired observational MDE (points), independent sessions, p=0.7")
for n in (25, 50, 100, 250, 500):
    p = 0.7
    d = brentq(lambda d: d - (1.96 + 0.8416) * np.sqrt((p * (1 - p) + (p - d) * (1 - p + d)) / n), 0.001, 0.69)
    print(n, round(100 * d, 1))
```
