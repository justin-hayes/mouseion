//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccountSessionAndLanguageMethods(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))

	user, err := store.CreateUserWithPassword(ctx, "alice", "hash-1")
	require.NoError(t, err)
	byName, hash, err := store.GetUserByUsername(ctx, "alice")
	require.NoError(t, err)
	assert.Equal(t, user.ID, byName.ID)
	assert.Equal(t, "hash-1", hash)
	byID, err := store.GetUserByID(ctx, user.ID)
	require.NoError(t, err)
	assert.Equal(t, "alice", byID.Username)
	_, _, err = store.GetUserByUsername(ctx, "nobody")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = store.GetUserByID(ctx, "00000000-0000-0000-0000-000000000000")
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, store.SetUserPassword(ctx, user.ID, "hash-2"))
	require.ErrorIs(t, store.SetUserPassword(ctx, "00000000-0000-0000-0000-000000000000", "x"), ErrNotFound)

	require.NoError(t, store.CreateSession(ctx, user.ID, "tok-1", time.Now().Add(time.Hour)))
	require.NoError(t, store.CreateSession(ctx, user.ID, "tok-2", time.Now().Add(time.Hour)))
	got, _, err := store.GetSession(ctx, "tok-1")
	require.NoError(t, err)
	assert.Equal(t, user.ID, got.ID)
	require.NoError(t, store.DeleteSession(ctx, "tok-1"))
	_, _, err = store.GetSession(ctx, "tok-1")
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, store.DeleteUserSessions(ctx, user.ID))
	_, _, err = store.GetSession(ctx, "tok-2")
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, store.SyncSupportedLanguages(ctx, []domain.SupportedLanguage{
		{Language: "de", DisplayName: "German"},
		{Language: "it"},
		{Language: ""},
	}))
	languages, err := store.ListSupportedLanguages(ctx)
	require.NoError(t, err)
	require.Len(t, languages, 2)
	named, err := store.PutSupportedLanguage(ctx, "fr", "  ")
	require.NoError(t, err)
	assert.Equal(t, "fr", named.DisplayName)

	skipped, err := store.OnboardingEreaderStepSkipped(ctx, user.ID)
	require.NoError(t, err)
	assert.False(t, skipped)
	require.NoError(t, store.SkipOnboardingEreaderStep(ctx, user.ID, time.Now()))
	skipped, err = store.OnboardingEreaderStepSkipped(ctx, user.ID)
	require.NoError(t, err)
	assert.True(t, skipped)

	active, err := store.GetStoredActiveStudyLanguage(ctx, user.ID)
	require.NoError(t, err)
	assert.Empty(t, active)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, user.ID, "de"))
	active, err = store.GetStoredActiveStudyLanguage(ctx, user.ID)
	require.NoError(t, err)
	assert.Equal(t, "de", active)
	_, err = store.MostRecentlyActivatedStudyLanguage(ctx, user.ID)
	require.ErrorIs(t, err, ErrNotFound, "no Book yet")
	_, err = store.ListStudyProgressLanguages(ctx, user.ID)
	require.NoError(t, err)
	_, err = store.ListAnalysisJobs(ctx, user.ID)
	require.NoError(t, err)
}

func TestReviewSentenceCurationAndSourceLookups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "curator")
	require.NoError(t, err)
	source, err := store.PutSourceMaterial(ctx, domain.SourceMaterial{OwnerID: owner.ID, Language: "de", SourceIdentifier: "cur", Title: "Cur", MediaType: "text/plain", ContentHash: "cur-hash", Content: []byte("Haus"), FullText: "Haus"})
	require.NoError(t, err)
	artifact := domain.NormalizedArtifact{ContentHash: "cur-artifact", Language: "de", SchemaVersion: "1", NormalizationProfile: "test", NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "1"}
	require.NoError(t, store.PutArtifact(ctx, artifact, nil))
	got, _, err := store.GetArtifact(ctx, artifact.ContentHash)
	require.NoError(t, err)
	assert.Equal(t, "de", got.Language)
	_, _, err = store.GetArtifact(ctx, "missing")
	require.ErrorIs(t, err, ErrNotFound)
	corpus, err := store.PutCorpus(ctx, owner.ID, source.ID, artifact.ContentHash)
	require.NoError(t, err)
	_, err = store.GetCorpus(ctx, owner.ID, "00000000-0000-0000-0000-000000000000")
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, store.ReplaceSelectedSentences(ctx, owner.ID, corpus.ID, "de", "haus", "NOUN", []domain.ExampleSentence{
		{SentenceKey: "one", Text: "Das Haus.", SourceLocation: []byte(`{}`), SelectionRank: 1, SelectionScore: 2, SelectionReasons: []byte(`[]`), Chosen: true},
	}))
	_, err = store.PutExampleSentence(ctx, owner.ID, corpus.ID, "two", "Ein Haus.", []byte(`{}`))
	require.NoError(t, err)
	selected, err := store.ListSelectedSentences(ctx, owner.ID, corpus.ID, "de", "haus", "NOUN")
	require.NoError(t, err)
	require.Len(t, selected, 1)
	example := selected[0]
	_, err = store.PutCuratedSentence(ctx, owner.ID, example.ID, "de", "haus", "NOUN", "note")
	require.NoError(t, err)

	_, err = store.ListReviewSentences(ctx, owner.ID, "de", "haus", "NOUN")
	require.NoError(t, err)
	_, err = store.ListReviewSentencesForBook(ctx, owner.ID, source.ID, "de", "haus", "NOUN")
	require.NoError(t, err)

	now := time.Now()
	history := domain.ProcessingHistory{OwnerID: owner.ID, Operation: "curate", Status: "completed", Details: []byte(`{}`), CompletedAt: &now}
	curated, err := store.CurateReviewSentence(ctx, owner.ID, example.ID, "de", "haus", "NOUN", "Ein großes Haus.", "better", history)
	require.NoError(t, err)
	assert.Equal(t, example.ID, curated.ExampleSentenceID)
	_, err = store.CurateReviewSentence(ctx, owner.ID, "00000000-0000-0000-0000-000000000000", "de", "haus", "NOUN", "", "", history)
	require.ErrorIs(t, err, ErrNotFound)

	found, ok, err := store.FindSourceMaterialForAcquisition(ctx, owner.ID, "cur", "cur-hash")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, source.ID, found.ID)
	_, ok, err = store.FindSourceMaterialForAcquisition(ctx, owner.ID, "other", "other-hash")
	require.NoError(t, err)
	assert.False(t, ok)
	_, err = store.GetSourceMaterial(ctx, owner.ID, "00000000-0000-0000-0000-000000000000")
	require.ErrorIs(t, err, ErrNotFound)

	saved, err := store.PutProcessingHistory(ctx, domain.ProcessingHistory{OwnerID: owner.ID, CorpusID: corpus.ID, Operation: "analyze", Status: "completed", Details: []byte(`{}`), CompletedAt: &now})
	require.NoError(t, err)
	assert.NotEmpty(t, saved.ID)
}

// TestAreaMethodsReturnStoreErrors makes every call fail at the database, so
// each method's error return is exercised.
func TestAreaMethodsReturnStoreErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := Open(ctx, integrationDatabase(t, ctx))
	require.NoError(t, err)
	require.NoError(t, store.Close())
	now := time.Now()
	const id = "00000000-0000-0000-0000-000000000000"
	history := domain.ProcessingHistory{OwnerID: id, CorpusID: id, Operation: "o", Status: "s", Details: []byte(`{}`), CompletedAt: &now}
	example := []domain.ExampleSentence{{SentenceKey: "k", Text: "t", SourceLocation: []byte(`{}`), SelectionRank: 1, SelectionReasons: []byte(`[]`)}}

	errs := map[string]error{}
	_, err = store.CreateUser(ctx, "u")
	errs["CreateUser"] = err
	_, err = store.CreateUserWithPassword(ctx, "u", "h")
	errs["CreateUserWithPassword"] = err
	_, err = store.HasUsers(ctx)
	errs["HasUsers"] = err
	_, _, err = store.CreateFirstUserAndSession(ctx, "u", "h", "t", now)
	errs["CreateFirstUserAndSession"] = err
	_, _, err = store.GetUserByUsername(ctx, "u")
	errs["GetUserByUsername"] = err
	_, err = store.GetUserByID(ctx, id)
	errs["GetUserByID"] = err
	errs["SetUserPassword"] = store.SetUserPassword(ctx, id, "h")
	errs["CreateSession"] = store.CreateSession(ctx, id, "t", now)
	_, _, err = store.GetSession(ctx, "t")
	errs["GetSession"] = err
	errs["DeleteSession"] = store.DeleteSession(ctx, "t")
	errs["DeleteUserSessions"] = store.DeleteUserSessions(ctx, id)
	_, err = store.PutSupportedLanguage(ctx, "de", "German")
	errs["PutSupportedLanguage"] = err
	errs["SyncSupportedLanguages named"] = store.SyncSupportedLanguages(ctx, []domain.SupportedLanguage{{Language: "de", DisplayName: "German"}})
	errs["SyncSupportedLanguages unnamed"] = store.SyncSupportedLanguages(ctx, []domain.SupportedLanguage{{Language: "de"}})
	_, err = store.ListSupportedLanguages(ctx)
	errs["ListSupportedLanguages"] = err
	_, err = store.GetStoredActiveStudyLanguage(ctx, id)
	errs["GetStoredActiveStudyLanguage"] = err
	errs["SetActiveStudyLanguage"] = store.SetActiveStudyLanguage(ctx, id, "de")
	_, err = store.MostRecentlyActivatedStudyLanguage(ctx, id)
	errs["MostRecentlyActivatedStudyLanguage"] = err
	_, err = store.ListStudyProgressLanguages(ctx, id)
	errs["ListStudyProgressLanguages"] = err
	_, err = store.OnboardingEreaderStepSkipped(ctx, id)
	errs["OnboardingEreaderStepSkipped"] = err
	errs["SkipOnboardingEreaderStep"] = store.SkipOnboardingEreaderStep(ctx, id, now)
	_, err = store.ListAnalysisJobs(ctx, id)
	errs["ListAnalysisJobs"] = err
	errs["reconcileAnalysisJobFinalization"] = store.reconcileAnalysisJobFinalization(ctx, id, []domain.AnalysisJob{{ID: 1, Stage: domain.BookPreparationStageFinalize, Lifecycle: domain.JobLifecycleRunning}})
	_, err = store.PutSourceMaterial(ctx, domain.SourceMaterial{OwnerID: id})
	errs["PutSourceMaterial"] = err
	_, err = store.GetSourceMaterial(ctx, id, id)
	errs["GetSourceMaterial"] = err
	_, _, err = store.FindSourceMaterialForAcquisition(ctx, id, "s", "h")
	errs["FindSourceMaterialForAcquisition"] = err
	_, _, err = store.FindAcquiredSourceForBook(ctx, id, id)
	errs["FindAcquiredSourceForBook"] = err
	errs["FillContentRevisionDocumentDigest"] = store.FillContentRevisionDocumentDigest(ctx, id, id, "d", domain.DocumentDigestOriginCatalogFile)
	_, err = store.ListSourceMaterials(ctx, id)
	errs["ListSourceMaterials"] = err
	errs["PutArtifact"] = store.PutArtifact(ctx, domain.NormalizedArtifact{ContentHash: "h"}, []domain.SharedLemma{{CanonicalLemma: "l"}})
	_, _, err = store.GetArtifact(ctx, "h")
	errs["GetArtifact"] = err
	_, err = store.PutCorpus(ctx, id, id, "h")
	errs["PutCorpus"] = err
	_, err = store.GetCorpus(ctx, id, id)
	errs["GetCorpus"] = err
	_, err = store.PutExampleSentence(ctx, id, id, "k", "t", []byte(`{}`))
	errs["PutExampleSentence"] = err
	errs["ReplaceSelectedSentences"] = store.ReplaceSelectedSentences(ctx, id, id, "de", "l", "NOUN", example)
	_, err = store.ListSelectedSentences(ctx, id, id, "de", "l", "NOUN")
	errs["ListSelectedSentences"] = err
	_, err = store.PutCuratedSentence(ctx, id, id, "de", "l", "NOUN", "n")
	errs["PutCuratedSentence"] = err
	_, err = store.ListReviewSentences(ctx, id, "de", "l", "NOUN")
	errs["ListReviewSentences"] = err
	_, err = store.ListReviewSentencesForBook(ctx, id, id, "de", "l", "NOUN")
	errs["ListReviewSentencesForBook"] = err
	_, err = store.CurateReviewSentence(ctx, id, id, "de", "l", "NOUN", "e", "n", history)
	errs["CurateReviewSentence"] = err
	_, err = store.PutProcessingHistory(ctx, history)
	errs["PutProcessingHistory"] = err
	for name, got := range errs {
		assert.Error(t, got, name)
	}
}
