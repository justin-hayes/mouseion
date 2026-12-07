//go:build integration

package persistence

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analysisinsights"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMyBooksBrowseFiltersCountsPagingAndOwnership(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)

	alice, err := store.CreateUser(ctx, "browse-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "browse-bob")
	require.NoError(t, err)
	create := func(owner, title, state, tag, provenance string) domain.Book {
		input, createErr := newTestBook(domain.Book{OwnerID: owner, Title: title, MetadataProvenance: provenance, LanguageState: state, LanguageTag: tag})
		require.NoError(t, createErr)
		book, createErr := store.CreateBook(ctx, input)
		require.NoError(t, createErr)
		return book
	}

	percent := create(alice.ID, "100% real", domain.LanguageUnknown, "", domain.MetadataProvenanceCatalogueSync)
	create(alice.ID, "German Upper", domain.LanguageChosen, "DE", domain.MetadataProvenanceCatalogueSync)
	create(alice.ID, "German Lower", domain.LanguageChosen, "de", domain.MetadataProvenanceCatalogueSync)
	metadataDampf := create(alice.ID, "Metadata Donaudampf", domain.LanguageUnknown, "", domain.MetadataProvenanceCatalogueSync)
	authorBook := create(alice.ID, "The Lost Daughter", domain.LanguageChosen, "it", domain.MetadataProvenanceCatalogueSync)
	_, err = store.UpdateBookMetadata(ctx, alice.ID, authorBook.ID, authorBook.Title, "Elena Ferrante", authorBook.LanguageState, authorBook.LanguageTag)
	require.NoError(t, err)
	acquiredSource := putBookSource(t, ctx, store, alice.ID, "browse-acquired", "Acquired Donaudampf", []byte("browse-content"), "browse content")
	acquiredID, err := store.ResolveOrCreateBookForAcquisition(ctx, alice.ID, acquiredSource.SourceIdentifier, acquiredSource.Language, acquiredSource.Title)
	require.NoError(t, err)
	err = store.LinkSourceToBook(ctx, alice.ID, acquiredID, acquiredSource.ID)
	require.NoError(t, err)
	for i := range 26 {
		create(alice.ID, fmt.Sprintf("Page %02d", i), domain.LanguageChosen, "it", domain.MetadataProvenanceCatalogueSync)
	}
	tieA := create(alice.ID, "Same title", domain.LanguageUnknown, "", domain.MetadataProvenanceCatalogueSync)
	tieB := create(alice.ID, "Same title", domain.LanguageUnknown, "", domain.MetadataProvenanceCatalogueSync)
	create(bob.ID, "Metadata Donaudampf", domain.LanguageUnknown, "", domain.MetadataProvenanceCatalogueSync)

	result, err := store.ListMyBooksBrowse(ctx, alice.ID, "Donaudampf", "", "", false, 0, 25)
	require.NoError(t, err)
	assert.Equal(t, 2, result.Total)
	assert.Len(t, result.Items, 2)
	assert.Equal(t, 34, result.AllCount)
	for _, item := range result.Items {
		assert.Equal(t, alice.ID, item.Book.OwnerID, "cross-owner item leaked: %+v", item)
	}
	filtered, err := store.ListMyBooksBrowse(ctx, alice.ID, "", "it", string(domain.MyBookBucketToRead), false, 0, 25)
	require.NoError(t, err)
	assert.Equal(t, 27, filtered.Total, "every chosen Italian Book is To Read")
	assert.Equal(t, 27, filtered.ScopeTotal, "language scope count should include all chosen Books")
	assert.Equal(t, 27, filtered.Total, "every chosen Italian Book is To Read")
	require.Len(t, filtered.Items, 25)
	assert.Equal(t, domain.MyBookBucketToRead, filtered.Items[0].WorkflowBucket())
	search, err := store.ListMyBooksBrowse(ctx, alice.ID, "lost", "it", string(domain.MyBookBucketToRead), false, 0, 25)
	require.NoError(t, err)
	require.Len(t, search.Items, 1, "search should compose with disposition filtering")
	assert.Equal(t, authorBook.ID, search.Items[0].Book.ID)
	toReadPage, err := store.ListMyBooksBrowse(ctx, alice.ID, "", "it", string(domain.MyBookBucketToRead), false, 25, 25)
	require.NoError(t, err)
	assert.Equal(t, 27, toReadPage.Total)
	assert.Len(t, toReadPage.Items, 2, "paging should compose with disposition filtering")
	otherOwner, err := store.ListMyBooksBrowse(ctx, bob.ID, "", "it", string(domain.MyBookBucketToRead), false, 0, 25)
	require.NoError(t, err)
	assert.Zero(t, otherOwner.Total, "another owner's disposition results leaked")

	literal, err := store.ListMyBooksBrowse(ctx, alice.ID, "%", "", "", false, 0, 25)
	require.NoError(t, err)
	assert.Equal(t, 1, literal.Total)
	assert.Equal(t, percent.ID, literal.Items[0].Book.ID, "LIKE wildcard was not literal")
	authorResult, err := store.ListMyBooksBrowse(ctx, alice.ID, "ferrante", "", "", false, 0, 25)
	require.NoError(t, err)
	require.Len(t, authorResult.Items, 1)
	assert.Equal(t, authorBook.ID, authorResult.Items[0].Book.ID)

	deResult, err := store.ListMyBooksBrowse(ctx, alice.ID, "", "DE", "", false, 0, 25)
	require.NoError(t, err)
	assert.Equal(t, 3, deResult.Total, "German filter")
	for _, item := range deResult.Items {
		assert.Equal(t, domain.LanguageChosen, item.Book.LanguageState, "a study language never returns a Book whose language is not chosen: %+v", item)
		assert.Equal(t, "de", item.Book.LanguageTag)
	}
	unknownScope, err := store.ListMyBooksBrowse(ctx, alice.ID, "", domain.LanguageUnknown, "", false, 0, 25)
	require.NoError(t, err)
	assert.Zero(t, unknownScope.Total, "the retired unknown scope is no longer a language")
	assert.Empty(t, unknownScope.Items)
	unknown, err := store.ListMyBooksBrowse(ctx, alice.ID, "Donaudampf", "", "", false, 0, 25)
	require.NoError(t, err)
	assert.Equal(t, 2, unknown.Total)
	assert.Contains(t, []string{metadataDampf.ID, acquiredID}, unknown.Items[0].Book.ID, "a language-less Book is still a chosen Book")

	page, err := store.ListMyBooksBrowse(ctx, alice.ID, "", "", "", false, 25, 25)
	require.NoError(t, err)
	assert.Equal(t, 34, page.Total)
	assert.Len(t, page.Items, 9, "page slice")
	tieIDs := []string{tieA.ID, tieB.ID}
	orderedTies, err := store.ListMyBooksBrowse(ctx, alice.ID, "Same title", "", "", false, 0, 25)
	require.NoError(t, err)
	require.Len(t, orderedTies.Items, 2)
	assert.Equal(t, minString(tieIDs[0], tieIDs[1]), orderedTies.Items[0].Book.ID)
	assert.Equal(t, maxString(tieIDs[0], tieIDs[1]), orderedTies.Items[1].Book.ID)

	err = store.RemoveBookFromMyBooks(ctx, alice.ID, percent.ID)
	require.NoError(t, err)
	remaining, err := store.ListMyBooksBrowse(ctx, alice.ID, "", "", "", false, 0, 25)
	require.NoError(t, err)
	assert.Equal(t, 33, remaining.AllCount)
	assert.Equal(t, 33, remaining.Total)
	assert.NotContains(t, fmt.Sprint(remaining.Items), percent.ID, "removed membership remained in browse")
}

func TestMyBooksBrowseUsesKeysetBatchesAcrossLargeCollection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "browse-keyset")
	require.NoError(t, err)
	for i := range 260 {
		input, createErr := newTestBook(domain.Book{OwnerID: owner.ID, Title: fmt.Sprintf("Batch Book %03d", i), MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageUnknown})
		require.NoError(t, createErr)
		_, createErr = store.CreateBook(ctx, input)
		require.NoError(t, createErr)
	}

	page, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "", "", false, 250, 20)
	require.NoError(t, err)
	assert.Equal(t, 260, page.Total)
	require.Len(t, page.Items, 10)
	assert.Equal(t, "Batch Book 250", page.Items[0].Book.Title)
	assert.Equal(t, "Batch Book 259", page.Items[9].Book.Title)

	filtered, err := store.ListMyBooksBrowse(ctx, owner.ID, "Batch Book 25", "", "", false, 5, 5)
	require.NoError(t, err)
	assert.Equal(t, 10, filtered.Total)
	require.Len(t, filtered.Items, 5)
	assert.Equal(t, "Batch Book 255", filtered.Items[0].Book.Title)
	assert.Equal(t, "Batch Book 259", filtered.Items[4].Book.Title)
}

func TestMyBooksBrowseUsesOneWorkflowBucketForFiltersAndCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "browse-buckets")
	require.NoError(t, err)
	book, source := createReadingFixture(t, ctx, store, owner.ID, "bucket-german")
	makeAnalyzedToReadBook(t, ctx, store, book, source)

	toRead, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "de", string(domain.MyBookBucketToRead), false, 0, 25)
	require.NoError(t, err)
	assert.Equal(t, 1, toRead.Total)
	require.Len(t, toRead.Items, 1)
	assert.Equal(t, domain.MyBookBucketToRead, toRead.Items[0].WorkflowBucket())
	all, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "de", "", false, 0, 25)
	require.NoError(t, err)
	require.Len(t, all.Items, 1)
	assert.False(t, all.Items[0].IsCurrentReading)
	assert.Equal(t, domain.MyBookBucketToRead, all.Items[0].WorkflowBucket(), "the bucket never rewrites the stored disposition")

	// A Reading completion makes the same Book Read.
	_, err = store.ImportPreviouslyRead(ctx, owner.ID, book.ID)
	require.NoError(t, err)
	read, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "de", "", true, 0, 25)
	require.NoError(t, err)
	require.Len(t, read.Items, 1)
	assert.Equal(t, domain.MyBookBucketRead, read.Items[0].WorkflowBucket())
	require.Len(t, read.Items, 1)
	require.NotNil(t, read.Items[0].LatestCompletionAt)

	// A second language's Read Book never leaks into German counts.
	italian, italianSource := createReadingFixtureInLanguage(t, ctx, store, owner.ID, "it", "bucket-italian")
	makeAnalyzedToReadBook(t, ctx, store, italian, italianSource)
	_, err = store.ImportPreviouslyRead(ctx, owner.ID, italian.ID)
	require.NoError(t, err)
	italianRead, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "it", "", true, 0, 25)
	require.NoError(t, err)
	require.Len(t, italianRead.Items, 1)
	assert.Equal(t, italian.ID, italianRead.Items[0].Book.ID)
	germanRead, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "de", "", true, 0, 25)
	require.NoError(t, err)
	require.Len(t, germanRead.Items, 1)
	assert.Equal(t, book.ID, germanRead.Items[0].Book.ID, "Read history is scoped to the selected language")
}
func TestMyBooksBrowseProjectsPopulatedCoverageAndCurrentReading(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "browse-margin-evidence")
	require.NoError(t, err)
	book, source := createReadingFixtureInLanguage(t, ctx, store, owner.ID, "el", "margin-evidence")
	makeAnalyzedToReadBook(t, ctx, store, book, source)
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&runID))
	var corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT id::text FROM corpora WHERE owner_id=$1 AND source_material_id=$2`, owner.ID, source.ID).Scan(&corpusID))
	_, err = store.Pool().Exec(ctx, `UPDATE corpora SET analyzable_token_count=100, distinct_lemma_count=2 WHERE owner_id=$1 AND source_material_id=$2`, owner.ID, source.ID)
	require.NoError(t, err)
	const sourceDocumentID = "margin-evidence-unit"
	_, err = store.Pool().Exec(ctx, `INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset) VALUES($1,$2,$3,$4,0,'fixture evidence',0,2000)`, owner.ID, runID, corpusID, sourceDocumentID)
	require.NoError(t, err)
	insertToken := func(ordinal int64, lemma, upos, dependency string, start, end int64) {
		t.Helper()
		_, insertErr := store.Pool().Exec(ctx, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,morphology,dependency,head,start_offset,end_offset) VALUES($1,'el',$2,$3,0,$4,$5,$5,$5,$6,'{}'::jsonb,$7,0,$8,$9)`, owner.ID, runID, corpusID, ordinal, lemma, upos, dependency, start, end)
		require.NoError(t, insertErr)
	}
	for i := range int64(90) {
		start := i * 10
		insertToken(i, "σπίτι", "NOUN", "root", start, start+5)
	}
	for i := range int64(10) {
		start := int64(1000) + i*10
		insertToken(90+i, "πηγαίνω", "VERB", "root", start, start+7)
	}
	for i := range int64(5) {
		start := int64(1200) + i*10
		insertToken(100+i, "123", "NOUN", "root", start, start+3)
	}
	seedCoverageStudyWord(t, ctx, store, owner.ID, "el", "σπίτι", "NOUN", true)
	require.NoError(t, err)
	// Correct an unknown occurrence into Known, and exclude five formerly Known
	// occurrences. The browse projection must follow the same decisions as Reading.
	_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded) VALUES($1,$2,$3,$4,$5,1000,1007,'σπίτι','el','1',false)`, owner.ID, book.ID, corpusID, runID, sourceDocumentID)
	require.NoError(t, err)
	for i := range int64(5) {
		start := i * 10
		_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded) VALUES($1,$2,$3,$4,$5,$6,$7,NULL,NULL,NULL,true)`, owner.ID, book.ID, corpusID, runID, sourceDocumentID, start, start+5)
		require.NoError(t, err)
	}
	// Effective Browse counts after the correction (+1) and exclusions (-5).
	for _, count := range []struct {
		lemma, upos string
		occurrences int64
	}{{"σπίτι", "NOUN", 86}, {"πηγαίνω", "VERB", 9}} {
		_, err = store.Pool().Exec(ctx, `INSERT INTO vocabulary_browse_counts(owner_id,book_id,language,analysis_run_id,corpus_id,canonical_lemma,upos,occurrence_count) VALUES($1,$2,'el',$3,$4,$5,$6,$7)`, owner.ID, book.ID, runID, corpusID, count.lemma, count.upos, count.occurrences)
		require.NoError(t, err)
	}
	_, err = store.Pool().Exec(ctx, `INSERT INTO vocabulary_browse_count_readiness(owner_id,book_id,language,analysis_run_id,corpus_id,builder_version) VALUES($1,$2,'el',$3,$4,$5)`, owner.ID, book.ID, runID, corpusID, vocabularyBrowseCountBuilderVersion)
	require.NoError(t, err)
	browse, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "el", "", false, 0, 25)
	require.NoError(t, err)
	require.Len(t, browse.Items, 1)
	got := browse.Items[0]
	assert.False(t, got.IsCurrentReading)
	assert.Equal(t, int64(86), got.CoverageMatureTokens, "Mature identity plus corrections/exclusions drive Mature coverage")
	assert.Equal(t, int64(100), got.CoverageTotalTokens, "the source-derived denominator is authoritative even when occurrence exclusions exist")
	authoritativeCoverage, err := analysisinsights.NewService(store).Coverage(ctx, owner.ID, corpusID)
	require.NoError(t, err)
	assert.Equal(t, authoritativeCoverage.MatureTokenCount, got.CoverageMatureTokens, "My Books Mature matches the authoritative coverage service after exact-occurrence corrections and exclusions")
	assert.Equal(t, authoritativeCoverage.AnalyzableTokenCount, got.CoverageTotalTokens, "My Books total matches the authoritative source-derived denominator after exclusions")

	// The generic detail read stays lean and does not run the coverage query;
	// only the with-chapter read that Book detail and Current reading use
	// carries it. The cheap current-reading role is part of the detail read
	// model.
	t.Run("the generic detail read carries no coverage", func(t *testing.T) {
		detail, err := store.GetBookDetail(ctx, owner.ID, book.ID)
		require.NoError(t, err)
		assert.Zero(t, detail.CoverageMatureTokens)
		assert.Zero(t, detail.CoverageInStudyTokens)
		assert.Zero(t, detail.CoverageTotalTokens)
		assert.False(t, detail.IsCurrentReading, "the detail reads the projection's Current reading")
	})

	t.Run("the with-chapter detail read matches the browse coverage", func(t *testing.T) {
		withChapter, err := store.GetBookDetailWithChapter(ctx, owner.ID, book.ID)
		require.NoError(t, err)
		assert.Equal(t, got.CoverageMatureTokens, withChapter.CoverageMatureTokens)
		assert.Equal(t, got.CoverageInStudyTokens, withChapter.CoverageInStudyTokens)
		assert.Equal(t, got.CoverageTotalTokens, withChapter.CoverageTotalTokens)
	})

	t.Run("without ready counts the with-chapter read has zero coverage", func(t *testing.T) {
		_, err := store.Pool().Exec(ctx, `DELETE FROM vocabulary_browse_count_readiness WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID)
		require.NoError(t, err)
		notReady, err := store.GetBookDetailWithChapter(ctx, owner.ID, book.ID)
		require.NoError(t, err)
		assert.Zero(t, notReady.CoverageMatureTokens)
		assert.Zero(t, notReady.CoverageInStudyTokens)
		assert.Zero(t, notReady.CoverageTotalTokens)
	})

	t.Run("a failing coverage read fails the with-chapter read", func(t *testing.T) {
		_, err := store.Pool().Exec(ctx, `ALTER TABLE vocabulary_browse_counts RENAME TO vocabulary_browse_counts_gone`)
		require.NoError(t, err)
		_, err = store.GetBookDetailWithChapter(ctx, owner.ID, book.ID)
		require.Error(t, err)
	})
}

func TestMyBooksBrowseRejectsInvalidDispositionAndClampsPagination(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "browse-pagination")
	require.NoError(t, err)
	for _, title := range []string{"Alpha", "Beta", "Gamma"} {
		input, createErr := newTestBook(domain.Book{OwnerID: owner.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
		require.NoError(t, createErr)
		_, createErr = store.CreateBook(ctx, input)
		require.NoError(t, createErr)
	}

	t.Run("an unknown disposition is rejected before any read", func(t *testing.T) {
		_, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "", "bogus", false, 0, 25)
		require.ErrorIs(t, err, domain.ErrInvalidBrowseFilter)
	})

	clamped, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "", "", false, -3, -1)
	require.NoError(t, err)
	t.Run("a non-positive limit yields no items but keeps the scope total", func(t *testing.T) {
		assert.Equal(t, 3, clamped.Total)
		assert.Empty(t, clamped.Items)
	})

	overflow, err := store.ListMyBooksBrowse(ctx, owner.ID, "", "", "", false, 1, math.MaxInt)
	require.NoError(t, err)
	t.Run("an overflowing page end falls back to the collection end", func(t *testing.T) {
		require.Len(t, overflow.Items, 2)
		assert.Equal(t, "Beta", overflow.Items[0].Book.Title)
		assert.Equal(t, "Gamma", overflow.Items[1].Book.Title)
	})
}

func minString(left, right string) string {
	if left < right {
		return left
	}
	return right
}

func maxString(left, right string) string {
	if left > right {
		return left
	}
	return right
}
