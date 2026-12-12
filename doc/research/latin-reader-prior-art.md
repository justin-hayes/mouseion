# Prior art for annotated Latin readers, corpora and preparation tooling

**Research date:** 2026-12-12

**Scope:** What existing work would let Mouseion skip steps in preparing a Latin
graded reader as a *Mouseion analysis* (map #3857, ticket #3858): annotated
school Latin, hosting corpora, offline preparation tooling, and earlier
projects that annotated a public-domain reader. Licence terms are read from the
instrument in force (ADR 0111): a `LICENSE` file, a Zenodo record, a model card
or the site's own terms page, not from README prose where the two differ.
Hard constraint from the map: no NC or unclear term on anything Mouseion would
publish. Not covered: the analyser survey and reader inventory tickets.

## Answer

1. **No annotated Latin graded reader exists under a usable licence.** No
   lemmatised, tagged or treebanked school reader (Fabulae Faciles, Kirtland,
   other school editions) turned up in
   LDT, UD, LiLa, DCC or Corpus Corporum. The pilot's annotation has to be
   made.
2. **Every off-the-shelf analyser's training lineage touches NC data.** LatinPipe
   (the model behind OLA) is itself CC BY-NC-SA 4.0. LatinCy's models declare MIT
   but are trained on UD Perseus, PROIEL, ITTB, UDante and LASLA, all NC.
   Route (a) therefore cannot publish its output under the map's constraint,
   although OLA, which is LatinPipe output, was admitted under ADR 0132's
   different footing (an *Analysis resource*, deployer-fetched).
3. **The one clean gold resource is thin and mismatched.** The Perseus Latin
   Dependency Treebank 2.1 is natively AGDT, but its licence is
   CC BY-SA 3.0 US at the repository root while its UD conversion is CC BY-NC-SA
   2.5. Treat as unclear (as ADR 0132 does) except as a measuring aid, never as
   shipped content. It holds ~1.5k words of Caesar *BG* 2 and 6.7k of *In
   Catilinam*, plus Sallust, Suetonius, Phaedrus (verse) and others: no reader.
4. **Dictionary/rule lemmatisers split.** Collatinus (GPL-3.0) and Whitaker's
   Words ("any and all use of program and data") are usable; Lemlat is
   CC BY-NC-SA 4.0 and is out. The LiLa Lemma Bank is CC BY-SA 4.0 but its
   lineage includes Lemlat relations (unverified).
5. **Texts: take them from Gutenberg or Perseus, not Corpus Corporum.** The
   transcriptions of old PD readers on Project Gutenberg are free of
   restriction once every Gutenberg reference is removed from derivatives;
   Perseus `canonical-latinLit` is CC BY-SA 4.0 for classical authors only.
   Corpus Corporum's own transcriptions are "non-commercial". Steadman's
   edition of *Fabulae Faciles* (vocabulary, commentary) is NC.
6. **Recommendation.** Mixed route (b)+(d): lemma and morphology *candidates*
   from Whitaker's Words and/or Collatinus (both licensable), human selection
   and syntax by hand, with LDT as an optional overlap check. Route (a) tools
   may be used only as a private review aid if never merged into the published
   layer; that is a policy call for the ADR, not decided here.

## Verdicts by candidate

| Candidate | Licence instrument (source) | Verdict | What it would save |
|---|---|---|---|
| **LDT 2.1** (`PerseusDL/treebank_data/v2.1/Latin`, ~79.7k Latin tokens) | Repo `README.md`: "licensed under a CC BY-SA 3.0 United States License"; "All materials … to which third-parties do not hold copyright are copyright of … Tufts". No `LICENSE` file, TEI headers carry no licence element. Its UD conversion, `UD_Latin-Perseus/LICENSE.txt`, is CC BY-NC-SA 2.5. | **Unclear** (conflicting instruments; matches ADR 0132). Do not publish derived content. | Native AGDT tags and relations; useful as an *error-rate yardstick* if the pilot overlaps its passages. No reader in it. |
| UD_Latin-Perseus | `LICENSE.txt`: CC BY-NC-SA 2.5 | **NC, out** | none |
| UD_Latin-PROIEL | README: CC BY-NC-SA 3.0 | **NC, out** | none |
| UD_Latin-ITTB | README: CC BY-NC-SA 3.0 (Aquinas; not school Latin anyway) | **NC, out** | none |
| UD_Latin-UDante | README: CC BY-NC-SA 3.0 | **NC, out** | none |
| UD_Latin-LLCT | README: CC BY-SA 4.0 (Early Medieval charters) | Licence OK, content irrelevant | none |
| UD_Latin-CIRCSE | `LICENSE.txt`: CC BY-SA 4.0 (*Germania*, Seneca; 29k tokens) | OK, already known (ADR 0132) | A small clean gold set for a prose parse check only. |
| **LatinPipe** model (`ufal/evalatin2024-latinpipe`, LINDAT `11234/1-5671`) | Code MPL-2.0; README: model under CC BY-NC-SA 4.0 | **NC, out** for route (a) | none; OLA was admitted by a different rule (ADR 0111/0132). |
| **LatinCy** `la_core_web_lg` (HF model card) | `license: mit`; trained on UD Perseus, PROIEL, ITTB, LLCT, UDante, CIRCSE + LASLA | **Unclear / NC lineage** (MIT label, NC training data); out under the map | none |
| **latincy-readers** (MIT, `diyclassics/latincy-readers`) | `LICENSE` MIT | Code OK | Loaders for Perseus TEI, Gutenberg, Wikisource, plaintext, CAMENA, UD; a corrections store (`cache/correction_store.py`, `.conlluc`) that could back a human review step. Emits UD columns, not AGDT. |
| CLTK (MIT) / `latin_text_latin_library` | CLTK MIT; corpus repo `LICENSE.md`: Public Domain Mark 1.0, but `thelatinlibrary.com/about` says texts were drawn from many sources, some contributor-submitted | Code OK; **corpus unclear** (PD mark asserted by the repo, not by the site) | CLTK tokeniser/lemmatiser as a candidate generator; Latin Library text not safe to publish. |
| **Collatinus** (`biblissima/collatinus`) | `LICENSE`: GPL-3.0; `lemmes.la` header: GPL | Usable as an offline tool; output lemma strings carry no copyleft claim in practice, but the ADR should say so | Lemma and morphological candidates, lexicon for ~all classical prose. |
| **Whitaker's Words** (`mk270/whitakers-words`) | README: "Permission is hereby freely given for any and all use of program and data." | **OK** | Lemma and POS/morph candidates with no disambiguation. |
| **Lemlat 3** (`CIRCSE/LemLat3`) | README: CC BY-NC-SA 4.0 | **NC, out** | none |
| **LiLa Lemma Bank** (Zenodo `10.5281/zenodo.8300851`, repo) | Repo licence CC BY-SA 4.0; Zenodo "License updated (CC-BY-SA)", licence id `other-open` | **Licence OK; lineage unverified** (the README documents a Lemlat relation table) | Canonical lemma identifiers and a lemma list to normalise to. |
| **OLA v0.2.0** | Zenodo: CC BY-SA 4.0; model lineage is LatinPipe (NC) | Already admitted (ADR 0132); not a precedent for a *Mouseion analysis* | Existing; covers 221 classical Works, no readers. |
| **Perseus `canonical-latinLit`** (CC BY-SA 4.0 per repo licence) | repo licence | OK for classical authors; no school readers | Clean TEI/CTS hosting for classical-idiom text. |
| **Open Greek and Latin** `First1KGreek` (CC BY-SA 4.0) | repo licence | Greek; irrelevant here | none |
| **Corpus Corporum** (`mlat.uzh.ch`, own "License" section) | Own transcriptions "Creative Commons Share-Alike … reused freely (but non-commercially)"; other texts "public domain or … granted us by their owners" | **NC / unclear** | none (uneven TEI; downloads "for non-commercial use") |
| **CAMENA** (`camena-neolatinlit`; original site terms) | CC BY-SA (3.0 site, 4.0 repo) for texts | Licence OK; Neo-Latin, raw uncorrected text, no school readers | none |
| **Dickinson College Commentaries** (`dcc.dickinson.edu/terms-use`) | CC BY-SA (version unstated); site "free educational use" | Licence OK for DCC's own material; unclear for embedded third-party text | Core vocabulary lists and notes for the texts it edits. Not a lemmatised dataset; no bulk download found. |
| **Project Gutenberg** (e.g. Ritchie *Fabulae Faciles* #8997, Kirtland ed. 1903) | PG licence §1.C: derivatives free once all "Project Gutenberg" references are removed; eBook page: "Public domain in the USA" | **OK** (strip PG boilerplate and name) | The cleanest source of a PD reader's Latin text. |
| **Wikisource (Latin)** | Wikimedia Terms of Use: text CC BY-SA 4.0 (plus GFDL); PD texts OK | OK | Alternate transcriptions; quality varies. |
| Steadman, *Fabulae Faciles* with vocabulary and commentary (2024) | Own copyright page: CC BY-NC-SA 3.0 | **NC, out** | none |
| `fabulaefaciles.com` (transcribed PD readers) | no licence statement found on the pages read | **Unclear, out** | none |

## What each usable item would save

- **Whitaker's Words / Collatinus:** the candidate-generation half of route (b):
  every token gets its possible lemmas and morphology offline, so the human
  pass is selection rather than typing. Neither disambiguates.
- **LDT:** nothing to ship, but its Caesar and Cicero passages can calibrate the
  error rates the sample task measures, if the pilot reader reuses them.
  Needs a licence ruling before even private use is treated as clean.
- **latincy-readers:** a corpus loader and a correction-store design to
  imitate; its model layer is not usable.
- **Gutenberg/Perseus text:** removes the need to self-digitise; only scans
  are out of scope per the map.
- **Nothing found** would give a ready tokenisation with split enclitics,
  Citation scheme or AGDT-tag conversion.

## Converters to CoNLL-U with AGDT tags

None found that targets OLA's shape. `UD_Latin-Perseus` is a one-way
conversion *from* AGDT to UD that loses the AGDT labels; `latincy-readers`
reads UD only. Mouseion's `native_agdt` path (ADR 0122) already consumes
OLA's AGDT form, so a small script from an AGLDT-style XML or hand-edited
table to that CoNLL-U shape is the likely gap, and it is Mouseion's to write.

## Earlier projects that annotated a PD reader

None found. The Perseus AGLDT annotated classical authors, never graded
readers; LiLa and LASLA cover classical and medieval authors; Steadman's
vocabulary-and-commentary editions annotate readers for human reading, not
as linguistic data, and are NC. The closest precedent is Mouseion's own OLA
import (a published, pinned, citable layer) and the Greek map's draft.

## Open uncertainties

- **LDT's real licence.** The repository says CC BY-SA 3.0 US; the UD
  conversion says NC 2.5. A ruling is needed whether Mouseion may even use LDT
  privately as a yardstick.
- **Collatinus and the GPL on its data.** Whether lexicon-derived lemma strings in
  a CC BY-SA layer count as a derivative is a legal reading for the ADR.
- **LiLa lineage:** which of its lemmas descend from Lemlat.
- **Candidate readers' own licences** (the reader inventory ticket owns this),
  including whether DCC-edited versions of a text add restrictions.
- **A private LatinPipe/LatinCy pre-pass.** Whether using an NC model as a
  disposable *suggestion* that a human fully reviews taints the result is not
  settled by ADR 0111, which only addresses deployer fetch.

## Sources (fetched 2026-12-12)

- `PerseusDL/treebank_data` `README.md`, `v2.1/Latin/README.md`, `v2.1/Latin/texts/*.xml`
- `UniversalDependencies/UD_Latin-{Perseus,PROIEL,ITTB,UDante,LLCT,CIRCSE}` README and `LICENSE.txt`
- `ufal/evalatin2024-latinpipe` README; HF card `latincy/la_core_web_lg`
- `diyclassics/latincy-readers` README and tree
- `biblissima/collatinus` `LICENSE`, `lemmes.la`; `mk270/whitakers-words` README
- `CIRCSE/LemLat3` README; `CIRCSE/LiLa_Lemma-Bank` README; Zenodo 8300851 and 15183688
- `cltk/latin_text_latin_library` `LICENSE.md`; `thelatinlibrary.com/about.html`
- `mlat.uzh.ch` home page License section; `nevenjovanovic/camena-neolatinlit`; DCC terms page
- Project Gutenberg license §1.C and eBook #8997; Steadman PDF copyright page
