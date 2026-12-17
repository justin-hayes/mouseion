# ADR 0181: Screening orders words by lemma frequency weighted by part-of-speech share

Status: **Superseded by [ADR 0197](0197-the-checklist-is-retired.md); was implemented by [#3705](https://github.com/justin-hayes/mouseion/issues/3705)** · Date: 2026-12-11 · Author: Justin + OpenCode

Recorded by [#3704](https://github.com/justin-hayes/mouseion/issues/3704).

It amends [ADR 0179](0179-screening-answers-already-known-many-words-at-a-time.md)
decision 4, the order of the words on a Screening page. ADR 0179 is not
edited beyond its status line; this ADR records the change.

Unchanged: which words are eligible (ADR 0179 decision 3), the Study frequency
floor ([ADR 0160](0160-study-frequency-floor.md)), the effective vocabulary
identity as the key everywhere, and the stored shape. Nothing new is stored.

## Context

ADR 0179 orders Screening by summed External frequency evidence: the
frequency of the lemma plus that of every distinct surface form of the
identity, the Zipf sum the floor uses (ADR 0160 decision 4). Summing serves the
floor, where it keeps inflected verbs and separated prefix verbs above it. As
an order it puts two kinds of word at the top that rank by forms that are not
really theirs:

- **A rare mis-tag of a function word inherits the lemma's whole frequency.**
  *nicht*/ADV and *nicht*/NOUN, each 1 of 1,319 *nicht* occurrences, are #1
  and #2. *wenn*/ADV, *um*/NOUN, *sein*/NOUN (2 of 7,193 *sein* occurrences)
  and *ihr*/NOUN are close behind.
- **A separable verb inherits its base verb's forms.** *voraussein* ranks by
  *war* and *waren*; *freihaben* by *hatte*. Some are correct but rare verbs,
  others are invented by particle reattachment
  ([#3707](https://github.com/justin-hayes/mouseion/issues/3707)); either way
  their rank is the base verb's, not theirs.

Measured on the local German Corpus, with Der ferne Spiegel, about 7,400
eligible words. A flagged row is a mis-tag (its part-of-speech share, below,
is under 5%) or a word whose lemma is absent from the frequency table. Flagged
rows are words that should not lead Screening, not all of them errors (see
Consequences):

| Order | Same lemma twice on a page, first 10 pages | Flagged rows in the first 400 |
|---|---|---|
| Summed frequency (current) | 88 | 76 |
| Summed frequency × share | 30 | 7, separable verbs ranked by their base verb |
| **Lemma frequency × share** | 67 | **0** |

Under the chosen order, page 1 reads *mal, bitte, Uhr, weiß, Deutsche, klar,
Spiel, genau, Polizei, Woche, außerdem, leider, neu, genug, überhaupt, echt*,
and so on: words an experienced reader knows, which is what Screening is for.

## Decision

1. **Part-of-speech share.** An identity's part-of-speech share is its
   Personal analyzed-Book occurrences divided by the analyzed-Book occurrences
   of its lemma under **every** part of speech, over the same Books and after
   the same confirmed occurrence decisions. The denominator counts parts of
   speech Screening never offers, such as PART, ADP, AUX and DET, and
   occurrences that are not Eligible occurrences. So *nicht*/ADV, 1 of 1,319
   *nicht* occurrences, has a share of about 0.08%.

2. **First key: lemma frequency × share.** Screening's first order key is
   the External frequency evidence of the lemma's own form, not summed with its
   surface forms, multiplied by the identity's part-of-speech share. Higher
   comes first.

3. **Further keys unchanged.** Ties fall to Personal analyzed-Book
   occurrences, then to [ADR 0156](0156-reading-driven-new-words.md)'s
   deterministic key, as in ADR 0179.

4. **A lemma absent from the frequency table scores zero.** Such a word goes
   last. It stays eligible; whether it reaches Screening at all is still the
   floor's decision, which sums its forms.

5. **Only the order changes.** The floor still uses the summed Zipf over the
   lemma and its forms. Eligibility, the vocabulary identity as the key, the
   Screening page size and the stored shape are as ADR 0179 decided. The order
   is computed when a page is shown, from data already stored.

## Consequences

- The first pages hold common words the learner most likely knows, instead of
  mis-tags and separable verbs ranked by their base verb, which a learner
  would have to turn into Not yet or Discard one by one.
- Legitimate minority uses of a lemma move down, not out. *natürlich*,
  *sicher*, *gleich* and *denn* as ADV move from the first two pages to roughly
  #400–#650; *das Treffen* moves from #157 to #916. They are still offered.
- About 245 words whose lemma is absent from the frequency table score zero
  and go to the end. Not all of them are errors. In a sample of 30, roughly
  half were correct separable verbs whose joined infinitive is rare in the
  frequency table (*voraussein*, *vorsitzen*, *einsprechen*, *herabsehen*,
  *auseinanderlaufen*, *nachtun*). The rest were verbs invented by particle
  reattachment (#3707), OCR damage (*qberzeugen*, *zffneten*) or odd lemmas
  (*großt*, *äußer*). In practice the correct ones reach the learner only
  through ordinary introduction, not Screening.
- The same lemma under two parts of speech still appears twice on a page more
  often than under summed frequency × share (67 against 30 in the first ten
  pages). Each row is a separate identity and a separate claim, which is
  correct.
- **The frequency table is case-insensitive.** German canonical lemmas are
  looked up lowercased, so the noun *Habe* (possessions) gets the frequency of
  the verb form *(ich) habe*, and likewise *Hast* (*hast*) and *Waren*
  (*waren*). Each of these lemmas has a single part of speech, so its share is
  1, and they rank on page 1. They are correct analyses with a borrowed
  frequency, which the share cannot correct.
- Lemmatizer failures such as *worden*/ADJ remain. Their lemma is wrong, not
  their part of speech, so no ranking by share can fix them; they are tracked
  separately.

## Alternatives considered

- **Combine a lemma's parts of speech into one row on a Screening page.**
  Rejected. It would save about half a row per page, but it would turn
  mis-tags into Already known claims: *heißen*/ADJ, really *heiß*, would be
  marked known with *heißen*/VERB. Discard by lemma was already rejected in
  [ADR 0146](0146-learners-can-discard-study-items.md) for the same reason:
  the vocabulary identity is the unit of every answer.
- **Drop an identity below a share threshold.** Rejected. At 5% most of the
  mis-tags stay; at 20% it also removes *natürlich*, *sicher* and *Treffen*. A
  weight moves mis-tags down without losing real words.
- **Summed frequency × share.** Rejected. It removes the mis-tags but leaves
  separable verbs ranked by their base verb on page 1, since *voraussein* still sums *war* and
  *waren*.
- **Feed the share into the Study frequency floor.** Rejected. 242 words
  would leave Study entirely. The floor
  decides whether a word is worth studying; this ADR only decides which
  eligible words Screening shows first.

## Related

- [ADR 0146: Learners can discard Study items](0146-learners-can-discard-study-items.md)
- [ADR 0156: Reading-driven new words](0156-reading-driven-new-words.md)
- [ADR 0160: Study frequency floor](0160-study-frequency-floor.md)
- [ADR 0179: Screening answers Already known many words at a time](0179-screening-answers-already-known-many-words-at-a-time.md)
- Issue: [#3704](https://github.com/justin-hayes/mouseion/issues/3704)
