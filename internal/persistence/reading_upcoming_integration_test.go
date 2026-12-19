//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readTextOf is one Book's Read text, nil when the language's Read text holds
// no entry for it.
func readTextOf(t *testing.T, ctx context.Context, store *PostgresStore, owner, bookID string) []domain.StudyReadRange {
	t.Helper()
	readText, err := store.StudyReadText(ctx, owner, "de")
	require.NoError(t, err)
	for _, book := range readText {
		if book.BookID == bookID {
			return book.Ranges
		}
	}
	return nil
}

// upcomingBook is one analyzed German Book a reading-upcoming test can give a
// Reading status and a Position anchor.
type upcomingBook struct {
	t      *testing.T
	ctx    context.Context
	store  *PostgresStore
	owner  string
	book   domain.Book
	source domain.SourceMaterial
	runID  string
	corpus string
	device string
	digest string
	report int64
}

// newUpcomingBook seeds a Book with the units and sentences and makes it
// Started (status "reading") unless status is empty. It builds the Browse-count
// readiness the read requires.
func newUpcomingBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, suffix, status string, units []domain.ExtractedUnit, sentences []concordanceSentence) *upcomingBook {
	t.Helper()
	book, source := createConcordanceBook(t, ctx, store, owner, "Upcoming "+suffix, suffix, units)
	f := &upcomingBook{t: t, ctx: ctx, store: store, owner: owner, book: book, source: source}
	if sentences != nil {
		insertConcordanceAnalysis(t, ctx, store, source, true, sentences)
		f.corpus = corpusIDForSource(t, ctx, store, owner, source.ID)
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM corpora WHERE owner_id=$1 AND id=$2`, owner, f.corpus).Scan(&f.runID))
		f.buildReadiness()
	}
	f.digest = fmt.Sprintf("upcoming%s%032x", suffix, time.Now().UnixNano())
	device, err := store.CreateDevice(ctx, owner, "Palma", "upcoming-"+suffix+"-"+uuid.NewString(), "keyhash")
	require.NoError(t, err)
	f.device = device.ID
	_, err = store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, owner, f.digest, book.ID)
	require.NoError(t, err)
	if status != "" {
		f.setStatus(status)
	}
	return f
}

func (f *upcomingBook) buildReadiness() {
	f.t.Helper()
	_, err := f.store.Pool().Exec(f.ctx, `INSERT INTO vocabulary_browse_count_readiness(owner_id,book_id,language,analysis_run_id,corpus_id,builder_version) VALUES($1,$2,'de',$3,$4,$5)
ON CONFLICT (owner_id, book_id) DO UPDATE SET analysis_run_id=excluded.analysis_run_id, corpus_id=excluded.corpus_id, builder_version=excluded.builder_version, ready_at=now()`,
		f.owner, f.book.ID, f.runID, f.corpus, VocabularyBrowseCountBuilderVersion)
	require.NoError(f.t, err)
}

func (f *upcomingBook) setStatus(status string) {
	f.t.Helper()
	f.setStatusAt(status, time.Now().UTC().Add(-time.Hour))
}

func (f *upcomingBook) setStatusAt(status string, at time.Time) {
	f.t.Helper()
	_, err := f.store.Pool().Exec(f.ctx, `INSERT INTO book_status_reports(owner_id,device_id,document_digest,status,status_date,observed_at) VALUES($1,$2,$3,$4,$5,now())`,
		f.owner, f.device, f.digest, status, at)
	require.NoError(f.t, err)
}

// offsetAt is the Book-absolute start of a sentence, and of its unit.
func (f *upcomingBook) offsetAt(sentence int64) (unitStart, sentenceStart int64, unitID string) {
	f.t.Helper()
	require.NoError(f.t, f.store.Pool().QueryRow(f.ctx, `
SELECT u.start_offset, cs.start_offset, cs.unit_id
  FROM corpus_sentences cs
  JOIN source_material_units u ON u.owner_id=cs.owner_id AND u.source_material_id=$2
   AND u.snapshot_id=(SELECT snapshot_id FROM analysis_runs WHERE owner_id=$1 AND id=$4)
   AND u.unit_id=cs.unit_id
 WHERE cs.owner_id=$1 AND cs.analysis_run_id=$4 AND cs.corpus_id=$3 AND cs.sentence_ordinal=$5`,
		f.owner, f.source.ID, f.corpus, f.runID, sentence).Scan(&unitStart, &sentenceStart, &unitID))
	return unitStart, sentenceStart, unitID
}

// anchorAt gives the Book a latest progress_sync report anchored at the
// sentence (or its unit) in the current analysis, and returns the reading-order
// offset the upcoming text starts at.
func (f *upcomingBook) anchorAt(sentence int64, precision domain.PositionPrecision) int64 {
	f.t.Helper()
	unitStart, sentenceStart, unitID := f.offsetAt(sentence)
	require.NoError(f.t, f.store.Pool().QueryRow(f.ctx, `
INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,progress)
VALUES($1,$2,'progress_sync',0.4,now(),$3,$4,'/body/DocFragment[2]/body/p[1]/text()[1].0')
RETURNING id`, f.owner, f.book.ID, f.device, f.digest).Scan(&f.report))
	var unitOffset, sentenceOrdinal any
	if precision != domain.PositionPrecisionUnit {
		unitOffset, sentenceOrdinal = sentenceStart, sentence
	}
	_, err := f.store.Pool().Exec(f.ctx, `
INSERT INTO reading_position_anchors(report_id,owner_id,analysis_run_id,corpus_id,unit_id,unit_offset,sentence_ordinal,precision,resolved_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,now())`, f.report, f.owner, f.runID, f.corpus, unitID, unitOffset, sentenceOrdinal, precision)
	require.NoError(f.t, err)
	if precision == domain.PositionPrecisionUnit {
		return unitStart
	}
	return unitStart + sentenceStart
}

// replaceAnchor re-anchors the latest report in the current analysis, as the
// anchoring job does after a re-analysis.
func (f *upcomingBook) replaceAnchor(sentence int64) {
	f.t.Helper()
	_, sentenceStart, unitID := f.offsetAt(sentence)
	_, err := f.store.Pool().Exec(f.ctx, `
UPDATE reading_position_anchors
   SET analysis_run_id=$2, corpus_id=$3, unit_id=$4, unit_offset=$5, sentence_ordinal=$6, precision='exact', resolved_at=now()
 WHERE report_id=$1`, f.report, f.runID, f.corpus, unitID, sentenceStart, sentence)
	require.NoError(f.t, err)
}

// reanalyse publishes another analysis over the same content, copying the
// sentences and tokens, and makes it current.
func (f *upcomingBook) reanalyse() {
	f.t.Helper()
	oldRun := f.runID
	f.newCurrentRun()
	_, err := f.store.Pool().Exec(f.ctx, `INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
SELECT owner_id,$3,$4,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, f.owner, oldRun, f.runID, f.corpus)
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword)
SELECT owner_id,language,$3,$4,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2`, f.owner, oldRun, f.runID, f.corpus)
	require.NoError(f.t, err)
	f.buildReadiness()
}

// reanalyseAs gives the Book a new current analysis of the same text that
// splits it into the given sentences instead of copying the old ones.
func (f *upcomingBook) reanalyseAs(sentences []concordanceSentence) {
	f.t.Helper()
	f.newCurrentRun()
	insertConcordanceSentences(f.t, f.ctx, f.store, f.owner, f.runID, f.corpus, sentences)
	f.buildReadiness()
}

// newCurrentRun makes an empty analysis run, with its own corpus, of the same
// snapshot as the Book's current analysis, and makes it current.
func (f *upcomingBook) newCurrentRun() {
	f.t.Helper()
	oldRun, oldCorpus := f.runID, f.corpus
	newCorpus, newRun := uuid.NewString(), ""
	identifier := "upcoming-reanalysis-" + uuid.NewString()
	require.NoError(f.t, f.store.Pool().QueryRow(f.ctx, `
INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,$3,'completed',now()
  FROM analysis_runs WHERE owner_id=$1 AND id=$2
RETURNING id::text`, f.owner, oldRun, identifier).Scan(&newRun))
	_, err := f.store.Pool().Exec(f.ctx, `INSERT INTO normalized_corpus_artifacts(content_hash,language,schema_version,normalization_profile,normalization_version,analyzer_name,analyzer_version) VALUES($1,'de','1','casefold','1','test','1')`, "sha256:"+identifier)
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx, `
INSERT INTO corpora(id,owner_id,source_material_id,artifact_hash,analysis_run_id,status,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count)
SELECT $1,owner_id,source_material_id,$3,$4,status,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count
  FROM corpora WHERE owner_id=$2 AND id=$5`, newCorpus, f.owner, "sha256:"+identifier, newRun, oldCorpus)
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx, `UPDATE analysis_runs SET corpus_id=$3 WHERE owner_id=$1 AND id=$2`, f.owner, newRun, newCorpus)
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx, `UPDATE book_current_analyses SET analysis_run_id=$3, promoted_at=now() WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book.ID, newRun)
	require.NoError(f.t, err)
	f.runID, f.corpus = newRun, newCorpus
}

// visit records one qualifying Page visit, which also gives the Book a Last
// read.
func (f *upcomingBook) visit(start time.Time, duration int) {
	f.t.Helper()
	_, err := f.store.RecordPageVisits(f.ctx, f.owner, f.device, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: f.digest, Title: "Upcoming " + f.book.ID, Authors: "Upcoming"}},
		Visits:    []domain.PageVisit{{Digest: f.digest, Page: 1, TotalPages: 100, Start: start, Duration: duration}},
	}, time.Now().UTC())
	require.NoError(f.t, err)
}

func (f *upcomingBook) word(lemma string) domain.StudyItem {
	return domain.WordItem("de", lemma, "NOUN", "")
}

// tokens are one sentence's tokens as the concordance seeder writes them.
func upcomingSentence(unit string, ordinal, start int64, text string, tokens ...concordanceToken) concordanceSentence {
	return concordanceSentence{UnitID: unit, Ordinal: ordinal, Text: text, Start: start, End: start + int64(len([]rune(text))), Tokens: tokens}
}

func noun(surface string, start, end int64) concordanceToken {
	return concordanceToken{Surface: surface, Lemma: surface, Upos: "NOUN", Dependency: "root", Start: start, End: end}
}

// requirePlacementsMatch holds that placing each word the signals mention (and
// one they do not) by counting only that word gives the placement the
// language-wide signals give, whatever the learner's decisions on its occurrences.
func requirePlacementsMatch(t *testing.T, ctx context.Context, store *PostgresStore, owner string, signals domain.StudyReadingSignals) {
	t.Helper()
	items := map[domain.StudyItem]bool{domain.WordItem("de", "unvorkommend", "NOUN", ""): true}
	for item := range signals.UpcomingCurrent {
		items[item] = true
	}
	for item := range signals.UpcomingForms {
		items[item] = true
	}
	for _, book := range signals.UpcomingOther {
		for item := range book.Counts {
			items[item] = true
		}
	}
	projection, err := store.ReadingProjection(ctx, owner)
	require.NoError(t, err)
	started, _ := studyReadingBooks(projection, "de")
	starts, err := store.studyReadingStarts(ctx, owner, "de", started)
	require.NoError(t, err)
	for item := range items {
		t.Run("count of "+item.CanonicalLemma, func(t *testing.T) {
			// A count below UpcomingMinCount places no tier, so the raw count
			// is compared too: the word's total over the Started Books.
			want := signals.UpcomingCurrent[item]
			for _, book := range signals.UpcomingOther {
				want += book.Counts[item]
			}
			got := 0
			for _, book := range started {
				start, ok := starts[book.BookID]
				if !ok {
					continue
				}
				count, err := store.countUpcomingItem(ctx, owner, "de", book.BookID, start, item)
				require.NoError(t, err)
				got += count
			}
			require.Equal(t, want, got)
		})
		t.Run("placement of "+item.CanonicalLemma, func(t *testing.T) {
			placement, err := store.StudyPlacement(ctx, owner, item)
			require.NoError(t, err)
			require.Equal(t, domain.StudyPlacementOf(item, signals), placement)
		})
	}
}

func TestStudyReadingSignalsStartsUpcomingTextAtTheReadingPosition(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-anchors")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "anchors", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "alt eins alt zwei neu drei neu vier neu fünf", 0, 44)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
			upcomingSentence(unit, 1, 9, "alt zwei", noun("alt", 9, 12), noun("zwei", 13, 17)),
			upcomingSentence(unit, 2, 18, "neu drei", noun("neu", 18, 21), noun("drei", 22, 26)),
			upcomingSentence(unit, 3, 27, "neu vier", noun("neu", 27, 30), noun("vier", 31, 35)),
			upcomingSentence(unit, 4, 36, "neu fünf", noun("neu", 36, 39), noun("fünf", 40, 44)),
		})

	t.Run("no anchor starts at the Book's beginning", func(t *testing.T) {
		signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		requirePlacementsMatch(t, ctx, store, owner.ID, signals)
		readText, err := store.StudyReadText(ctx, owner.ID, "de")
		require.NoError(t, err)
		require.Len(t, readText, 1)
		assert.Equal(t, f.book.ID, readText[0].BookID)
		assert.Empty(t, readText[0].Ranges, "no placed anchor leaves no Read text")
		assert.Equal(t, 2, signals.UpcomingCurrent[f.word("alt")], "the start of the Book is upcoming, with no horizon cut")
		assert.Equal(t, 3, signals.UpcomingCurrent[f.word("neu")])
	})

	t.Run("a sentence anchor starts at the anchored sentence", func(t *testing.T) {
		start := f.anchorAt(3, domain.PositionPrecisionExact)
		assert.EqualValues(t, 27, start)
		signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		requirePlacementsMatch(t, ctx, store, owner.ID, signals)
		assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "no Read span gives no Read text")
		assert.Zero(t, signals.UpcomingCurrent[f.word("alt")], "read text is not upcoming")
		assert.Equal(t, 2, signals.UpcomingCurrent[f.word("neu")], "the anchored sentence and the text after it count")
	})

	t.Run("a unit anchor starts at the unit's start", func(t *testing.T) {
		start := f.anchorAt(3, domain.PositionPrecisionUnit)
		assert.EqualValues(t, 0, start)
		signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		requirePlacementsMatch(t, ctx, store, owner.ID, signals)
		assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "an anchor at the Book's beginning leaves no Read text")
		assert.Equal(t, 2, signals.UpcomingCurrent[f.word("alt")], "a unit anchor keeps its whole unit")
		assert.Equal(t, 3, signals.UpcomingCurrent[f.word("neu")])
	})
}

func TestStudyReadingSignalsRecordsTheFormsInUpcomingText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-forms")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "forms", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "haus alt stehe auf", 0, 18)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "haus alt",
				concordanceToken{Surface: "haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Morphology: map[string]string{"Case": "Nom", "Number": "Sing"}, Start: 0, End: 4},
				noun("alt", 5, 8)),
			upcomingSentence(unit, 1, 9, "stehe auf",
				concordanceToken{Surface: "stehe", Lemma: "aufstehen", Upos: "VERB", Dependency: "root", Morphology: map[string]string{"VerbForm": "Fin"}, Start: 9, End: 14},
				concordanceToken{Surface: "auf", Lemma: "auf", Upos: "ADV", Dependency: "compound:prt", Head: 0, Start: 15, End: 18}),
		})
	houseForm := domain.NewStudyContextForm("haus", map[string]string{"Case": "Nom", "Number": "Sing"}, false)
	verb := domain.WordItem("de", "aufstehen", "VERB", "")
	verbForm := domain.NewStudyContextForm("stehe", map[string]string{"VerbForm": "Fin"}, true)

	t.Run("the current analysis's upcoming forms are read with their morphology and split", func(t *testing.T) {
		signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		requirePlacementsMatch(t, ctx, store, owner.ID, signals)
		require.Contains(t, signals.UpcomingForms, f.word("haus"))
		assert.True(t, signals.UpcomingForms[f.word("haus")].ReviewContextForms().Contains(houseForm))
		assert.False(t, signals.UpcomingForms[f.word("haus")].ReviewContextForms().Contains(domain.NewStudyContextForm("haus", map[string]string{"Case": "Acc", "Number": "Sing"}, false)),
			"a different form of the same word is not the upcoming one")
		require.Contains(t, signals.UpcomingForms, verb)
		assert.True(t, signals.UpcomingForms[verb].ReviewContextForms().Contains(verbForm),
			"a separable verb's form is split, as Study records it")
	})

	t.Run("read text contributes no upcoming form", func(t *testing.T) {
		f.anchorAt(1, domain.PositionPrecisionExact)
		signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		requirePlacementsMatch(t, ctx, store, owner.ID, signals)
		assert.NotContains(t, signals.UpcomingForms, f.word("haus"), "the first sentence is read")
		require.Contains(t, signals.UpcomingForms, verb)
		assert.True(t, signals.UpcomingForms[verb].ReviewContextForms().Contains(verbForm))
	})
}

func TestStudyReadingSignalsStartsAtUnitsAfterTheFirst(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-multiple-units")
	require.NoError(t, err)
	first, second := domain.EPUBUnitID(0, "first"), domain.EPUBUnitID(1, "second")
	f := newUpcomingBook(t, ctx, store, owner.ID, "units", "reading",
		[]domain.ExtractedUnit{
			concordanceUnit(0, "first", "alt eins alt zwei", 0, 17),
			concordanceUnit(1, "second", "neu drei neu vier", 19, 36),
		},
		[]concordanceSentence{
			upcomingSentence(first, 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
			upcomingSentence(first, 1, 9, "alt zwei", noun("alt", 9, 12), noun("zwei", 13, 17)),
			upcomingSentence(second, 2, 0, "neu drei", noun("neu", 0, 3), noun("drei", 4, 8)),
			upcomingSentence(second, 3, 9, "neu vier", noun("neu", 9, 12), noun("vier", 13, 17)),
		})

	t.Run("a unit anchor starts at the later unit's start", func(t *testing.T) {
		start := f.anchorAt(3, domain.PositionPrecisionUnit)
		assert.EqualValues(t, 19, start, "the second unit starts after the first")
		signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		requirePlacementsMatch(t, ctx, store, owner.ID, signals)
		assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "no Read span gives no Read text")
		assert.Equal(t, 2, signals.UpcomingCurrent[f.word("neu")], "the whole unit is upcoming")
		assert.Zero(t, signals.UpcomingCurrent[f.word("alt")])
	})

	t.Run("a sentence anchor starts at its sentence inside the later unit", func(t *testing.T) {
		start := f.anchorAt(3, domain.PositionPrecisionExact)
		assert.EqualValues(t, 28, start, "the unit's second sentence is after the first")
		signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		requirePlacementsMatch(t, ctx, store, owner.ID, signals)
		assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "no Read span gives no Read text")
		assert.Equal(t, 1, signals.UpcomingCurrent[f.word("neu")], "only the anchored sentence and its following text count")
	})
}

// A unit-precision Reading position partway through a long unit starts the
// upcoming text at the unit's start, as the Book's beginning of that unit, so the
// words before the position in the unit still count and the earlier units do
// not. The unit's long sentence holds 20,000 non-vocabulary tokens, which the
// page skips inside the scan, so the horizon counts the vocabulary tokens after
// them from the unit's start (#3677).
func TestStudyReadingSignalsCountsALongUnitFromItsStartWhenTheUnitAnchorIsPartwayThrough(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-long-unit")
	require.NoError(t, err)
	first, second := domain.EPUBUnitID(0, "first"), domain.EPUBUnitID(1, "second")
	f := newUpcomingBook(t, ctx, store, owner.ID, "longunit", "reading",
		[]domain.ExtractedUnit{
			concordanceUnit(0, "first", "alt eins", 0, 8),
			concordanceUnit(1, "second", "vor der neu", 10, 21),
		},
		[]concordanceSentence{
			upcomingSentence(first, 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
			upcomingSentence(second, 1, 0, "vor", noun("vor", 0, 3)),
			upcomingSentence(second, 2, 4, "füll"),
		})
	// The unit's long sentence: 20,000 non-vocabulary tokens, then more
	// vocabulary tokens than the horizon holds.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword)
SELECT $1::uuid,'de',$2::uuid,$3::uuid,2,g,'der','der','der','DET','det',0,'{}'::jsonb,4+g*2,5+g*2,'','' FROM generate_series(0,19999) g
UNION ALL
SELECT $1::uuid,'de',$2::uuid,$3::uuid,2,20000+g,'neu','neu','neu','NOUN','root',0,'{}'::jsonb,4+(20000+g)*2,5+(20000+g)*2,'','' FROM generate_series(0,19999) g`,
		owner.ID, f.runID, f.corpus)
	require.NoError(t, err)

	// The anchor is in the unit's last sentence, after "vor".
	start := f.anchorAt(2, domain.PositionPrecisionUnit)
	assert.EqualValues(t, 10, start, "the unit anchor starts at the long unit's start")

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("vor")], "the unit's words before the position still count")
	assert.Zero(t, signals.UpcomingCurrent[f.word("alt")], "an earlier unit is not upcoming")
	assert.Equal(t, domain.UpcomingHorizon-1, signals.UpcomingCurrent[f.word("neu")], "the horizon is counted from the unit's start, past the skipped non-vocabulary tokens")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("der"), "a non-vocabulary token uses no horizon")
}

func TestStudyReadingSignalsSkipsANewerReportWhoseAnchorIsNotPlaced(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-unanchored")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "unanchored", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "alt eins neu drei", 0, 17)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
			upcomingSentence(unit, 1, 9, "neu drei", noun("neu", 9, 12), noun("drei", 13, 17)),
		})

	// A report whose anchor is not placed yet is newer than the anchored one;
	// while it waits, the Book must keep the position its earlier report gives,
	// not become unread in full.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,progress)
VALUES($1,$2,'progress_sync',0.9,now(),$3,$4,'/body/DocFragment[2]/body/p[1]/text()[1].0')`,
		owner.ID, f.book.ID, f.device, f.digest)
	require.NoError(t, err)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)
	assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "no placed anchor leaves no Read text")
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("alt")])
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("neu")])

	f.anchorAt(1, domain.PositionPrecisionExact)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,progress)
VALUES($1,$2,'progress_sync',0.9,now() + interval '1 minute',$3,$4,'/body/DocFragment[2]/body/p[1]/text()[1].0')`,
		owner.ID, f.book.ID, f.device, f.digest)
	require.NoError(t, err)

	signals, err = store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)
	assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "no Read span gives no Read text")
	assert.Zero(t, signals.UpcomingCurrent[f.word("alt")])
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("neu")])
}

func TestStudyReadingSignalsIgnoresANewerStatisticsReport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-statistics")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "statistics", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "alt eins neu drei", 0, 17)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
			upcomingSentence(unit, 1, 9, "neu drei", noun("neu", 9, 12), noun("drei", 13, 17)),
		})
	f.anchorAt(1, domain.PositionPrecisionExact)

	// A statistics report is the Reading day's aggregate, not a Device reading
	// position: it never starts Upcoming text, even when it is the newest report.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,reading_day)
VALUES($1,$2,'statistics',0.9,now(),$3,$4,current_date)`, owner.ID, f.book.ID, f.device, f.digest)
	require.NoError(t, err)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)
	assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "no Read span gives no Read text")
	assert.Zero(t, signals.UpcomingCurrent[f.word("alt")], "the position is not the Book's beginning")
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("neu")])
}

func TestStudyReadingSignalsRespectsAnAnchorReplacedInANewCurrentAnalysis(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-reanalysis")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "reanalysis", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "alt eins alt zwei neu drei neu vier", 0, 35)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
			upcomingSentence(unit, 1, 9, "alt zwei", noun("alt", 9, 12), noun("zwei", 13, 17)),
			upcomingSentence(unit, 2, 18, "neu drei", noun("neu", 18, 21), noun("drei", 22, 26)),
			upcomingSentence(unit, 3, 27, "neu vier", noun("neu", 27, 30), noun("vier", 31, 35)),
		})
	f.anchorAt(2, domain.PositionPrecisionExact)

	f.reanalyse()
	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)
	assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "no Read span gives no Read text")
	assert.Equal(t, 2, signals.UpcomingCurrent[f.word("alt")])

	f.replaceAnchor(3)
	signals, err = store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)
	assert.Empty(t, readTextOf(t, ctx, store, owner.ID, f.book.ID), "no Read span gives no Read text")
	assert.Zero(t, signals.UpcomingCurrent[f.word("alt")])
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("neu")])
}

func TestStudyReadingSignalsCutsTheUpcomingTextAtTheHorizon(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-horizon")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	// One sentence with 15,000 "füll" tokens and a "spät" one after them. The
	// horizon includes the 15,000th token and leaves the next one out.
	f := newUpcomingBook(t, ctx, store, owner.ID, "horizon", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "füll", 0, 4)},
		[]concordanceSentence{upcomingSentence(unit, 0, 0, "füll")})
	// A one-word sentence is enough for the reader; its tokens carry the
	// reading order.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword)
SELECT $1::uuid,'de',$2::uuid,$3::uuid,0,g,'füll','füll','füll','NOUN','root',0,'{}'::jsonb,g*2,g*2+1,'','' FROM generate_series(0,$4) g
UNION ALL
SELECT $1::uuid,'de',$2::uuid,$3::uuid,0,$4+1,'spät','spät','spät','NOUN','root',0,'{}'::jsonb,($4+1)*2,($4+1)*2+1,'',''`,
		owner.ID, f.runID, f.corpus, domain.UpcomingHorizon-1)
	require.NoError(t, err)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	assert.Equal(t, domain.UpcomingHorizon, signals.UpcomingCurrent[f.word("füll")], "the horizon includes its last token")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("spät"), "a token after the horizon does not count")
}

func TestStudyReadingSignalsReadsPastAFullPageToTheHorizon(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-pages")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	// One sentence whose tokens carry the reading order: non-vocabulary "der"
	// tokens (DET, skipped inside the query) followed by a full page of
	// person-entity "anna" NOUNs (returned on the first page, then discarded by
	// Go) and finally 15,000 counted "neu" NOUNs. Neither non-vocabulary nor
	// person-entity tokens use horizon up, so the count must cross the page
	// boundary rather than stop at it.
	f := newUpcomingBook(t, ctx, store, owner.ID, "pages", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "füll", 0, 4)},
		[]concordanceSentence{upcomingSentence(unit, 0, 0, "füll")})
	_, err = store.Pool().Exec(ctx, `
INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword)
SELECT $1::uuid,'de',$2::uuid,$3::uuid,0,g,'der','der','der','DET','det',0,'{}'::jsonb,g*2,g*2+1,'','' FROM generate_series(0,9999) g
UNION ALL
SELECT $1::uuid,'de',$2::uuid,$3::uuid,0,10000+g,'anna','anna','anna','NOUN','root',0,'{}'::jsonb,(10000+g)*2,(10000+g)*2+1,'','' FROM generate_series(0,19999) g
UNION ALL
SELECT $1::uuid,'de',$2::uuid,$3::uuid,0,30000+g,'neu','neu','neu','NOUN','root',0,'{}'::jsonb,(30000+g)*2,(30000+g)*2+1,'','' FROM generate_series(0,14999) g`,
		owner.ID, f.runID, f.corpus)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO corpus_named_entities(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,type)
VALUES($1,$2,$3,0,10000,29999,'person')`, owner.ID, f.runID, f.corpus)
	require.NoError(t, err)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	assert.Equal(t, domain.UpcomingHorizon, signals.UpcomingCurrent[f.word("neu")], "the horizon is counted across pages")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("der"), "a non-vocabulary token uses no horizon")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("anna"), "a person-entity token uses no horizon")

	// A word's placement reads a page no longer than the horizon still open, not
	// a full 20,000-token page, and skips non-vocabulary DET tokens inside SQL.
	rows, err := store.queries().ListStudyUpcomingOccurrencePage(ctx, sqlcgen.ListStudyUpcomingOccurrencePageParams{
		Owner: owner.ID, Book: f.book.ID, Language: "de",
		AfterSentence: -1, AfterToken: -1,
		Uposes: domain.VocabularyPartsOfSpeech(), PrefixDependency: domain.SeparablePrefixDependency,
		PageSize: upcomingPageSize(domain.UpcomingHorizon),
	})
	require.NoError(t, err)
	assert.Len(t, rows, upcomingPageSize(domain.UpcomingHorizon))
	assert.EqualValues(t, 10000, rows[0].TokenOrdinal, "DET tokens before the vocabulary tokens are skipped in SQL")
}

func TestStudyReadingSignalsAppliesCorrectionsExclusionsAndBuckets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-decisions")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "decisions", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "haus haus haus", 0, 14)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "haus haus haus", noun("haus", 0, 4), noun("haus", 5, 9), noun("haus", 10, 14)),
		})
	// A correction moves one occurrence to another identity and an exclusion
	// removes one, as the word list applies them.
	_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version)
VALUES($1,$2,$3,$4,$5,0,4,'wohnung','de','1')`, owner.ID, f.book.ID, f.corpus, f.runID, unit)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,excluded)
VALUES($1,$2,$3,$4,$5,5,9,true)`, owner.ID, f.book.ID, f.corpus, f.runID, unit)
	require.NoError(t, err)

	// A Book in another bucket with its own upcoming text.
	onHold := newUpcomingBook(t, ctx, store, owner.ID, "onhold", "abandoned",
		[]domain.ExtractedUnit{concordanceUnit(0, "onhold", "halt halt", 0, 9)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:onhold", 0, 0, "halt halt", noun("halt", 0, 4))})
	read := newUpcomingBook(t, ctx, store, owner.ID, "read", "complete",
		[]domain.ExtractedUnit{concordanceUnit(0, "read", "fertig fertig", 0, 13)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:read", 0, 0, "fertig fertig", noun("fertig", 0, 6))})
	toRead := newUpcomingBook(t, ctx, store, owner.ID, "toread", "",
		[]domain.ExtractedUnit{concordanceUnit(0, "toread", "spaeter spaeter", 0, 15)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:toread", 0, 0, "spaeter spaeter", noun("spaeter", 0, 7))})

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("haus")], "one exclusion leaves one occurrence")
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("wohnung")], "the correction moves one occurrence to its identity")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("halt"), "an On hold Book contributes no upcoming text")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("fertig"), "a Read Book contributes no upcoming text")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("spaeter"), "a To Read Book contributes no upcoming text")
	assert.Empty(t, signals.UpcomingOther, "a Book in another bucket is no other Started Book")
	readText, err := store.StudyReadText(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, readText, 4, "every analysed Book in the language has a Read text entry")
	entries := make([]string, 0, len(readText))
	for _, book := range readText {
		entries = append(entries, book.BookID)
		assert.Empty(t, book.Ranges, "a Book with no counting Read span has no Read text in any bucket")
	}
	assert.ElementsMatch(t, []string{f.book.ID, onHold.book.ID, read.book.ID, toRead.book.ID}, entries)
}

func TestStudyReadingSignalsLeavesOutPersonEntitiesUnlessCorrected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-persons")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "persons", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "anna maria berg haus berg", 0, 25)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "anna maria berg", noun("anna", 0, 4), noun("maria", 5, 10), noun("berg", 11, 15)),
			upcomingSentence(unit, 1, 16, "haus berg", noun("haus", 16, 20), noun("berg", 21, 25)),
		})
	// One person spans the first two words of the first sentence; a place
	// covers the last word of the second, which still counts.
	_, err = store.Pool().Exec(ctx, `INSERT INTO corpus_named_entities(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,type)
VALUES($1,$2,$3,0,0,1,'person'), ($1,$2,$3,1,1,1,'place')`, owner.ID, f.runID, f.corpus)
	require.NoError(t, err)
	// A correction brings one word of the person back as vocabulary.
	_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version)
VALUES($1,$2,$3,$4,$5,5,10,'marie','de','1')`, owner.ID, f.book.ID, f.corpus, f.runID, unit)
	require.NoError(t, err)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	assert.NotContains(t, signals.UpcomingCurrent, f.word("anna"), "a person entity's word is no vocabulary")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("maria"))
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("marie")], "a corrected word of a person entity counts")
	assert.Equal(t, 2, signals.UpcomingCurrent[f.word("berg")], "the word after the entity, and one in another entity type, count")
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("haus")], "a token whose ordinal another sentence's person covers counts")
}

func TestStudyReadingSignalsGroupsEveryOtherStartedBooksUpcomingText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-other-books")
	require.NoError(t, err)
	const currentUnit = "epub-unit-v1:0:current"
	current := newUpcomingBook(t, ctx, store, owner.ID, "current", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "current", "alpha alpha", 0, 11)},
		[]concordanceSentence{upcomingSentence(currentUnit, 0, 0, "alpha alpha", noun("alpha", 0, 5), noun("alpha", 6, 11))})
	otherOne := newUpcomingBook(t, ctx, store, owner.ID, "otherone", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "other-one", "beta beta beta gamma", 0, 20)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:other-one", 0, 0, "beta beta beta gamma",
			noun("beta", 0, 4), noun("beta", 5, 9), noun("beta", 10, 14), noun("gamma", 15, 20))})
	otherTwo := newUpcomingBook(t, ctx, store, owner.ID, "othertwo", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "other-two", "beta beta delta delta", 0, 21)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:other-two", 0, 0, "beta beta delta delta",
			noun("beta", 0, 4), noun("beta", 5, 9), noun("delta", 10, 15), noun("delta", 16, 21))})
	// Read spans in a Book that is not Started are Encounters, and Encounters
	// never order new words (#3270): its upcoming text is no ordering evidence.
	rare := newUpcomingBook(t, ctx, store, owner.ID, "rare", "",
		[]domain.ExtractedUnit{concordanceUnit(0, "rare", "epsilon epsilon epsilon", 0, 23)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:rare", 0, 0, "epsilon epsilon epsilon",
			noun("epsilon", 0, 7), noun("epsilon", 8, 15), noun("epsilon", 16, 23))})
	rare.visit(time.Now().UTC().Add(-5*time.Minute), 900)

	// Two qualifying Page visits on the same day: the later one makes the
	// current Book the Current reading and gives the other Book a Last read.
	otherTwo.visit(time.Now().UTC().Add(-45*time.Minute), 600)
	current.visit(time.Now().UTC().Add(-15*time.Minute), 600)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	require.Equal(t, current.book.ID, signals.CurrentBookID)
	require.Len(t, signals.UpcomingOther, 2, "only the two other Started Books contribute")
	byBook := make(map[string]domain.StudyBookUpcoming, len(signals.UpcomingOther))
	for _, book := range signals.UpcomingOther {
		byBook[book.BookID] = book
	}
	assert.NotContains(t, byBook, current.book.ID, "the Current reading is not another Started Book")
	assert.NotContains(t, byBook, rare.book.ID, "a Book that is not Started contributes no upcoming counts")
	assert.Equal(t, 3, byBook[otherOne.book.ID].Counts[otherOne.word("beta")])
	assert.Equal(t, 1, byBook[otherOne.book.ID].Counts[otherOne.word("gamma")])
	assert.Equal(t, 2, byBook[otherTwo.book.ID].Counts[otherTwo.word("beta")],
		"each Book keeps its own count; they are not summed")
	assert.Equal(t, 2, byBook[otherTwo.book.ID].Counts[otherTwo.word("delta")])
	assert.Nil(t, byBook[otherOne.book.ID].LastRead)
	require.NotNil(t, byBook[otherTwo.book.ID].LastRead)
	assert.Equal(t, domain.StudyPlacement{Tier: domain.StudyTierFrequency},
		domain.StudyPlacementOf(rare.word("epsilon"), signals), "an Encounter does not place a word")

	// StudyTierBook names the Book the placement names, so preparation quotes
	// the tier Book's read part.
	tierBook, err := store.StudyTierBook(ctx, owner.ID, otherOne.word("beta"))
	require.NoError(t, err)
	assert.Equal(t, otherOne.book.ID, tierBook, "the Book with the largest count names tier 2")
	noTierBook, err := store.StudyTierBook(ctx, owner.ID, otherOne.word("gamma"))
	require.NoError(t, err)
	assert.Empty(t, noTierBook, "a word with no reading tier has no tier Book")

	// A store bound to a transaction (making today's plan) reads the same
	// signals: a transaction has one connection, so its Books are read one at a
	// time rather than at once, which pgx refuses as "conn busy".
	require.NoError(t, withTx(ctx, store.pool, func(ctx context.Context, tx pgx.Tx) error {
		txStore := store.txStore(tx)
		inTx, err := txStore.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		assert.Equal(t, signals, inTx)
		requirePlacementsMatch(t, ctx, txStore, owner.ID, inTx)
		return nil
	}))
}

// The Current reading is one across every study language (ADR 0155) but orders
// only in its own (spec #3261): while it is in Italian, German has no tier 1,
// and a German Started Book's upcoming text still places its words in tier 2.
func TestStudyReadingSignalsLeaveACurrentReadingInAnotherLanguageOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-other-language")
	require.NoError(t, err)
	started := newUpcomingBook(t, ctx, store, owner.ID, "started", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "started", "zukunft zukunft", 0, 15)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:started", 0, 0, "zukunft zukunft", noun("zukunft", 0, 7), noun("zukunft", 8, 15))})
	italian, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Lettura", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "it"})
	require.NoError(t, err)
	seedProjectionCurrent(t, ctx, store, owner.ID, italian.ID)
	require.Equal(t, italian.ID, projectionCurrentBook(t, ctx, store, owner.ID),
		"the Italian Book with a qualifying Reading day is the one Current reading")

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	t.Run("German has no Current reading, so no tier 1", func(t *testing.T) {
		require.Empty(t, signals.CurrentBookID)
		require.Empty(t, signals.UpcomingCurrent)
	})
	t.Run("the German Started Book's upcoming text places its words in tier 2", func(t *testing.T) {
		require.Len(t, signals.UpcomingOther, 1)
		require.Equal(t, started.book.ID, signals.UpcomingOther[0].BookID)
		require.Equal(t, 2, signals.UpcomingOther[0].Counts[started.word("zukunft")])
		require.Equal(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingOther, UpcomingCount: 2, BookID: started.book.ID},
			domain.StudyPlacementOf(started.word("zukunft"), signals))
	})
}

// A failed page read fails the word's placement rather than reporting a count.
func TestStudyPlacementFailsWhenTheUpcomingPageCannotBeRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-read-failure")
	require.NoError(t, err)
	f := newUpcomingBook(t, ctx, store, owner.ID, "readfailure", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "haus", 0, 4)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:chapter", 0, 0, "haus", noun("haus", 0, 4))})
	start := f.anchorAt(0, domain.PositionPrecisionExact)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.countUpcomingItem(canceled, owner.ID, "de", f.book.ID, studyUpcomingStart{Offset: start}, f.word("haus"))
	require.Error(t, err, "a canceled read fails the word's upcoming count")
}

// A word coming up at least UpcomingMinCount times in the Current reading is
// tier 1, and the Current reading names it; a resolved Lookup no longer pulls a
// word forward (ADR 0194 §2). The one-word placement an introduction card
// reads agrees with the language-wide signals.
func TestStudyPlacementOfAnUpcomingWordIsTierOneAndLookupsDoNotPlaceAWord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-looked-up")
	require.NoError(t, err)
	current := newUpcomingBook(t, ctx, store, owner.ID, "current", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "current", "affe affe hund", 0, 14)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:current", 0, 0, "affe affe hund",
			noun("affe", 0, 4), noun("affe", 5, 9), noun("hund", 10, 14))})
	current.visit(time.Now().UTC().Add(-15*time.Minute), 600)
	library := seedStudiedLookupBook(t, ctx, store, owner.ID, "Library", "library", "upcominglookeduplibrary", "affe", "hund")
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "upcoming-looked-up-palma", "keyhash")
	require.NoError(t, err)
	recordLookups(t, ctx, store, owner.ID, device.ID, "upcominglookeduplibrary",
		domain.Lookup{Word: "affe", LookedUpAt: time.Now().UTC().Add(-time.Hour)},
		domain.Lookup{Word: "hund", LookedUpAt: time.Now().UTC().Add(-time.Hour)})
	resolveLookup(t, ctx, store, owner.ID, "upcominglookeduplibrary", "affe", library)
	resolveLookup(t, ctx, store, owner.ID, "upcominglookeduplibrary", "hund", library)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	placement, err := store.StudyPlacement(ctx, owner.ID, current.word("affe"))
	require.NoError(t, err)
	require.Equal(t, domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 2, BookID: current.book.ID}, placement)

	tierBook, err := store.StudyTierBook(ctx, owner.ID, current.word("affe"))
	require.NoError(t, err)
	assert.Equal(t, current.book.ID, tierBook, "tier 1 names the Current reading")
	lookedUpOnce, err := store.StudyPlacement(ctx, owner.ID, current.word("hund"))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyPlacement{Tier: domain.StudyTierFrequency}, lookedUpOnce,
		"a word looked up once and coming up once stays in frequency order")
	noTierBook, err := store.StudyTierBook(ctx, owner.ID, current.word("hund"))
	require.NoError(t, err)
	assert.Empty(t, noTierBook, "a frequency-tier word has no tier Book")
	idiomTierBook, err := store.StudyTierBook(ctx, owner.ID, domain.IdiomItem("de", "ins gras beissen"))
	require.NoError(t, err)
	assert.Empty(t, idiomTierBook, "an Idiom has no tier Book (ADR 0156)")
}

func TestStudyReadingSignalsIgnoresUnanalysedAndUnreadyBooks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-eligibility")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	started := newUpcomingBook(t, ctx, store, owner.ID, "started", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "haus", 0, 4)},
		[]concordanceSentence{upcomingSentence(unit, 0, 0, "haus", noun("haus", 0, 4))})
	unready := newUpcomingBook(t, ctx, store, owner.ID, "unready", "",
		[]domain.ExtractedUnit{concordanceUnit(0, "unready", "buch", 0, 4)},
		[]concordanceSentence{upcomingSentence("epub-unit-v1:0:unready", 0, 0, "buch", noun("buch", 0, 4))})
	unready.setStatusAt("reading", time.Now().UTC().Add(-26*time.Hour))
	_, err = store.Pool().Exec(ctx, `DELETE FROM vocabulary_browse_count_readiness WHERE owner_id=$1 AND book_id=$2`, owner.ID, unready.book.ID)
	require.NoError(t, err)
	unanalysed, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Unanalysed", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "upcoming-unanalysed-"+uuid.NewString(), "keyhash")
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, owner.ID, "unanalyseddigest", unanalysed.ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO book_status_reports(owner_id,device_id,document_digest,status,status_date,observed_at) VALUES($1,$2,'unanalyseddigest','reading',$3,now())`, owner.ID, device.ID, time.Now().UTC().Add(-26*time.Hour))
	require.NoError(t, err)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	readText, err := store.StudyReadText(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, readText, 2, "every analysed Book has a Read text entry, whether or not its Browse counts are ready")
	readTextBooks := make([]string, 0, len(readText))
	for _, book := range readText {
		readTextBooks = append(readTextBooks, book.BookID)
		assert.Empty(t, book.Ranges, "a Book with no counting Read span has no Read text")
	}
	assert.ElementsMatch(t, []string{started.book.ID, unready.book.ID}, readTextBooks)
	assert.NotContains(t, readTextBooks, unanalysed.ID, "a Book without a current analysis has no Read text")
	assert.Empty(t, signals.UpcomingOther, "a Started Book without a current analysis or ready counts contributes no other-Book counts")
	assert.Equal(t, started.book.ID, signals.CurrentBookID)
	assert.Equal(t, 1, signals.UpcomingCurrent[started.word("haus")])
}

// A correction on a shared span applies only to the span's first token even
// when that first token is a non-vocabulary part of speech skipped by the page
// filter (ADR 0150), and a separable verb prefix with an ADP part of speech
// still splits its verb without counting as vocabulary (#3677).
func TestStudyReadingSignalsAppliesSharedSpanAndNonVocabPrefixRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-shared-span-prefix")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "sharedspan", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "im haus am berg stehe an haus", 0, 29)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "im haus am berg",
				// Shared span [0,7): first token is DET (skipped by SQL UPOS filter),
				// second is NOUN. A correction on [0,7) must NOT apply to "haus".
				concordanceToken{Surface: "im", Lemma: "in", Upos: "DET", Dependency: "case", Head: 1, Start: 0, End: 2},
				concordanceToken{Surface: "haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Morphology: map[string]string{"Case": "Dat", "Number": "Sing"}, Start: 0, End: 2},
				// Shared span [8,15): both tokens are NOUN; correction on [8,15)
				// applies only to the first ("berg"), not the second ("tal").
				concordanceToken{Surface: "berg", Lemma: "berg", Upos: "NOUN", Dependency: "conj", Morphology: map[string]string{"Case": "Dat", "Number": "Sing"}, Start: 8, End: 15},
				concordanceToken{Surface: "tal", Lemma: "tal", Upos: "NOUN", Dependency: "conj", Start: 8, End: 15},
				// Same start_offset as [8,15) with a different end_offset: must not
				// match the [8,15) correction even though start_offset is in the unit's
				// correction_starts multirange.
				concordanceToken{Surface: "fluss", Lemma: "fluss", Upos: "NOUN", Dependency: "conj", Start: 8, End: 12},
			),
			upcomingSentence(unit, 1, 16, "stehe an",
				// Separable verb with an ADP particle (not in the vocabulary
				// part-of-speech set): the verb must still be recorded as split in
				// UpcomingForms.
				concordanceToken{Surface: "stehe", Lemma: "anstehen", Upos: "VERB", Dependency: "root", Morphology: map[string]string{"VerbForm": "Fin"}, Start: 16, End: 21},
				concordanceToken{Surface: "an", Lemma: "an", Upos: "ADP", Dependency: "compound:prt", Head: 0, Start: 22, End: 24},
			),
		})
	_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version)
VALUES($1,$2,$3,$4,$5,0,2,'ignoriert','de','1'),
      ($1,$2,$3,$4,$5,8,15,'gipfel','de','1')`, owner.ID, f.book.ID, f.corpus, f.runID, unit)
	require.NoError(t, err)

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	requirePlacementsMatch(t, ctx, store, owner.ID, signals)

	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("haus")], "a correction on a shared span starting with DET must not apply to the following NOUN")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("ignoriert"))
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("gipfel")], "the first token of a shared span receives its correction")
	assert.NotContains(t, signals.UpcomingCurrent, f.word("berg"))
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("tal")], "the second token of a shared span keeps its analyzed lemma")
	assert.Equal(t, 1, signals.UpcomingCurrent[f.word("fluss")], "a token with a different end_offset does not inherit a correction at the same start_offset")

	verb := domain.WordItem("de", "anstehen", "VERB", "")
	splitForm := domain.NewStudyContextForm("stehe", map[string]string{"VerbForm": "Fin"}, true)
	require.Contains(t, signals.UpcomingForms, verb)
	assert.True(t, signals.UpcomingForms[verb].ReviewContextForms().Contains(splitForm), "an ADP separable prefix still splits its verb")
	assert.NotContains(t, signals.UpcomingCurrent, domain.WordItem("de", "an", "ADP", ""), "an ADP separable prefix does not count as vocabulary")
}
