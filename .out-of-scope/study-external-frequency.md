# External frequency in the Study new-word order

Mouseion does not blend a general-language frequency list, such as
wordfreq's Zipf scores, into the order Study offers new words in. Tier 5
of the new-word order ("everything else", ADR 0156) ranks words only by
Personal analyzed-Book occurrences summed over the Books in Reading.

This is about *ordering* only. Whether a word is worth studying at all is
decided by the Study frequency floor (ADR 0160, #3375), which does use
wordfreq: a word below it is never offered. Among the words that pass,
the order stays on the learner's library.

## Why this is out of scope

The learner's own library is the ordering signal, by decision:
ADR 0018 removed the DWDS dataset, ADR 0090 kept external lists out of
vocabulary selection, and ADR 0134 §4, as amended by ADR 0160, orders
Study by the learner's library alone. The Books in Reading, To Read included, predict what
this learner will read next better than a general list does.

The skew the request describes, a word repeated in one or two Books
outranking a word common in the language, is theoretical: no bad tier-5
pick has been observed. Tier 5 also matters less than it looks. Boosts
and tiers 1 to 4 come first, and since ADR 0159 a word is offered only
once a sentence of it lies in Read text, so tier 5 orders only words the
learner has already read past.

The floor already removes the words a blend would mostly push down: the
rare ones. What a blend adds on top is a weight between two signals with
no data to calibrate it, and nothing for Latin or Ancient Greek, which
wordfreq does not cover.

A dispersion score inside the library (capping or dampening each Book's
contribution) was also considered. It stays within ADR 0134 but does
nothing in the one-Book case the request is about; ADR 0090 deferred it
as more parameters than the data can calibrate.

## Revisit when

- Study offers tier-5 words that are plainly worse than common words,
  observed in real use rather than in principle.
- Periodicals become a common part of Reading. Issues read selectively
  inflate tier-5 counts with sections the learner skips; counting tier 5
  only over Read text would fix that without external data, at the cost
  of a smaller sample.

## Prior requests

- #3356: "Study: blend general-language frequency into tier 5 of the new-word order"
