# What structure OGA and OLA lose compared with their upstream TEI

**Research date:** 2026-12-03

**Scope:** Wayfinder ticket #3165, under the classical EPUB map (#3030). For the
18 Works in Mouseion's Classical catalog (7 Greek, 11 Latin): what paragraph,
heading, speaker and line structure the pinned OGA (`oga_src` v0.2.0) and OLA
v0.2.0 CoNLL-U sources lose against the Perseus TEI they derive from, and whether
that TEI could be aligned to the CoNLL-U by token as an additive structure layer
that never changes the analysis text (#3033). Primary sources only: the pinned
files, the OGA and OLA Zenodo archives (read with HTTP Range requests), and the
Perseus TEI. Downloads were treated as untrusted data and read only by scripts
kept elsewhere.

## Answer

- **Markers in the CoNLL-U: none.** OGA's comments are `source`, `text` and
  `sent_id`; its MISC field is `t_n|head|ref=`. OLA's comments are `absolute_id`,
  `clause_id` and `file`; its MISC field is `t_n`; the PAULA layers in the
  archive are token, text, postag, lemma, IPA, dependency and CTS only. No file
  carries a paragraph, heading or speaker marker.
- **Speaker labels survive only as ordinary tokens.** Where the TEI prints a
  `<label>` (the four dialogues Crito, Phaedo, Meno, and the Latin *De
  Amicitia*), its text is a sentence of its own in the CoNLL-U (`ΣΩ .`,
  `ΜΕΝ [0] .`). The label is the only trace of a speaker: the TEI's `<said
  who="#Σωκράτης">` identity is lost, and `<said>` turns with no printed label
  (Symposium narration, Republic, most of *De Amicitia*) leave nothing.
- **No verse Work is in the catalog, and no pinned citation reaches line level.**
  Greek citations stop at Stephanus page (Plato) or book.chapter.section
  (Xenophon); Latin citations stop at section or chapter. Verse lines survive
  only as quotations inside prose, and those lines are lost.
- **Each pinned source is its upstream Perseus edition's text, near
  letter-for-letter.** Every Work's CoNLL-U text matches the TEI leaf by leaf
  once editorial alternatives are resolved. The TEI file is bundled in the same
  Zenodo records.
- **Alignment by token is feasible for what the TEI marks at sentence
  boundaries, but the gain is small.** Speaker turns and Perseus paragraph
  milestones fall on CoNLL-U sentence starts about 99% of the time. In Caesar and
  Tacitus the TEI `<p>` is the citation section, so it adds nothing the token
  citations do not already carry.
- **Licence: the same.** Perseus TEI, OGA and OLA text are all CC BY-SA 4.0,
  already registered as share-alike Source content. A structure layer from the
  TEI adds no new licence class.

## Evidence

### 1. The catalog's pinned sources

- `internal/classical/manifest.jsonl` has 35 entries: 7 Greek Works (Xenophon
  *Anabasis*, Plato *Apology*, *Crito*, *Phaedo*, *Symposium*, *Meno*,
  *Republic*), 11 Latin Works (Caesar *Gallic War*; Cicero *Against Catiline*,
  *Archias*, *Caelius*, *Milo*, *De Amicitia*, *De Senectute*; Sallust
  *Catiline*, *Jugurthine War*; Tacitus *Agricola*, *Germania*), plus
  per-book entries of the Anabasis and Republic. All are prose or dialogue.
- Greek: layer `oga-src-v0.2.0-text`, `mgbilby/oga_src` tag `v0.2.0`, commit
  `223d2258…`, seven files `tlgXXXX.tlgYYY.perseus-grc2_oga020_src.conllu`. I
  downloaded all seven; every size and SHA-256 matches `layers.json`.
- Latin: layer `ola-v0.2.0`, Zenodo `10.5281/zenodo.15183688`
  (3,857,914,226 bytes). For each Work the pin is one CoNLL-U member and one
  PAULA CTS member (`…tok01_cts01.xml`). I fetched all 11 Works' pair by Range
  request using the manifest's offsets; every SHA-256 matches.
- Parsers: `internal/ancientgreek/ogasrc.go` reads the OGA `ref=` per token;
  `olasrc.go:53` joins each token's `t_<n>` to its PAULA citation, and
  ignores every comment except `absolute_id`.

### 2. Markers in the CoNLL-U (question 1)

- **OGA** (all seven files): the only comment keys are `# source`, `# text` and
  `# sent_id`. Every token line has ten columns; MISC is
  `t_<id>|<head or e_<n>>|ref=<cite>`. Ellipsis nodes appear as tokens with
  surface `[0]`, `[1]` (tag `-`); `ogasrc.go` drops them from the text.
- **OLA** (all 11): the only comment keys are `# absolute_id`, `# clause_id`,
  `# file`; MISC is `t_<n>`. The PAULA CTS layer is a `featList` of
  `<feat href="#t_n" value="1_1_1"/>`.
- **OLA archive layers** for a Work (Caesar, listed from the `workspace/ola.zip`
  central directory): `text`, `tok01`, `tok01_postag01`, `tok01_lemma01`,
  `tok01_ipa01`, `dep…`, `tok01_cts01`, and `anno_*` metadata. There is no
  paragraph, heading or speaker layer. The OLA README states the CTS structure
  and metadata were "retrieved automatically from the original texts".
- **Speaker labels, OGA.** Counts of sentences that are only an upper-case
  label, against the TEI's `<label>` elements (OGA's own copy of the TEI):

  | Work | CoNLL-U label sentences | TEI `<label>` | TEI `<said>` |
  |---|---|---|---|
  | Crito | 102 (ΣΩ 53, ΚΡ 49) | 102 | 102 |
  | Phaedo | 92 (ΦΑΙΔ 75, ΕΧ 17) | 93 | 93 |
  | Meno | 568 (ΣΩ 285, ΜΕΝ 207, ΠΑΙ 52, ΑΝ 24) | 570 | 570 |
  | Symposium | 6 (ΑΠΟΛ 4, ΕΤΑΙ 2) | 6 | 56 |
  | Republic, Apology, Anabasis | 0 | 0 | 278 (Republic only) |

  Meno's label sentences read `ΜΕΝ [0] .`, the label plus an ellipsis node, which
  the existing `isSpeakerLabel` (`coverage.go:287`) already accepts. The
  Republic's 278 `<said who>` wrap each Stephanus page of narration; they mark
  no change of speaker.
- **Speaker labels, OLA.** Only *De Amicitia* has `<label>` (FANNIUS 5,
  LAELIUS 4, SCAEVOLA 5 = 14); each is a tagged proper-noun token in the
  CoNLL-U. The same TEI has 128 `<said who>` turns, so 114 turns have no marker.
- **Headings.** The TEI `<head>` elements are titles and book titles
  (`COMMENTARIUS PRIMUS`, `Κύρου Ἀναβάσεως Α`, `Κρίτων`). They sit outside the
  citation leaves and are absent from the CoNLL-U.
- **Editorial apparatus.** The Perseus Latin TEI carries `<note>`, `<app>`,
  `<choice>` (`<abbr>`/`<expan>`, `<orig>`/`<reg>`), `<add>`, `<del>`, `<sic>`,
  `<gap>` and `<pb>`. For example, *Against Catiline* has 481 notes and 82
  apparatus entries; *Caelius* has 628 `<foreign>`. The CoNLL-U carries one
  resolved reading. The Greek `<del>` text (Anabasis: 63; for example the
  recapitulating opening sentence of Book 2, TEI section 2.1.1) is omitted
  entirely from the CoNLL-U. That is why OGA's Anabasis has 1,457 citations
  where the TEI has 1,469 leaf sections: I checked that each of the 12 missing
  sections has no text once `<del>` is removed.

### 3. Citation depth and verse (question 2)

Distinct citations carried by the pinned layer, and the TEI division and
milestone detail behind them:

| Work | CoNLL-U citation | Count | TEI detail the CoNLL-U lacks |
|---|---|---|---|
| Xenophon, *Anabasis* | book.chapter.section | 1,457 | 167 `milestone para` (161 in kept leaves), 12 `<del>`-only sections |
| Plato, five dialogues | Stephanus page number | 12 to 62 | section letters (`17a`), 3 to 592 `milestone para` |
| Plato, *Republic* | book.page | 278 | 1,355 section letters, 4,234 para milestones |
| Caesar | book.chapter.section | 2,150 | none (`<p>` = section) |
| Cicero, six works | section (*Catiline*: oration.section) | 32 to 115 | chapter and para milestones |
| Sallust | chapter | 60 and 67 | 443 and 755 section milestones |
| Tacitus | chapter.section | 212 and 185 | none |

- No Work in the catalog is verse, so the question of laying out verse lines
  from token citations does not arise for the current catalog.
- Verse quotations inside prose are marked `<l>` in the TEI: Republic 92,
  Meno 15, Symposium 10; *De Senectute* 23, *De Amicitia* 5, *Caelius* 5. The
  CoNLL-U gives them only the surrounding section's citation. Only 5 of 92
  Republic `<l>` starts fall on a sentence boundary.
- Latin verse Works would have line citations in OLA: the OLA query table lists
  the *Aeneid* (`phi0690.phi003.perseus-lat2`) with CTS shape `1-12_1-952`, book
  and line. I did not fetch an OLA verse CoNLL-U, and OGA verse is unchecked,
  so the line-level claim for a verse Work is **inferred** from that table.

### 4. Upstream TEI file and edition (question 3)

- Both archives bundle the TEI they were built from:
  `original_Greek_files.zip` in OGA (`canonical-greekLit-0.0.11376425141`) and
  `original_Latin_files.zip` in OLA (`canonical-latinLit-0.0.13267625203`). Both
  are Perseus canonical-lit repositories; the Greek Works are `perseus-grc2`
  (Burnet's Plato, Marchant's Xenophon, per the CTS records); none is First1KGreek.
- Latin editions, per the manifest and the CTS `__cts__.xml` (Caesar's
  verified: Holmes 1914): `perseus-lat2` for Caesar, *Catiline*, *Archias*,
  *Caelius*, *Milo*, *De Amicitia*; `perseus-lat1` for *De Senectute*, *Agricola*,
  *Germania*; `perseus-lat3` for Sallust.
- These TEI revisions differ from the revision Mouseion pins for translations
  (`canonical-greekLit@0189b9c8`, `canonical-latinLit@8cef5162`). The Mouseion
  pin does not include any `grc2` or `lat*` TEI, so a structure layer would need
  a new pin. For Greek I ran the analysis against both OGA's own copy and the
  `0189b9c8` revision: the results are the same.

**Alignment of text** (letters only, NFD, case-folded, punctuation dropped;
TEI `<note>` and `<head>` excluded, Greek `<del>` excluded):

| Source | Leaves identical to the TEI |
|---|---|
| Greek, 7 Works | Apology 26/26, Crito 12/12, Symposium 52/52, Republic 278/278, Phaedo 61/62 (elision marks ignored), Meno 30/31, Anabasis 1,456/1,457 |
| Latin, 11 Works | Agricola 212/212, Germania 185/185, *De Amicitia* 104/104, *De Senectute* 85/85, *Archias* 32/32, Caesar 2,149/2,150, *Milo* 104/105, Sallust 53/60 and 51/67, *Against Catiline* 83/115, *Caelius* 50/80 |

Every difference I looked at is an editorial alternative: the TEI text I
extracted includes both `<abbr>` and `<expan>` or `<orig>` and `<reg>` of a
`<choice>`, and the CoNLL-U carries one (`M.Marci` against `Marci`; `C. Gaium`
against `Gaium`). Citation keys match one-to-one (Latin: all Works; Greek: all
except the 12 Anabasis `<del>`-only leaves). I did not resolve `<choice>` fully,
so the 7 to 32 differing leaves per Work are **inferred** to be the same cause,
checked by diff on *Caelius* 3 and *Catiline* 1.7.

OLA also ships the mapping directly. `workspace/ola/laula/<work>/…tok01.xml` holds
one mark per token with an XPointer `string-range` into the TEI text
(`t_1` → `Gallia`, characters 1 to 6 of the first section). The OGA README
describes `workspace/oga/laula` the same way ("useful only if you need to link
tokens to the paratext of the original Greek files"). I confirmed the Latin file
for Caesar; I did not fetch the OGA one. Mouseion does not fetch either layer.

### 5. Where TEI structure lands against the cut (the alignment test)

For each TEI structure element I mapped its start to a letter offset inside its
citation leaf and asked whether that offset is a CoNLL-U sentence start. This
matters because the contract (#3033) never splits a sentence. (Works whose leaves
did not match letter for letter, such as *Caelius*, were skipped leaf by leaf.)

| Element | Greek | Latin |
|---|---|---|
| `<said>` / `<label>` | Crito 102/102, Phaedo 91/92, Meno 568/570, Republic 274/278 | *De Amicitia* said 126/128, label 13/14 |
| `<milestone unit="para">` | Anabasis 161/161, Apology 73/73, Phaedo 592/592, Symposium 236/236, Republic 4,222/4,234 | *Archias* 9/9, *Catiline* 5/5 |
| `<milestone unit="chapter">` | n/a | *De Senectute* 23/23, *Milo* 37/37, *De Amicitia* 26/27 |
| `<p>` where a citation holds several | n/a (Plato `<p>` = `<said>`) | Sallust 80/83 and 99/99, *De Senectute* 104/111, *De Amicitia* 131/133 |
| `<p>` equal to a citation section | Anabasis 1,445/1,456 | Caesar 1,959/2,149; Agricola 108/213; Germania 105/191 |
| Stephanus section letters | Apology 17/125, Phaedo 76/298, Republic 470/1,355 | n/a |
| `<pb>` | n/a | 4 to 11 of 43 to 70 |

- A citation **chapter** starts at a sentence start in 395/396 Caesar cases,
  53/59 *Catiline*, 61/66 *Jugurthine War*, 41/45 *Agricola*, 6/6 Anabasis
  books and 44/44 Anabasis chapters (computed from the citations alone). The
  finest citation level starts mid-sentence in 190/2,149 Caesar sections and
  about half of Tacitus's, 11/1,406 Anabasis sections.
- So the Perseus `<p>` in Caesar, Tacitus and Xenophon is the citation section. The
  paragraph structure those texts have in print (chapters) comes from the
  citation, not from the TEI. The TEI adds real paragraphing only where
  `<p>` or a `milestone para` is finer than the citation: the Plato dialogues'
  turns and paragraphs, and Sallust, Caelius, *De Amicitia* and *De Senectute*.

### 6. Licence (question 4)

- Perseus `canonical-greekLit` (pinned `0189b9c8`) and `canonical-latinLit`
  (OLA's bundled copy has a `license.md` with the CC BY-SA 4.0 legal code) both
  state in their README: "Unless otherwise indicated, all contents of this
  repository are licensed under a Creative Commons Attribution-ShareAlike 4.0
  International License." Only 1 of the 18 Works' TEI files (the
  Anabasis `grc2`) has its own `<licence>` element, also CC BY-SA 4.0.
- OLA's README and Zenodo record: CC BY-SA 4.0 "for more details, look also at
  the repositories of the base texts". OGA's README: CC BY-SA 4.0; its Zenodo
  record's licence field reads `other-at`, which conflicts with its own README.
  (`doc/third-party-data.md` already records the `oga_src` Zenodo record as
  `cc-by-sa-4.0`.)
- `doc/third-party-data.md` already registers the OGA and OLA text as Source
  content with share-alike posture and the annotations as Analysis resources
  with an `unclear` restriction (the AGDT/LatinPipe lineage). A TEI structure
  layer would be Perseus Source content, share-alike like the text, with no
  link to the unclear annotation lineage. The underlying editions (Burnet
  1903-10, Marchant 1904, Holmes 1914, Clark 1908-18, Ahlberg 1919, Furneaux
  1900, Falconer 1923) pre-date 1927; I did not verify each print copyright.

## Gaps and inferences

- **Verified:** the pinned files' hashes; the markers and layers named; the
  alignment tables above (my scripts, run on the downloaded files); licence texts.
- **Inferred:** that all residual leaf differences are `<choice>` alternatives
  (checked on two examples); the line-level citation of verse Works (from the
  OLA table only); the Latin edition per Work other than Caesar (from the
  manifest and its CTS notes).
- **Not checked:** OGA's `laula` layer; any verse CoNLL-U; how the TEI structure reads
  in KOReader (the prototype's job).
