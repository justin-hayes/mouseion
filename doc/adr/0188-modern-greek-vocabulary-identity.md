# ADR 0188: Modern Greek vocabulary identity

Status: **Accepted** · Date: 2026-12-13 · Author: Justin + OpenCode

Decided in [spec #3927](https://github.com/justin-hayes/mouseion/issues/3927)
and recorded in [issue #3949](https://github.com/justin-hayes/mouseion/issues/3949).
Every later ticket in that spec cites one of this ADR's §1–§8 and is blocked by
it. So are the three lemma-rewriting tickets of the Greek analysis-repairs spec
([#3926](https://github.com/justin-hayes/mouseion/issues/3926)): the
dictionary-backed lemma repair, the lemma-exception table and the
enclitic-accent fix, which rest on §2.

Applies [ADR 0186](0186-italian-vocabulary-identity.md) §1 to Greek
mediopassive voice. Amends [ADR 0073](0073-modern-greek-language-support.md)'s
canonicalization section: the Greek profile may now rewrite lemmas (§2). Builds
on [ADR 0065](0065-german-pre-1996-sharp-s-canonicalization.md),
[ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md),
[ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md),
[ADR 0137](0137-idioms-are-study-items.md),
[ADR 0154](0154-study-material-follows-its-occurrence-across-analysis-updates.md),
[ADR 0160](0160-study-frequency-floor.md),
[ADR 0172](0172-german-adjectival-nouns.md) and
[ADR 0173](0173-modern-language-glosses-receive-dictionary-senses.md).

## Context

ADR 0073 shipped Modern Greek with a canonicalization profile that "normalizes
case and sigma but does not rewrite lemmas". The Greek probe (90 reviewed
sentences, 711 targets) showed that leaving the lemmatiser's output untouched
gives Greek learners the wrong vocabulary identities in ways only a policy
decision can settle:

- **Opaque mediopassive verbs collapse onto the active.** *Χάθηκα* ("I got
  lost") is studied as *χάνω* ("lose"); *βρίσκομαι* ("be located") would be
  *βρίσκω* ("find"), and *παντρεύομαι* ("marry") would be *παντρεύω* ("marry
  off").
- **Formal doublets show the wrong headword.** The lemmatiser gives contract
  verbs their formal *-ώ* form (*μιλώ*, *ρωτώ*, *αγαπώ*: 26 targets), and *λέω*
  becomes *λέγω*. The card then shows *μιλώ* glossed "a more formal variant of
  *μιλάω*".
- **Lexicalised participles are lost or invented.** *κουρασμένος* ("tired")
  becomes *κουράζω* VERB, and *αγαπημένος* and *παντρεμένος* get invented
  lemmas.
- **Clitic idioms are unreachable.** Greek has no infinitive, so *μου τη δίνει*
  ("it gets on my nerves"), *την πάτησα* ("I got caught out") and *τα φτιάχνω*
  ("get together") are always multiword. None is in the Dictionary index, and a
  person-fixed clitic (*μου*) would match only first-person text.
- **All-caps and polytonic text are mis-analysed.** *ΕΙΝΑΙ* and *ΒΡΙΣΚΕΤΑΙ*
  become unknown nouns, and polytonic *ψωμὶ* and *καὶ* get wrong parts of
  speech. Fixing only the lemma leaves the UPOS wrong.
- **Some identities need an explicit decision:** interrogatives, months and
  feasts, nominalised neuters, diglossic pairs and names.

The Dictionary index has 1,627 *-μαι* verb headwords: 748 are only "passive of
X"; 770 have their own senses, 253 with no active (deponents) and 517 with an
active; 77 are alt-of doublets.

## Decision

### 1. Mediopassive voice under ADR 0186 §1

Greek mediopassive verbs follow [ADR 0186](0186-italian-vocabulary-identity.md)
§1: an opaque one with its own single-word headword is a **Full lemma**, a
compositional one keeps the active verb.

- **Deponents** (only an *-ομαι* headword exists) are a lemma fix, not a policy
  question.
- **Compositional passives keep the active.** A headword the dictionary lists
  only as "passive of X" is X: *γράφτηκε*, *πλύθηκα* and *χτίστηκε* count as
  *γράφω*, *πλένω* and *χτίζω*.
- **Opaque mediopassives become Full lemmas from a closed, reviewed list.**
  Candidates are *-ομαι* headwords with their own senses and an active headword
  whose senses differ; a candidate joins the list only after review, and a new
  entry needs that evidence, reviewed and committed.
  - The seed list is *βρίσκομαι*, *χάνομαι*, *παντρεύομαι*, *δυσκολεύομαι* and
    *χαίρομαι*.
  - *λυπάμαι* and *φοβάμαι* arrive through the doublet table (§3).
  - *μεταφράζομαι* and *ντύνομαι* are excluded as compositional: *μεταφράστηκε*
    and *ντύθηκα* stay *μεταφράζω* and *ντύνω*.

**Recovery.** A token is recovered when its lemma is a listed active and its
surface has mediopassive morphology. Recovery reads `Voice=Pass` or a
mediopassive ending, because second-person singular forms are tagged active
(*σκέφτεσαι*). The raw lemma is preserved; only the canonical lemma becomes the
Full lemma.

A mediopassive Full lemma is one word with no clitics to mark. The Dictionary
index looks up the mediopassive headword's own senses, as Italian Full lemmas
do; when it has none, the card uses the contextual Gloss
([ADR 0173](0173-modern-language-glosses-receive-dictionary-senses.md)).

### 2. The profile may rewrite lemmas

This amends ADR 0073, whose Greek profile "does not rewrite lemmas". The Greek
producer may replace the lemmatiser's lemma from **committed, reviewed,
dictionary-derived artifacts**:

- the form → headword table (the dictionary-backed lemma repair, #3926);
- the lemma-exception table (#3926);
- the enclitic-accent rule (#3926);
- this ADR's tables and lists (§1, §3, §4).

The raw lemma is always preserved, and the source text is never rewritten. No
rule decides a rewrite at run time from anything but these artifacts.

### 3. Doublet table

A **closed table** in the Greek profile maps formal and variant headwords to
the dictionary's main headword, in the canonical lemma only: *μιλώ* → *μιλάω*,
*λέγω* → *λέω*, *χτες* → *χθες*, *φοβούμαι* → *φοβάμαι*, *γονιός* → *γονέας*.
The identity follows the dictionary: *γονέας* is the main headword, so
*γονιός* joins it.

- It is generated from the Dictionary index's alt-of senses, then reviewed and
  committed, as the German pre-1996 table
  ([ADR 0065](0065-german-pre-1996-sharp-s-canonicalization.md)) and the
  French 1990 table are.
- It is applied identically in Go and the producer, and the canonicalization
  parity test pins the two sides together.
- **True diglossic pairs** with their own headwords stay separate: *ύδωρ* and
  *νερό* are two words with their own glosses.
- The table and the dictionary-backed lemma repair produce the same headword.

### 4. Lexicalised participles

A **closed, dictionary-sourced list** of *-μένος* headwords with their own
senses (*κουρασμένος*, *αγαπημένος*, *παντρεμένος*, *χαμένος* …) gives those
tokens the participle headword as canonical lemma, with the UPOS kept.
Participles the dictionary lists only as verb forms (*μορφωμένος*) stay with
the verb. This mirrors German adjectival nouns
([ADR 0172](0172-german-adjectival-nouns.md)): a closed list, not a run-time
rule.

### 5. Clitic Idioms

Greek clitic idioms are always multiword headwords, so they are **Idioms**
([ADR 0186](0186-italian-vocabulary-identity.md) §1,
[ADR 0137](0137-idioms-are-study-items.md)) from the reviewed-idioms source:
*μου τη δίνει*, *την πάτησα*, *τα φτιάχνω*. Their tokens keep their own
identity: *την πάτησα* keeps *πατάω*, and *πλάκα* in *κάνει πλάκα* and *βουνά*
in *πήρε τα βουνά* stay vocabulary. Idiom changes need no Analysis update.

A **weak-pronoun word class** in Greek idiom headwords lets a person-fixed
indirect-object clitic (*μου*) match any person (*σου*, *του*, *της*, *μας*,
*σας*, *τους*), so *σου τη δίνει* matches the Idiom *μου τη δίνει*. Object
clitics (*τη*, *τα*) stay literal. The class shares the mechanism of the
reflexive word class planned for French in ADR 0187
([#3916](https://github.com/justin-hayes/mouseion/issues/3916)), so the idiom
matcher gains one concept, not two.

### 6. Tagging-input normalisation

Before tagging, the producer normalises the text it hands the tagger **code
point for code point**, so every source offset survives:

- polytonic → monotonic: grave and circumflex become acute, and breathings and
  iota subscript are dropped;
- all-caps runs → lowercase, with the accent restored only when the dictionary
  maps the bare key to exactly one accented headword form. An ambiguous word
  (*ΠΟΤΕ*, *ΠΟΥ*) is left to the tagger and never given a guessed accent.

Surfaces and source text come from the original, so cards show the sentence
exactly as printed and targets anchor.

It ships only with a **precision report** on headings and a polytonic sample.
If that measurement is not run, the normalisation does not ship; instead, an
all-caps sentence without terminal punctuation is excluded as vocabulary
evidence.

### 7. Accepted identities and limits

- *πού*, *πώς* and *πότε* are vocabulary.
- Months and feasts are PROPN.
- Nominalised neuters take the adjective's identity.
- Greek has no NER: names tagged NOUN merge into the common noun
  (*Νίκη*/*νίκη*), and this is tracked in the golden corpus.

### 8. Versioning

Each identity change raises the **Greek normalization version**, and existing
Greek Books are offered an **Analysis update**
([ADR 0107](0107-analysis-pipeline-identity-and-analysis-updates.md));
Italian, French and German Books are offered nothing. The update carries the
learner's Lemma corrections and Occurrence exclusions on unchanged words
([ADR 0126](0126-analysis-updates-carry-decisions-onto-identical-tokens.md)).

Study state stays with its identity
([ADR 0154](0154-study-material-follows-its-occurrence-across-analysis-updates.md)):
a learner with *χάνω* in Study keeps it when some occurrences move to
*χάνομαι*. The new word enters Study under the normal rules, including the
Study frequency floor ([ADR 0160](0160-study-frequency-floor.md)). Idiom
changes need no Analysis update.

## Consequences

- Identities stay `(language, canonical lemma, upos, lexical discriminator)`.
  There is no schema change, migration, table or enum.
- Greek follows the same opaque/compositional rule as Italian and French.
- The Greek profile now rewrites lemmas, but only from committed, reviewed
  artifacts, with the raw lemma preserved.
- Every Greek identity change is a normalization-version bump and a
  learner-confirmed Analysis update, not a silent rewrite.
- Italian, French and German identities are unchanged.
- Known limits stay recorded rather than fixed: there is no Greek NER or
  capitalisation heuristic for names, no PROPN → NOUN list for months and
  feasts, no NOUN identity for nominalised neuters (*το καλό*), and
  Katharevousa inflections absent from the Dictionary index (*ύδατος*) are not
  repaired.

## Alternatives considered

- **Keep ADR 0073's "does not rewrite lemmas".** Rejected: the doublet,
  participle and mediopassive decisions, and the analysis repairs, cannot be
  made without rewriting the canonical lemma.
- **Group every mediopassive under the active.** Rejected: *χάνομαι* "get
  lost" and *βρίσκομαι* "be located" are the headwords a learner needs, as
  Italian *pentirsi* is (ADR 0186 §1).
- **Make every *-ομαι* headword with its own senses a Full lemma.** Rejected:
  many are compositional (*ντύνομαι*, *μεταφράζομαι*); the list is closed and
  reviewed instead.
- **Show the everyday form of a doublet rather than the dictionary's main
  headword.** Rejected: the identity follows the dictionary, so the table and
  the dictionary-backed lemma repair agree.
- **A person-fixed clitic Idiom.** Rejected: *μου τη δίνει* would match only
  first-person text.
- **Ship input normalisation without measurement.** Rejected: it never ships on
  intuition; the all-caps exclusion is the fallback.
