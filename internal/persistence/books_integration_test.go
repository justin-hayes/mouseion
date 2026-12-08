//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestBook returns b the way the Book intake paths build it: a chosen
// language tag is normalised, then the Book is validated.
func newTestBook(b domain.Book) (domain.Book, error) {
	if b.LanguageState == domain.LanguageChosen {
		b.LanguageTag = canonicalization.NormalizeLanguage(b.LanguageTag)
	}
	return b, b.Validate()
}

func TestMyBooksPersistenceAndBackfill(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)

	alice, err := store.CreateUser(ctx, "books-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "books-bob")
	require.NoError(t, err)

	legacySources := []struct {
		owner, language, identifier, title string
	}{
		{alice.ID, "de", "legacy-de", "Deutsches Buch"},
		{alice.ID, "it", "legacy-it", "Libro italiano"},
		{bob.ID, "fr", "legacy-fr", "Livre français"},
	}
	legacyIDs := make([]string, 0, len(legacySources))
	for i, source := range legacySources {
		id := insertLegacySource(t, ctx, pool, source.owner, source.language, source.identifier, source.title, []byte("legacy-epub-"+string(rune('a'+i))))
		legacyIDs = append(legacyIDs, id)
	}
	for i, source := range legacySources {
		err = seedAliasedBook(t, ctx, store, source.owner, source.identifier, source.title, "", source.language)
		require.NoError(t, err)
		var bookID string
		err = pool.QueryRow(ctx, `SELECT book_id::text FROM book_aliases WHERE owner_id=$1 AND value=$2`, source.owner, source.identifier).Scan(&bookID)
		require.NoError(t, err)
		err = store.LinkSourceToBook(ctx, source.owner, bookID, legacyIDs[i])
		require.NoError(t, err)
	}

	books, err := store.ListMyBooks(ctx, alice.ID)
	require.NoError(t, err)
	assert.Len(t, books, 2, "alice backfill books")
	for _, source := range legacySources[:2] {
		book, found, resolveErr := store.ResolveBookByAlias(ctx, source.owner, domain.NamespaceSourceIdentifier, source.identifier)
		require.NoError(t, resolveErr)
		assert.True(t, found, "backfill alias %q", source.identifier)
		assert.Equal(t, domain.LanguageChosen, book.LanguageState, "backfill alias %q", source.identifier)
		assert.Equal(t, source.language, book.LanguageTag, "backfill alias %q", source.identifier)
	}
	var linkedCount int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM source_materials WHERE book_id IS NOT NULL`).Scan(&linkedCount)
	require.NoError(t, err)
	assert.Equal(t, len(legacySources), linkedCount)

	metadataOnly, err := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: "Unacquired book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageUnknown})
	require.NoError(t, err)
	retriedMetadata, err := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: "Unacquired book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageUnknown})
	require.NoError(t, err)
	assert.NotEqual(t, metadataOnly.ID, retriedMetadata.ID, "repeated metadata create reused book")
	books, err = store.ListMyBooks(ctx, alice.ID)
	require.NoError(t, err)
	assert.True(t, containsBook(books, metadataOnly.ID), "metadata-only book missing from My Books")
	view, err := store.ListMyBooksWithEvidence(ctx, alice.ID)
	require.NoError(t, err)
	var metadataView *domain.MyBook
	for i := range view {
		if view[i].Book.ID == metadataOnly.ID {
			metadataView = &view[i]
			break
		}
	}
	require.NotNil(t, metadataView, "metadata-only read model")
	assert.Nil(t, metadataView.Acquired)
	assert.Equal(t, domain.BookNotAcquired, metadataView.EvidenceState())
	assert.Equal(t, domain.LanguageUnknown, metadataView.Book.LanguageState)

	promotion, err := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: "Promote this book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageUnknown})
	require.NoError(t, err)
	promotionSource := putBookSource(t, ctx, store, alice.ID, "promotion-source", "Promoted", []byte("promotion-epub"), "promoted")
	resolvedPromotion, err := store.ResolveOrCreateBookForAcquisitionForBook(ctx, alice.ID, promotion.ID, promotionSource.SourceIdentifier, promotionSource.Language, promotionSource.Title)
	require.NoError(t, err)
	assert.Equal(t, promotion.ID, resolvedPromotion)
	err = store.LinkSourceToBook(ctx, alice.ID, promotion.ID, promotionSource.ID)
	require.NoError(t, err)
	promotionRepeat, repeatErr := store.ResolveOrCreateBookForAcquisitionForBook(ctx, alice.ID, promotion.ID, promotionSource.SourceIdentifier, promotionSource.Language, promotionSource.Title)
	require.NoError(t, repeatErr)
	assert.Equal(t, promotion.ID, promotionRepeat)
	view, err = store.ListMyBooksWithEvidence(ctx, alice.ID)
	require.NoError(t, err)
	foundPromotion := false
	for i := range view {
		if view[i].Book.ID == promotion.ID {
			foundPromotion = true
			require.NotNil(t, view[i].Acquired, "promoted read model")
			assert.Equal(t, promotionSource.ID, view[i].Acquired.Source.ID, "promoted read model")
			assert.Equal(t, domain.LanguageUnknown, view[i].Book.LanguageState, "promoted read model")
			assert.Empty(t, view[i].Book.LanguageTag, "promoted read model")
			assert.Equal(t, domain.BookAcquiredUnassessed, view[i].EvidenceState(), "promoted read model")
			break
		}
	}
	assert.True(t, foundPromotion, "promoted book missing from My Books read model")

	first := putBookSource(t, ctx, store, alice.ID, "acquisition-source", "Acquired", []byte("epub-one"), "readable")
	bookID, err := store.ResolveOrCreateBookForAcquisition(ctx, alice.ID, first.SourceIdentifier, first.Language, first.Title)
	require.NoError(t, err)
	err = store.LinkSourceToBook(ctx, alice.ID, bookID, first.ID)
	require.NoError(t, err)
	_, found, err := store.FindSourceMaterialForAcquisition(ctx, alice.ID, first.SourceIdentifier, first.ContentHash)
	require.NoError(t, err)
	assert.True(t, found, "same acquisition was not found")
	_, found, err = store.FindSourceMaterialForAcquisition(ctx, alice.ID, first.SourceIdentifier, domain.EPUBContentDigest([]byte("epub-two")))
	require.NoError(t, err)
	assert.False(t, found, "changed acquisition was reported present")
	repeated := putBookSource(t, ctx, store, alice.ID, "acquisition-source", "Acquired", []byte("epub-one"), "readable")
	repeatedBookID, err := store.ResolveOrCreateBookForAcquisition(ctx, alice.ID, repeated.SourceIdentifier, repeated.Language, repeated.Title)
	require.NoError(t, err)
	assert.Equal(t, bookID, repeatedBookID, "repeated acquisition")
	assert.Equal(t, first.ID, repeated.ID, "repeated acquisition")
	changed := putBookSource(t, ctx, store, alice.ID, "acquisition-source", "Acquired", []byte("epub-two"), "readable")
	changedBookID, err := store.ResolveOrCreateBookForAcquisition(ctx, alice.ID, changed.SourceIdentifier, changed.Language, changed.Title)
	require.NoError(t, err)
	assert.Equal(t, bookID, changedBookID, "changed acquisition")
	assert.Equal(t, first.ID, changed.ID, "changed acquisition")
	var revisions int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM source_content_revisions WHERE owner_id=$1 AND source_material_id=$2`, alice.ID, first.ID).Scan(&revisions)
	require.NoError(t, err)
	assert.Equal(t, 2, revisions)

	otherSource := putBookSource(t, ctx, store, bob.ID, "acquisition-source", "Acquired", []byte("epub-one"), "readable")
	otherBookID, err := store.ResolveOrCreateBookForAcquisition(ctx, bob.ID, otherSource.SourceIdentifier, otherSource.Language, otherSource.Title)
	require.NoError(t, err)
	assert.NotEqual(t, bookID, otherBookID, "cross-owner acquisition reused a Book")
	t.Run("cross-owner book lookup is not found", func(t *testing.T) {
		_, err := store.GetBook(ctx, alice.ID, otherBookID)
		require.ErrorIs(t, err, ErrNotFound)
	})
	err = store.LinkSourceToBook(ctx, bob.ID, otherBookID, otherSource.ID)
	require.NoError(t, err)

	secondBook, err := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: "Second", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageUnknown})
	require.NoError(t, err)
	err = store.AddBookAlias(ctx, alice.ID, bookID, domain.AliasStrongBibliographic, "isbn", "978-conflict")
	require.NoError(t, err)
	t.Run("conflicting alias is rejected", func(t *testing.T) {
		err := store.AddBookAlias(ctx, alice.ID, secondBook.ID, domain.AliasStrongBibliographic, "isbn", "978-conflict")
		require.ErrorIs(t, err, ErrAliasConflict)
	})
	resolved, found, err := store.ResolveBookByAlias(ctx, alice.ID, "isbn", "978-conflict")
	require.NoError(t, err)
	assert.True(t, found, "alias was reassigned")
	assert.Equal(t, bookID, resolved.ID, "alias was reassigned")
	t.Run("source linked to another book is rejected", func(t *testing.T) {
		err := store.LinkSourceToBook(ctx, alice.ID, secondBook.ID, first.ID)
		require.ErrorIs(t, err, ErrSourceBookConflict)
	})

	err = store.RemoveBookFromMyBooks(ctx, alice.ID, bookID)
	require.NoError(t, err)
	books, err = store.ListMyBooks(ctx, alice.ID)
	require.NoError(t, err)
	assert.False(t, containsBook(books, bookID), "removed book still active")
	removed, err := store.GetBook(ctx, alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, bookID, removed.ID, "removal keeps the Book's identity")
	_, found, err = store.ResolveBookByAlias(ctx, alice.ID, domain.NamespaceSourceIdentifier, "acquisition-source")
	require.NoError(t, err)
	assert.False(t, found, "connectionless acquisition source alias was persisted")

	t.Run("invalid alias is rejected", func(t *testing.T) {
		err := store.AddBookAlias(ctx, alice.ID, secondBook.ID, "invalid", "failure", "must-not-commit")
		require.Error(t, err, "invalid alias was accepted")
	})
	var invalidAliases int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM book_aliases WHERE owner_id=$1 AND value='must-not-commit'`, alice.ID).Scan(&invalidAliases)
	require.NoError(t, err)
	assert.Zero(t, invalidAliases, "failed alias left partial row")

}

func TestActiveStudyLanguagePersistenceResolvesLazily(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)

	alice, err := store.CreateUser(ctx, "active-language-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "active-language-bob")
	require.NoError(t, err)
	got, err := store.GetStoredActiveStudyLanguage(ctx, alice.ID)
	require.NoError(t, err)
	assert.Empty(t, got)
	err = store.SetActiveStudyLanguage(ctx, alice.ID, "IT_it")
	require.NoError(t, err)
	got, err = store.GetStoredActiveStudyLanguage(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", got)
	got, err = store.GetStoredActiveStudyLanguage(ctx, bob.ID)
	require.NoError(t, err)
	assert.Empty(t, got)

	deBook, err := newTestBook(domain.Book{OwnerID: alice.ID, Title: "German", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	_, err = store.CreateBook(ctx, deBook)
	require.NoError(t, err)
	itBook, err := newTestBook(domain.Book{OwnerID: alice.ID, Title: "Italian", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "it"})
	require.NoError(t, err)
	itBook, err = store.CreateBook(ctx, itBook)
	require.NoError(t, err)

	// Creation order decides: the Italian Book was created last.
	languages, err := store.ListStudyLanguages(ctx, alice.ID)
	require.NoError(t, err)
	recent, err := store.MostRecentlyActivatedStudyLanguage(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", recent, "the most recently created Book wins")
	assert.Equal(t, "it", domain.ResolveActiveStudyLanguage(languages, "fr", recent))

	// Retagging the newest Book away from a chosen language leaves the older
	// creation as the starting language, without touching the stored context.
	_, err = store.UpdateBookMetadata(ctx, alice.ID, itBook.ID, itBook.Title, itBook.Author, domain.LanguageUnknown, "")
	require.NoError(t, err)
	recent, err = store.MostRecentlyActivatedStudyLanguage(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, "de", recent)
	got, err = store.GetStoredActiveStudyLanguage(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", got, "the stored active language is read-time fallback only")
	languages, err = store.ListStudyLanguages(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, "de", domain.ResolveActiveStudyLanguage(languages, "fr", recent))
}

// TestMyBooksEvidenceListsEveryBookWhateverItsMembership pins ADR 0167: the My
// Books evidence view no longer joins book_membership, so a Book whose row is
// not active is still part of the learner's collection.
func TestMyBooksEvidenceListsEveryBookWhateverItsMembership(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)

	owner, err := store.CreateUser(ctx, "every-book-owner")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Never removed", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE book_membership SET state = 'removed', removed_at = now(), activated_at = NULL WHERE owner_id = $1 AND book_id = $2`, owner.ID, book.ID)
	require.NoError(t, err)

	listed, err := store.ListMyBooksWithEvidence(ctx, owner.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1, "a non-active membership never hides the Book")
	assert.Equal(t, book.ID, listed[0].Book.ID)
}

func TestGetBookDetailResolvesBookAndSourceIDsWithinOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)

	alice, err := store.CreateUser(ctx, "book-detail-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "book-detail-bob")
	require.NoError(t, err)
	metadata, err := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: "Metadata", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageUnknown})
	require.NoError(t, err)
	metadataDetail, err := store.GetBookDetail(ctx, alice.ID, metadata.ID)
	require.NoError(t, err)
	assert.Nil(t, metadataDetail.Acquired)
	assert.Equal(t, domain.BookNotAcquired, metadataDetail.EvidenceState())

	source := putBookSource(t, ctx, store, alice.ID, "detail-source", "Acquired", []byte("detail-epub"), "de")
	bookID, err := store.ResolveOrCreateBookForAcquisition(ctx, alice.ID, source.SourceIdentifier, source.Language, source.Title)
	require.NoError(t, err)
	err = store.LinkSourceToBook(ctx, alice.ID, bookID, source.ID)
	require.NoError(t, err)
	for _, id := range []string{bookID, source.ID} {
		detail, detailErr := store.GetBookDetail(ctx, alice.ID, id)
		require.NoError(t, detailErr)
		assert.Equal(t, bookID, detail.Book.ID, "detail id=%q", id)
		require.NotNil(t, detail.Acquired, "detail id=%q", id)
		assert.Equal(t, source.ID, detail.Acquired.Source.ID, "detail id=%q", id)
		assert.Equal(t, domain.BookAcquiredUnassessed, detail.EvidenceState(), "detail id=%q", id)
	}
	t.Run("cross-owner detail lookup is not found", func(t *testing.T) {
		_, err := store.GetBookDetail(ctx, bob.ID, bookID)
		require.ErrorIs(t, err, ErrNotFound)
	})
	t.Run("missing detail lookup is not found", func(t *testing.T) {
		_, err := store.GetBookDetail(ctx, alice.ID, "missing")
		require.ErrorIs(t, err, ErrNotFound)
	})
}

func TestListStudyLanguagesDerivesActiveChosenBooks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)

	alice, err := store.CreateUser(ctx, "study-languages-alice")
	require.NoError(t, err)
	_, err = store.PutSupportedLanguage(ctx, "de", "German")
	require.NoError(t, err)
	_, err = store.PutSupportedLanguage(ctx, "el", "Greek")
	require.NoError(t, err)
	inputs := []struct {
		title, language string
		state           string
	}{
		{title: "German one", language: "DE_de", state: domain.LanguageChosen},
		{title: "German two", language: "de-DE", state: domain.LanguageChosen},
		{title: "Greek", language: "el", state: domain.LanguageChosen},
		{title: "Fallback", language: "PT_br", state: domain.LanguageChosen},
		{title: "Unknown", state: domain.LanguageUnknown},
	}
	for _, input := range inputs {
		book, bookErr := newTestBook(domain.Book{OwnerID: alice.ID, Title: input.title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: input.state, LanguageTag: input.language})
		require.NoError(t, bookErr)
		_, err = store.CreateBook(ctx, book)
		require.NoError(t, err)
	}
	books, err := store.ListMyBooks(ctx, alice.ID)
	require.NoError(t, err)
	var duplicateBookID string
	for _, book := range books {
		if book.Title == "German one" {
			duplicateBookID = book.ID
			break
		}
	}
	require.NotEmpty(t, duplicateBookID, "German one book missing")
	err = store.RemoveBookFromMyBooks(ctx, alice.ID, duplicateBookID)
	require.NoError(t, err)

	languages, err := store.ListStudyLanguages(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, languages, 3)
	assert.Equal(t, domain.StudyLanguage{Language: "de", DisplayName: "German"}, languages[0])
	assert.Equal(t, domain.StudyLanguage{Language: "el", DisplayName: "Greek"}, languages[1])
	assert.Equal(t, domain.StudyLanguage{Language: "pt", DisplayName: "pt"}, languages[2])
	err = store.SetActiveStudyLanguage(ctx, alice.ID, "el")
	require.NoError(t, err)
	active, err := store.GetStoredActiveStudyLanguage(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, "el", active)
}

func TestResolveOrCreateBookForAcquisitionReusesAliasesAndRejectsConflicts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, url)

	owner, err := store.CreateUser(ctx, "acquisition-resolution-owner")
	require.NoError(t, err)

	aliased, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Aliased", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageUnknown})
	require.NoError(t, err)
	require.NoError(t, store.AddBookAlias(ctx, owner.ID, aliased.ID, domain.AliasStrongBibliographic, domain.NamespaceSourceIdentifier, "legacy-alias-source"))

	t.Run("a connectionless source alias resolves to its Book", func(t *testing.T) {
		resolved, err := store.ResolveOrCreateBookForAcquisition(ctx, owner.ID, "legacy-alias-source", "de", "Aliased")
		require.NoError(t, err)
		assert.Equal(t, aliased.ID, resolved)
	})

	other, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Other", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageUnknown})
	require.NoError(t, err)

	t.Run("an explicit Book that does not exist is not found", func(t *testing.T) {
		_, err := store.ResolveOrCreateBookForAcquisitionForBook(ctx, owner.ID, "00000000-0000-0000-0000-000000000000", "legacy-alias-source", "de", "Aliased")
		require.ErrorIs(t, err, ErrNotFound)
	})

	t.Run("an explicit Book that disagrees with the source alias is rejected", func(t *testing.T) {
		_, err := store.ResolveOrCreateBookForAcquisitionForBook(ctx, owner.ID, other.ID, "legacy-alias-source", "de", "Aliased")
		require.ErrorIs(t, err, ErrAliasConflict)
	})

	linkedSource := putBookSource(t, ctx, store, owner.ID, "linked-source", "Linked", []byte("linked-epub"), "linked text")
	linkedBook, err := store.ResolveOrCreateBookForAcquisition(ctx, owner.ID, linkedSource.SourceIdentifier, linkedSource.Language, linkedSource.Title)
	require.NoError(t, err)
	require.NoError(t, store.LinkSourceToBook(ctx, owner.ID, linkedBook, linkedSource.ID))

	t.Run("an explicit Book that disagrees with the linked source is rejected", func(t *testing.T) {
		_, err := store.ResolveOrCreateBookForAcquisitionForBook(ctx, owner.ID, other.ID, linkedSource.SourceIdentifier, linkedSource.Language, linkedSource.Title)
		require.ErrorIs(t, err, ErrSourceBookConflict)
	})
}

func insertLegacySource(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, language, identifier, title string, content []byte) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO source_materials(owner_id,language,source_identifier,title,media_type,content_hash,content,full_text) VALUES($1,$2,$3,$4,'application/epub+zip',$5,$6,$7) RETURNING id::text`, owner, language, identifier, title, "legacy:"+identifier, content, string(content)).Scan(&id))
	return id
}

func putBookSource(t *testing.T, ctx context.Context, store *PostgresStore, owner, identifier, title string, content []byte, fullText string) domain.SourceMaterial {
	t.Helper()
	return putBookSourceInLanguage(t, ctx, store, owner, "de", identifier, title, content, fullText)
}

func putBookSourceInLanguage(t *testing.T, ctx context.Context, store *PostgresStore, owner, language, identifier, title string, content []byte, fullText string) domain.SourceMaterial {
	t.Helper()
	unit := domain.ExtractedUnit{ID: domain.EPUBUnitID(0, "item"), Order: 0, SpineIndex: 0, ManifestID: "item", Text: fullText, EndOffset: uint64(len([]rune(fullText))), MediaType: "application/xhtml+xml", Linear: true}
	source, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{OwnerID: owner, Language: language, SourceIdentifier: identifier, Title: title, MediaType: "application/epub+zip", Content: content, FullText: fullText}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{unit}})
	require.NoError(t, err)
	return source
}

func containsBook(books []domain.Book, id string) bool {
	for _, book := range books {
		if book.ID == id {
			return true
		}
	}
	return false
}
