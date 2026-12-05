# Study a single chosen word

Mouseion does not let the learner add one chosen word to Study, from
Corpus, the Book page word table, Lookups, or anywhere else.

## Why this is out of scope

Study is the only vocabulary workflow (ADR 0136). New words enter it in
two ways only: from active Boosts first, then by frequency across the
Books in Reading (ADR 0141). A per-word "add to Study" action would be a
third entry path, with its own answers about ordering against Boosts, the
day's New-word batches, introduction context, and words that are already
in study, Discarded, or reported. No one has asked for that path on its
own merits.

The request came from a misreading. The Lesepult redesign's Corpus
artboard (`doc/design/redesign/designs/Corpus.dc.html`) shows a
**Study this word** button on the lemma card. That wording dates from
before "Study" meant the vocabulary review feature, when "Study" in
Concordance meant opening a sentence's detail page
(`/<lang>/corpus/concordance/sentence`, the "Study this sentence" link on
each Concordance row). It was never meant to add a word to Study.

Treat the artboard's "Study this word" button as stale wording, not as a
specified feature. Adding a way into Study would need its own product
decision, amending ADR 0141.

## Prior requests

- #3187: "Study this word: let the learner add a single word to Study from Corpus"
