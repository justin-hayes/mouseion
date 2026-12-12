# Public-domain Latin graded readers: digitisation inventory

**Research date:** 2026-12-12

**Ticket:** #3860 (map #3857, *Latin graded readers as a Mouseion analysis in the Classical catalog*)

**Question:** Which public-domain Latin graded or school readers have clean, structured, rights-clear digitisations that could be the pilot?

**Method:** Reuses the Greek inventory (#2300). Repository LICENSE files, READMEs and file trees were read at the pinned commits through the GitHub API. Project Gutenberg texts were downloaded into their own directories and read as data only (`head`, `grep`, `wc`). Archive.org item metadata came from `archive.org/metadata/<id>`. Author death dates came from Wikidata or a cited biography. Word counts are `wc`-style whitespace counts of the Latin reading text only (headings and section numbers excluded unless stated), so they are approximate. Ørberg and other in-copyright courses are out of scope. The follow-up questions from #3858 (Dickinson College Commentaries and Gutenberg outside the US) are answered in §5 and §6.

---

## 1. Executive summary

- **Only one digitisation is both rights-clear and structurally clean in a way that fits the pilot: Sonnenschein, *Ora Maritima* (1902) and its sequel *Pro Patria* (1903/1907).** Repository `FergusJPWalsh/sonnenschein` @ `025c9e28a` carries **CC BY-SA 4.0** (a `LICENSE.md` file and the README). The text is fully macronised, one paragraph per line, with `chapter.section` references that follow the print's own chapter and section numbers. The author died in 1929, so the print is public domain in the EU and the UK as well as the US. *Ora Maritima* is about 4,100 Latin words. *Pro Patria* is about 8,200.
- **Caveat on Sonnenschein:** it is not strictly prose-only. A few quoted verse couplets (marked with `<br>` and with breves added) sit inside the narrative: 2 places in *Ora Maritima*, 5 in *Pro Patria*. The pilot's "prose only" rule means these lines have to be dropped, flagged or excluded. The macrons are the digitiser's editorial layer (the README lists "Add macrons: done"), not a copy of print, so their accuracy is unreviewed. There is no tokenisation, lemmatisation or tagging yet (README: "to do"), and no English translation (the Latin is original composition).
- **Next best: Ritchie's *Fabulae Faciles*, Kirtland edition (1903), on Project Gutenberg #8997.** About 11,850 Latin words in 100 numbered sections across four myths. The Gutenberg text has no clean-licence problem for the US, but it marks long vowels with **acute accents** (é ó í á ú), not macrons, titles each section in English, has an OCR error in the section numbering (`II.` for `11.`), and puts English notes and vocabulary in the same file. It is also about three times the size of *Ora Maritima*.
- **Viri Romae (Lhomond, ed. Arrowsmith and Knapp, 1896) on Gutenberg #33311** has 30 numbered chapters and about 18,000 Latin words, with a vocabulary, footnotes and exercises. The Gutenberg file prints every selection twice (a "stripped" copy and an "as printed" copy), and the as-printed copy uses circumflexes for macrons. It is too large for a pilot that a human reviews token by token.
- **Not usable as is:** the Corderius repo has only a LaTeX source (CC BY-SA 4.0 but a 1564 colloquy collection, a modern critical edition, nothing machine-readable); the `latin-ocr` Gradatim repos have no licence and raw OCR; the Gradatim scan on Archive.org carries a **CC BY-NC-SA** licence URL; Steadman's *Fabulae Faciles* and Corpus Corporum's own transcriptions are NC (#3858).
- **Pilot recommendation:** *Ora Maritima* (`sonnenschein` @ `025c9e28a`, `text/ora_maritima_tagged.txt`). It is the smallest candidate, has the clearest rights, and has the cleanest structure. Run the pilot against it with the verse couplets handled explicitly. *Pro Patria* is the follow-on for scale. *Fabulae Faciles* from Gutenberg is the fallback if a Greek-myth reader (closer to the classical idiom) is wanted.

---

## 2. Licence rules applied

| Category | Verdict rule used | Result |
|---|---|---|
| Repo LICENSE file with CC BY-SA 4.0 | Not NC; share-alike is the most restrictive allowed | Usable |
| README-only licence statement | Usable with a note | none found for Latin |
| Gutenberg text, US public domain | Usable once the Gutenberg name and licence are removed (§6) | Usable, with checks |
| Licence URL on Archive.org marked NC | NC | Excluded |
| No licence file and no licence statement | Default copyright | Excluded |
| NC anywhere (steadman, Corpus Corporum transcriptions) | NC | Excluded (from #3858) |

---

## 3. Candidates

### 3.1 Sonnenschein, *Ora Maritima* and *Pro Patria*

| Field | *Ora Maritima* | *Pro Patria* |
|---|---|---|
| Print | E. A. Sonnenschein, *Ora Maritima: a Latin story for beginners* (7th ed., undated; Archive.org `cu31924031202850`, item date 1908) | *Pro Patria: a Latin story for beginners, a sequel to Ora Maritima* (reprint 1907; Archive.org `propatrialatinst00sonnrich`, date 1910, status `NOT_IN_COPYRIGHT`) |
| Digitisation | `FergusJPWalsh/sonnenschein` @ `025c9e28a` (2022-05-19), default branch `main` | same repo and commit |
| Licence of the digitisation | **CC BY-SA 4.0**: `LICENSE.md` (20,131 bytes), README "Licence" section, GitHub licence field `CC-BY-SA-4.0` | same |
| Underlying print | Author died 1929 (Wikidata Q5341509). Published 1902. PD by date in the US and by life+70 in the EU and UK | Published 1903. Same author. Same |
| Files | `text/ora_maritima_tagged.txt` (33,282 bytes), `text/ora_maritima_macron.txt` (33,135), `text/ora_maritima_preface.txt` | `text/pro_patria_tagged.txt` (66,077), `text/pro_patria_macron.txt` (65,800), `text/pro_patria_preface.txt` |
| Prose only? | **No, nearly.** Two places with quoted verse: an elegiac couplet ("Nōn ămŏ tē, Săbĭdī…") and a line break run that sets off *Dulce Domum* | Five places with quoted verse lines, including one attributed to Horace and the couplet "Ūnă dūm Rēgīnă…". Verse is marked with breves on top of macrons |
| Latin words (reading text, headings excluded) | **4,138** (43 numbered sections in 15 chapters) | **8,210** (56 numbered sections in 20 chapters) |
| Printed divisions | 15 chapters (`I. Ōra Maritima` … `XV. Rōbur et Aes Triplex`), numbered sections. The print numbers sections continuously through the book (the Archive.org full text shows `3.`, `11.` inside chapters) | 20 chapters in two parts (the second part has its own heading "COMMENTĀRIĪ DĒ VĪTĀ MEĀ AD VENTAM BELGĀRUM") and sections numbered continuously (up to 56) |
| References in the digitisation | `tagged` file: `chapter.section text` (e.g. `2.6`, `3.9`, `15.43`); chapter headings on `N.0`; book title on `0.0`. The `macron` file strips chapter numbers: `1. text`, `2. text`. Section numbers are continuous across chapters, so `chapter.section` keeps the print's own section numbers | same; the part break is a second `0.0` heading line |
| Marks | Fully macronised. Breves appear only on the verse lines. Digitiser added the macrons (README: "Add macrons: done"); print itself may not have macrons | same |
| Interleaved English or apparatus | **None in the text files.** English grammar, exercises and vocabulary exist in the print and are excluded by the `Latin text only` scan extract (`orig/*_scan_latin_only.pdf`, pages 29–64 and 17–70). English preface is a separate file | same. Verified: no English words found in either `tagged` file |
| Annotation | None. README: "Tokenise and lemmatise text: to do"; "Create vocabulary aids: to do" | same |
| PD English translation | **None.** The Latin is original composition | **None** |
| Transcription status | OCR done, spellcheck (automatic and manual) done, macrons done, HTML built | same |

### 3.2 Ritchie, *Fabulae Faciles* (Kirtland edition, 1903)

| Field | Finding |
|---|---|
| Digitisation | Project Gutenberg #8997, `pg8997.txt` (UTF-8, 262,984 bytes), produced by Karl Hagen, Tapio Riikonen and Online Distributed Proofreaders. Last update 2017-10-14. A `GITenberg` mirror exists (`GITenberg/Ritchie-s-Fabulae-Faciles-A-First-Latin-Reader_8997` @ master, licence `NOASSERTION`) |
| Licence of the digitisation | PG licence. The eBook page says "Public domain in the USA". Handling of the licence is in §6 |
| Underlying text | Francis Ritchie (1847–1917 per an obituary cited on Textkit, not verified in a primary source). Latin first published 1884. Kirtland (1870–1951, Wikidata Q113802074) revised the Latin ("many liberties have been taken with the text") and added notes and vocabulary in 1903 |
| Prose only? | Yes. Four myths retold in prose (Perseus, Hercules, the Argonauts, Ulysses) |
| Latin words | **About 11,850** (lines 343–1884 of the file, headings and section numbers excluded) |
| Printed divisions | 100 numbered sections (`1. _THE ARK_` … `100. _AFLOAT AGAIN_`), grouped under four stories. Numbering runs continuously across stories. The `NOTES` cite "page and line", which are not citations |
| Marks | Long vowels marked with **acute accents** (é 1,914, ó 1,705, í 1,582, á 1,553, ú 541), not macrons. The print marked long vowels; the Gutenberg transcription rendered them as acutes. Mapping acute to macron needs a check against the scan |
| Interleaved apparatus | Section titles in English; English preface, "Introductory Note", "The myths in English literature", "The myths in art", Notes and Vocabulary all in the same file; `[Illustration: …]` lines inside the text |
| Transcription errors found | Section 11 is typed `II.` (line 457). Only checked by listing the numbered headings |
| PD English translation | None found. The original is Latin composition |
| Annotation | None |

### 3.3 Lhomond, *Viri Romae* (ed. Arrowsmith and Knapp, American Book Company, 1896)

| Field | Finding |
|---|---|
| Digitisation | Project Gutenberg #33311 (produced by Louise Hope, Juliet Sutherland and DP; 2010-08-01). Archive.org scan `selectionsfromvi00lhom` |
| Licence | PG licence; "Public domain in the USA" (§6) |
| Underlying text | Lhomond died 1794. Selections adapted from Livy and Eutropius. Editors: Robert Arrowsmith (1860–1928) and Charles Knapp (1868–1936). Text "in the main that of C. Holzer (10th ed., Stuttgart, 1889)" (IUCAT catalogue record). All dates make it PD in the EU |
| Prose only? | Yes |
| Latin words | **About 18,200** in the 29 text copies the parser found (30 chapters in the contents; one heading is split across two lines). The count excludes the "as printed" duplicates but includes any footnote text printed between the markers, so treat it as an upper bound |
| Printed divisions | 30 chapters, `I. Romani imperii exordium` … `XXX. Octavianus Caesar Augustus`. Line numbers run continuously inside each selection and are not citations |
| Marks | The Gutenberg file I read prints each selection twice: a "stripped" copy without macrons, and an "as printed" copy using circumflexes for macrons (the file's own note explains the ASCII-safe convention). Citations and footnote anchors are inline in the as-printed copy |
| Interleaved apparatus | Footnote anchors, page numbers (`[[…]]`), line numbers (`{…}`), dates in English (`534-510 B.C.`), a 100+ page vocabulary, English exercises and notes in the same file |
| Verdict | Rights clear (modulo §6), but too large for a pilot and structurally messy |

### 3.4 Other Gutenberg readers

| Reader | PG id | Notes |
|---|---|---|
| Appleton and Jones, *Puer Romanus* (1913) | 56744 | Direct-method narrative with macrons, then questions and exercises at the end. About 23,000 words in the file including English. W. H. S. Jones died 1963, so the EU term runs to 2034 (§6); R. B. Appleton died 1938. Structure not examined in detail |
| Appleton and Jones, *Pons Tironum* (1913) | 57232 | Same authors and constraint. About 19,000 words in the file. Structure not examined |
| Collar, *The Gate to Caesar* (1891) | 29645 | Caesar excerpts with exercises (Caesar's own Latin, not a reader in classical idiom); Collar died 1916. About 42,900 words in the file. Out of the pilot class |
| Nall, *Stories from Aulus Gellius* | 25861 | Selections from a 2nd-century author (already within ADR 0132's date bound; not a reader in the sense of the map) |
| Defoe/Campe Robinson Crusoe adaptations (#73030, #74851, #70468) | various | Modern-idiom adaptations in Latin; #70468 carries a "spelling upgrade by Aurēliānus Agricola", so the Latin has been edited by a PG volunteer. Not examined further |

### 3.5 Excluded or not yet usable

| Resource | Finding | Verdict |
|---|---|---|
| `FergusJPWalsh/corderius` @ `c164babd5` (CC BY-SA 4.0 `LICENSE`) | Modern critical edition (2021) of Corderius's *Colloquia Scholastica* (1564), a dialogue collection. `text/` holds only a README and `orig/` has a LaTeX file (363,353 bytes). No machine-readable text yet | Not usable now; not a graded reader in the sense of the map |
| `FergusJPWalsh/didache-latine` (CC BY-SA 4.0) | Latin translation of the Didache (1887). Not a school reader | Out of scope |
| `latin-ocr/gradatim*` (3 repos, pushed 2016) | Raw page-level OCR (`.hocr` and `.txt` per page). No licence file. Archive.org item `gradatimeasylati00heat` (Heatley and Kingdon, 1892) is marked `NOT_IN_COPYRIGHT` but carries the licence URL `creativecommons.org/licenses/by-nc-sa/2.5/scotland/` | **Excluded.** The NC licence URL on the scan item blocks any derived digitisation; the OCR repos have no licence at all. |
| Steadman, *Fabulae Faciles* (2024) | CC BY-NC-SA 3.0 (#3858) | Excluded |
| Corpus Corporum own transcriptions | "non-commercial" (#3858) | Excluded |
| `fabulaefaciles.com` | No licence statement on pages read (#3858) | Excluded |
| la.wikisource, *De viris illustribus urbis Romae a Romulo ad Augustum* | Present as a page of about 9,800 words plus per-chapter subpages. Not examined in detail (edition, licence, apparatus). Wikisource text is CC BY-SA. The edition is not named in the search results | Candidate not verified; follow-up if Lhomond is wanted |
| Dickinson College Commentaries | No graded reader found in the Latin text list I could read (the page loads only a menu; see §5) | None |
| Perseus `canonical-latinLit` | Classical authors only; no school readers | None |
| Collar's other readers, Lowe, Bennett, Gunnison and Harley, "Via Latina" and similar | Not checked individually in this pass | Not inventoried |

---

## 4. Ranked pilot shortlist

Ranking: rights clarity first, then structural cleanliness, then a size a human can review in full.

| Rank | Candidate | Digitisation and commit | Digitisation licence | Prose only | Words | Printed divisions | Marks | Interleaved to strip | PD English translation |
|---|---|---|---|---|---|---|---|---|---|
| 1 | **Sonnenschein, *Ora Maritima*** | `FergusJPWalsh/sonnenschein` @ `025c9e28a`, `text/ora_maritima_tagged.txt` | CC BY-SA 4.0 (LICENSE.md and README) | Almost: 2 verse insertions to handle | 4,138 | 15 chapters, 43 continuous sections; `chapter.section` | Full macrons (digitiser's layer) | None in the text file; chapter headings on `N.0` | None (original Latin) |
| 2 | **Sonnenschein, *Pro Patria*** | same commit, `text/pro_patria_tagged.txt` | CC BY-SA 4.0 | Almost: 5 verse insertions | 8,210 | 20 chapters in two parts, 56 sections | Full macrons | None; part title on a second `0.0` line | None |
| 3 | **Ritchie, *Fabulae Faciles*** (Kirtland, 1903) | Gutenberg #8997 | PG licence; US public domain; strip PG name (§6) | Yes | about 11,850 | 100 numbered sections under four stories | Acute accents for long vowels; no macrons | English titles, notes, vocabulary, preface, illustration lines in one file; `II.` typo | None |
| 4 | **Lhomond, *Viri Romae*** (Arrowsmith and Knapp, 1896) | Gutenberg #33311 | PG licence; US public domain (§6) | Yes | about 18,200 (upper bound) | 30 chapters | Stripped copy has none; as-printed copy has circumflexes for macrons | Every selection twice; footnotes, page and line numbers, 100+ page vocabulary, English exercises | Not found (Livy and Eutropius are the sources; the text is adapted, so no aligned PD translation) |
| 5 | Appleton and Jones, *Puer Romanus* and *Pons Tironum* | Gutenberg #56744 and #57232 | PG licence; US only | Not examined | about 23,000 and 19,000 (including English) | Not examined | Macrons | English exercises | Not applicable |

Not ranked: Corderius (no text), Gradatim (NC and raw OCR), Steadman and Corpus Corporum (NC).

---

## 5. Dickinson College Commentaries (answer to #3858 follow-up 1)

**Question:** Does a DCC edition add any restriction beyond its stated CC BY-SA terms?

- The DCC Terms of Use page (`dcc.dickinson.edu/terms-use`, dated 9/2/2014) says: the site is "intended for free educational use"; users "are free to use and reproduce this electronic content, as long as they give credit and share the material under the same terms"; it asks users to email the editors about their use; if content is made available elsewhere "for another public purpose you must give full and explicit credit"; and the page footer states "licensed under a Creative Commons Attribution-ShareAlike License (CC BY-SA)". No version number is given, and no NC term appears.
- **Restrictions beyond CC BY-SA:** none in the terms as written. Three soft points: (1) the CC version is unstated; (2) the phrase "free educational use" is intent language, not a field-of-use limit, and the licence offered is plain BY-SA; (3) the email request is a request, not a condition.
- **Limits on what the DCC licence covers:** the page speaks only of DCC's own content ("Dickinson College Commentaries by Dickinson College"). DCC also says some commentaries "employ existing public domain sources", so embedded third-party material is licensed by whoever owns it. Each edition has to be checked for what it reuses.
- **Applicability to this inventory:** I found no graded reader among DCC's editions in the pages I could load (the Latin text index returned a menu-only page). So DCC adds no candidate. Steadman's *Fabulae Faciles* is a separate publication under CC BY-NC-SA 3.0 (#3858), not a DCC edition under DCC terms.
- **Not verified:** whether any individual DCC edition page carries a different licence line from the site-wide terms (I read only the site terms); the full list of DCC Latin texts.

---

## 6. Project Gutenberg Latin text outside the US (answer to #3858 follow-up 2)

**Question:** Is a Gutenberg public-domain reader's Latin text, with the Gutenberg licence and boilerplate stripped, clean for publication outside the US?

**What the Gutenberg licence says** (read in `pg8997.txt`, "Full Project Gutenberg License" §1.C and §1.D):
- §1.C: the Foundation "owns a compilation copyright in the collection". "Nearly all the individual works in the collection are in the public domain in the United States. If an individual work is unprotected by copyright law in the United States and you are located in the United States, we do not claim a right to prevent you from copying, distributing, performing, displaying or creating derivative works based on the work as long as all references to Project Gutenberg are removed."
- §1.D (heading read, text not quoted here): the copyright laws of the place where you are located also govern what you can do with the work, and the Foundation makes no statement about the status of a work outside the US.
- The trademark terms bind the name "Project Gutenberg", and are the reason for "all references to Project Gutenberg are removed".

**Consequences:**
1. **Gutenberg's own claim is limited to the compilation and the trademark.** Once the header, footer, licence text and any transcriber's credit line naming Project Gutenberg are removed, the Foundation claims nothing in the work. This agrees with the finding in #3858.
2. **The Foundation says nothing about non-US status.** A reader of the licence cannot conclude the text is public domain outside the US from Gutenberg alone. The underlying work's term has to be computed per jurisdiction from the author's death date (EU and UK: life plus 70 years).
3. **Volunteer additions are not covered by the licence's own statement.** The Latin on Gutenberg is transcribed and sometimes edited by volunteers (for example PG #70468's "spelling upgrade by Aurēliānus Agricola"). Transcriber's notes and normalisation choices may carry their own rights. For the three readers read here (#8997, #33311, #56744/#57232) the credits name only the usual Distributed Proofreaders team or an anonymous volunteer, and I found no separate licence statement from them. I did not verify DP's own terms.
4. **Digital reproductions of old prints:** the editorial layer (Kirtland's changes to the Latin text, Arrowsmith and Knapp's selection and editing) is itself covered by the editors' copyright for as long as their terms run.

**Death dates and resulting EU/UK status (life + 70)**

| Person | Role | Died | EU/UK term ended | Source |
|---|---|---|---|---|
| Edward Adolf Sonnenschein | Author, *Ora Maritima* and *Pro Patria* | 1929 | 1999 (end of year 1999) | Wikidata Q5341509; Archive.org creator string "1851-1929" |
| Francis Ritchie | Author of the Latin text of *Fabulae Faciles* | 1917 (obituary cited on Textkit; **not verified in a primary source**) | 1987 | Textkit thread "Frank Ritchie 1847–1917" |
| John Copeland Kirtland | Editor, 1903 revision | 1951 | 2021 | Wikidata Q113802074; HathiTrust name heading "1870-1951" |
| Charles François Lhomond | Author of the original *Viri* | 1794 | long expired | Wikidata Q532750 |
| Robert Arrowsmith | Editor, *Viri Romae* 1896 | 1928 | 1998 | whowaswho-indology.info (Who Was Who in America); Gutenberg author index "1860-1928" |
| Charles Knapp | Co-editor, *Viri Romae* | 1936 | 2006 | IUCAT catalogue record "1868-1936" |
| Reginald B. Appleton | Co-author, *Puer Romanus* and *Pons Tironum* | 1938 | 2008 | Wikidata Q106695381 |
| W. H. S. Jones | Co-author, same two books | **1963** (from memory of the standard biography; **not verified in a source in this pass**) | **2033 (end), so protected in the EU and UK until 2034** | not verified |
| William C. Collar | Editor, *The Gate to Caesar* | 1916 | 1986 | Wikidata Q131602554 |

**Answer.** For Ritchie/Kirtland (#8997), *Viri Romae* (#33311) and Sonnenschein, every named author and editor died in or before 1951, so the print is out of copyright in the EU and UK as well as in the US, on dates I could source (Ritchie's date rests on a forum citation of an obituary and should be checked against a primary source before it is relied on). A Gutenberg Latin text of those readers, with the Gutenberg licence and name removed, is therefore clean to publish outside the US. *Puer Romanus* and *Pons Tironum* are public domain in the US only: Jones's death date puts them in copyright in the EU and UK until 2034, if his date is right. They are excluded from the shortlist on that ground.

---

## 7. Unverified or unconfirmed claims

- Ritchie's death year (1917) comes from a Textkit post that cites an obituary; no primary source was read.
- W. H. S. Jones's death year (1963) is not sourced in this pass.
- I did not check whether Sonnenschein's printed edition carries macrons or whether Walsh added them all (the README says "Add macrons: done"). The `orig/` transcription predates the macron pass; a diff of `orig/ora_maritima_transcription.txt` against `text/ora_maritima_macron.txt` would show it.
- The printed section numbers in Sonnenschein were confirmed only by the Archive.org OCR of *Pro Patria* (`3.`, `11.`); the digitisation's `chapter.section` numbers were not compared against print line by line.
- The Gutenberg Ritchie file's acute accents were counted, not compared with the scan to confirm they stand for print macrons.
- The 18,200-word *Viri Romae* count may include footnote text.
- The `Puer Romanus` and `Pons Tironum` structures, la.wikisource's Lhomond edition and licence, and Collar's other readers were not examined.
- Gradatim's `NOT_IN_COPYRIGHT` flag and its CC BY-NC-SA 2.5 Scotland licence URL are both on the same Archive.org item; I did not resolve which the host intends.
- Whether the printed Ritchie, Sonnenschein or Lhomond editions have an authorised English translation in the public domain (for ADR 0133's cards) was checked only by looking for one inside each file and in the repo. For the two Latin-original readers none exists by construction.
