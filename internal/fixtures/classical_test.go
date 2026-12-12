package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureClassicalCatalogCarriesConstituentBooksAndAWholeWork(t *testing.T) {
	catalog, err := NewClassicalCatalog()
	require.NoError(t, err)

	assert.Equal(t, classical.CatalogCounts{Works: 5, Authors: 4, Units: 5}, catalog.Counts())

	iliad, ok := catalog.Work("fixture-iliad")
	require.True(t, ok)
	assert.Equal(t, "Iliad", iliad.Title)
	assert.Equal(t, "Homer", iliad.Author)
	assert.Equal(t, "Fixture reviewed edition", iliad.EditionLabel)
	assert.Equal(t, "μῆνιν ἄειδε θεὰ Πηληϊάδεω Ἀχιλῆος", iliad.Opening)
	assert.Equal(t, 3, iliad.ConstituentBooks)
	require.Len(t, iliad.Units, 1)
	require.Equal(t, "fixture-iliad", iliad.Units[0].Key)
	require.Len(t, iliad.Units[0].Contents, 3)

	odyssey, ok := catalog.Work("fixture-odyssey")
	require.True(t, ok)
	assert.Equal(t, 3, odyssey.ConstituentBooks)
	require.Len(t, odyssey.Units, 1)
	assert.Len(t, odyssey.Units[0].Contents, 3, "the whole-work unit lists its constituent books")

	hellenica, ok := catalog.Work("fixture-hellenica")
	require.True(t, ok)
	require.Len(t, hellenica.Units, 1)
	assert.Zero(t, hellenica.Units[0].ConstituentBook)
}

func TestFixtureClassicalAddCreatesMetadataOnlyToReadBooks(t *testing.T) {
	store := NewStore()
	report, err := store.AddClassicalReadingUnits(context.Background(), OwnerID, []string{
		"fixture-iliad",
	})
	require.NoError(t, err)
	assert.Equal(t, 1, report.CreatedBooks())

	owned, err := store.ListOwnedClassicalReadingUnits(context.Background(), OwnerID)
	require.NoError(t, err)
	require.Len(t, owned, 1)
	assert.Equal(t, "fixture-iliad", owned[0].ReadingUnitKey)

	for _, unit := range owned {
		detail, err := store.GetBookDetail(context.Background(), OwnerID, unit.BookID)
		require.NoError(t, err)
		assert.Equal(t, "Iliad", detail.Book.Title)
		assert.Equal(t, "Homer", detail.Book.Author)
		assert.Equal(t, classical.Language, detail.Book.LanguageTag)
		assert.Equal(t, domain.MyBookBucketToRead, detail.WorkflowBucket())
		require.NotNil(t, detail.ReadingUnit)
		assert.Equal(t, unit.ReadingUnitKey, detail.ReadingUnit.ReadingUnitKey)
		assert.Equal(t, "fixture-iliad", detail.ReadingUnit.WorkKey)
	}

	supported, err := store.ListSupportedLanguages(context.Background())
	require.NoError(t, err)
	assert.Contains(t, supported, domain.SupportedLanguage{Language: classical.Language, DisplayName: classical.LanguageDisplayName})
}

func TestFixtureClassicalReAddKeepsTheSameBooks(t *testing.T) {
	store := NewStore()
	first, err := store.AddClassicalReadingUnits(context.Background(), OwnerID, []string{"fixture-iliad", "fixture-odyssey"})
	require.NoError(t, err)
	require.Len(t, first.Books, 2)
	bookID := first.Books[0].BookID

	again, err := store.AddClassicalReadingUnits(context.Background(), OwnerID, []string{"fixture-iliad", "fixture-odyssey", "fixture-odyssey"})
	require.NoError(t, err)
	assert.Zero(t, again.CreatedBooks())
	assert.Equal(t, []string{bookID, first.Books[1].BookID}, []string{again.Books[0].BookID, again.Books[1].BookID})
	detail, err := store.GetBookDetail(context.Background(), OwnerID, bookID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketToRead, detail.WorkflowBucket(), "re-adding returns the same Book")
}

func TestFixtureClassicalToReadProjectionMakesOneBookReadyForTheChooser(t *testing.T) {
	store := NewStore()
	report, err := store.AddClassicalReadingUnits(context.Background(), OwnerID, []string{"fixture-iliad"})
	require.NoError(t, err)
	bookID := report.Books[0].BookID

	preparation := ClassicalPreparation{}
	handle, err := preparation.SubmitClassicalPreparation(context.Background(), OwnerID, bookID)
	require.NoError(t, err)
	assert.True(t, handle.Complete)

	detail, err := store.GetBookDetail(context.Background(), OwnerID, bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.Acquired)
	assert.Equal(t, fixtureClassicalCorpusID("fixture-iliad"), detail.Acquired.CorpusID)
	assert.True(t, detail.Classification().AnalysisInEffect())
}

func TestFixtureClassicalAddRejectsIncompleteRequests(t *testing.T) {
	store := NewStore()
	ctx := context.Background()
	_, err := store.AddClassicalReadingUnits(ctx, "  ", []string{"fixture-iliad-1"})
	require.ErrorContains(t, err, "owner is required")
	_, err = store.AddClassicalReadingUnits(ctx, OwnerID, nil)
	require.ErrorContains(t, err, "at least one Reading unit")
	_, err = store.AddClassicalReadingUnits(ctx, OwnerID, []string{"fixture-iliad-1", "  "})
	require.ErrorContains(t, err, "key is required")
}

func TestFixtureClassicalCatalogRefusesWithdrawnUnits(t *testing.T) {
	store := NewStore()
	store.SeedWithdrawnClassicalBooks()
	ctx := t.Context()
	t.Run("Add", func(t *testing.T) {
		_, err := store.AddClassicalReadingUnits(ctx, OwnerID, []string{"fixture-iliad-1"})
		require.ErrorContains(t, err, "is not current")
	})
	t.Run("Previously read", func(t *testing.T) {
		_, err := store.MarkClassicalReadingUnitPreviouslyRead(ctx, OwnerID, "fixture-iliad-1", time.Now())
		require.ErrorContains(t, err, "is not current")
	})
}

func TestFixtureClassicalInsightsSpreadConstituentBooksAcrossBands(t *testing.T) {
	insights := ClassicalInsights{}
	for key, want := range map[string]domain.CoverageBand{
		"fixture-iliad-1": domain.CoverageBand99Plus,
		"fixture-iliad-2": domain.CoverageBand97To99,
		"fixture-iliad-3": domain.CoverageBandBelow95,
	} {
		coverage, err := insights.Coverage(context.Background(), OwnerID, fixtureClassicalCorpusID(key))
		require.NoError(t, err)
		assert.Equal(t, want, domain.CoverageBandFor(coverage.MatureTokenCount, coverage.AnalyzableTokenCount), key)
	}
}

func TestFixtureBookDetailCoverageOnlyOnTheChapterRead(t *testing.T) {
	t.Parallel()
	store := NewStore()
	ctx := context.Background()

	lean, err := store.GetBookDetail(ctx, OwnerID, BookID)
	require.NoError(t, err)
	require.Zero(t, lean.CoverageTotalTokens, "the generic detail read is lean")
	require.Zero(t, lean.CoverageMatureTokens)

	withChapter, err := store.GetBookDetailWithChapter(ctx, OwnerID, BookID)
	require.NoError(t, err)
	require.Equal(t, int64(1000), withChapter.CoverageTotalTokens)
	require.Equal(t, int64(974), withChapter.CoverageMatureTokens)

	_, err = store.GetBookDetail(ctx, OwnerID, "not-a-book")
	require.ErrorIs(t, err, domain.ErrNotFound)
}
