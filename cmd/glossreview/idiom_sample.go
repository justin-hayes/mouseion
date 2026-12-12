package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
)

// idiomSampleSize is the reviewed sample size from ADR 0114. A shorter sample
// cannot pass the rollout gate.
const idiomSampleSize = 30

// idiomSampleOptions is the Book, language and seed one sample draws from.
type idiomSampleOptions struct {
	Requested bool
	BookID    string
	Language  string
	Seed      string
}

// idiomSampleResult is one sampled headword and what Study's confirmation
// operation returned for it.
type idiomSampleResult struct {
	Headword     string
	Confirmation study.IdiomConfirmation
	Err          error
	Outcome      study.IdiomConfirmationOutcome
}

// idiomSampleReport pins what the sample drew and how it was chosen, so a rerun
// with the same Book and seed sends the same headwords in the same order.
type idiomSampleReport struct {
	Requested bool
	BookID    string
	Language  string
	Seed      string
	Limit     int
	// Found is the number of distinct Idiom headwords in the Book's candidate
	// counts at the reviewed index version.
	Found int
	// Cards are the confirmed items, at most Limit. Unconfirmed are the items
	// sent before Limit was reached that Study did not confirm.
	Cards       []idiomSampleResult
	Unconfirmed []idiomSampleResult
}

// Sent is the number of items actually sent to the provider. Study-side
// outcomes, such as an Idiom with no usable sentence or one awaiting its
// Book's reading position, never reach it and are not counted, though they stay
// listed under "Not confirmed".
func (r idiomSampleReport) Sent() int {
	sent := len(r.Cards)
	for _, result := range r.Unconfirmed {
		if result.Outcome != study.IdiomNoDictionaryEntry &&
			result.Outcome != study.IdiomNoUsableSentence &&
			result.Outcome != study.IdiomAwaitingRead {
			sent++
		}
	}
	return sent
}

// idiomSampleConfirmer asks Study's own operation to confirm one headword.
type idiomSampleConfirmer func(ctx context.Context, headword string) (study.IdiomConfirmation, error)

// runIdiomSample asks for each ordered headword until idiomSampleSize are
// confirmed or the headwords run out. It stops when ctx is cancelled, so an
// interrupted run does not list the unsent items as provider errors; the caller
// then writes no report. A Study outcome, including a provider failure, is
// listed as unconfirmed; an error with no outcome is an infrastructure fault,
// which aborts the sample so the report never mistakes it for a result.
func runIdiomSample(ctx context.Context, ordered []string, confirm idiomSampleConfirmer, options idiomSampleOptions) (idiomSampleReport, error) {
	report := idiomSampleReport{
		Requested: options.Requested,
		BookID:    options.BookID,
		Language:  options.Language,
		Seed:      options.Seed,
		Limit:     idiomSampleSize,
		Found:     len(ordered),
	}
	for _, headword := range ordered {
		if len(report.Cards) >= report.Limit || ctx.Err() != nil {
			break
		}
		confirmation, err := confirm(ctx, headword)
		if err != nil && confirmation.Outcome == "" {
			return idiomSampleReport{}, err
		}
		result := idiomSampleResult{Headword: headword, Confirmation: confirmation, Err: err, Outcome: confirmation.Outcome}
		if result.Outcome == study.IdiomConfirmed && err == nil {
			report.Cards = append(report.Cards, result)
			continue
		}
		report.Unconfirmed = append(report.Unconfirmed, result)
	}
	return report, nil //nolint:nilerr // a provider failure carries an outcome and is listed as unconfirmed, not returned.
}

// orderIdiomSample orders distinct Idiom headwords deterministically for a Book
// and seed. Ordering is by SHA-256 over the Book, seed and headword, so it does
// not depend on database row order or the Go random implementation. A repeated
// headword is one item.
func orderIdiomSample(headwords []string, bookID, seed string) []string {
	unique := make([]string, 0, len(headwords))
	seen := make(map[string]struct{}, len(headwords))
	for _, headword := range headwords {
		headword = strings.TrimSpace(headword)
		if headword == "" {
			continue
		}
		if _, duplicate := seen[headword]; duplicate {
			continue
		}
		seen[headword] = struct{}{}
		unique = append(unique, headword)
	}
	slices.SortFunc(unique, func(left, right string) int {
		leftKey, rightKey := idiomSampleHash(bookID, seed, left), idiomSampleHash(bookID, seed, right)
		if leftKey != rightKey {
			return strings.Compare(leftKey, rightKey)
		}
		return strings.Compare(left, right)
	})
	return unique
}

func idiomSampleHash(bookID, seed, headword string) string {
	sum := sha256.Sum256([]byte(bookID + "\x00" + seed + "\x00" + headword))
	return hex.EncodeToString(sum[:])
}

// idiomSampleSource is one opened Book sample. It is an interface so the
// command tests never need PostgreSQL or a dictionary index.
type idiomSampleSource interface {
	Sample(ctx context.Context, options idiomSampleOptions) (idiomSampleReport, error)
	Close() error
}

type idiomSampleSourceOpener func(ctx context.Context, databaseURL string, environment reviewEnvironment, index *dictionary.Index) (idiomSampleSource, error)

// databaseIdiomSampleSource is the installation database, dictionary index and
// provider one sample reads. None of them is written, and the caller owns the
// index it passes.
type databaseIdiomSampleSource struct {
	store        *persistence.PostgresStore
	index        *dictionary.Index
	indexVersion string
	enricher     study.IdiomCardEnricher
}

func (s *databaseIdiomSampleSource) Close() error {
	return s.store.Close()
}

// Sample runs every read in one read-only transaction that is always rolled
// back. The provider calls Study's confirmation operation makes are reads of
// nothing: they record no material, progress or report.
func (s *databaseIdiomSampleSource) Sample(ctx context.Context, options idiomSampleOptions) (idiomSampleReport, error) {
	var report idiomSampleReport
	err := s.store.ReadIdiomReviewSample(ctx, func(store *persistence.PostgresStore) error {
		var sampleErr error
		report, sampleErr = s.sample(ctx, store, options)
		return sampleErr
	})
	return report, err
}

func (s *databaseIdiomSampleSource) sample(ctx context.Context, store *persistence.PostgresStore, options idiomSampleOptions) (idiomSampleReport, error) {
	owner, err := idiomSampleOwner(ctx, store, options.BookID)
	if err != nil {
		return idiomSampleReport{}, err
	}
	candidates, err := store.ListBookIdiomCandidateHeadwords(ctx, owner, options.BookID, options.Language, s.indexVersion)
	if err != nil {
		return idiomSampleReport{}, err
	}
	switch {
	case !candidates.HasCurrentAnalysis:
		return idiomSampleReport{}, fmt.Errorf("glossreview: Book %s has no current analysis in %s; the sample reads only a Book in Reading that is analyzed", codeSpan(options.BookID), codeSpan(options.Language))
	case !candidates.Ready:
		return idiomSampleReport{}, fmt.Errorf("glossreview: Book %s's Idiom candidate counts are not ready at the current idiom index version %s; wait for the rebuild, then rerun", codeSpan(options.BookID), codeSpan(s.indexVersion))
	}
	confirmer := &study.IdiomConfirmer{
		Store:    store,
		Enricher: s.enricher,
		Idioms: &study.IdiomAvoidance{
			Index:        s.index,
			IndexVersion: s.indexVersion,
		},
	}
	ordered := orderIdiomSample(candidates.Headwords, options.BookID, options.Seed)
	return runIdiomSample(ctx, ordered, func(ctx context.Context, headword string) (study.IdiomConfirmation, error) {
		return confirmer.Confirm(ctx, owner, options.Language, headword, options.BookID)
	}, options)
}

// idiomSampleOwner resolves the Book's owner, since -book supplies only the
// Book ID and the confirmation operation is owner-scoped.
func idiomSampleOwner(ctx context.Context, store *persistence.PostgresStore, bookID string) (string, error) {
	books, err := store.ListBooksInReading(ctx)
	if err != nil {
		return "", err
	}
	for _, book := range books {
		if book.ID == bookID {
			return book.OwnerID, nil
		}
	}
	return "", fmt.Errorf("glossreview: Book %s is not in Reading", codeSpan(bookID))
}

// openIdiomSampleSource opens the installation database for a Book sample. The
// caller's open dictionary index is used for matching and its version, so the
// sample reads the same idiom evidence the report pins.
func openIdiomSampleSource(ctx context.Context, databaseURL string, environment reviewEnvironment, index *dictionary.Index) (idiomSampleSource, error) { //nolint:iface // idiomSampleSource is a test seam: the command's tests swap in a no-source opener, so the opener and this function must return the interface.
	databaseURL = strings.TrimSpace(databaseURL)
	if databaseURL == "" {
		return nil, errors.New("glossreview: MOUSEION_DATABASE_URL is required when -book is set")
	}
	if index == nil {
		return nil, errors.New("glossreview: the idiom sample needs the opened dictionary index")
	}
	if environment.ProviderClient == nil {
		return nil, errors.New("glossreview: the idiom sample needs the configured provider client")
	}
	digest, err := index.IdiomDigest(ctx)
	if err != nil {
		return nil, fmt.Errorf("glossreview: fingerprint idiom entries: %w", err)
	}
	functionWordsVersion, err := index.IdiomFunctionWordsVersion(ctx)
	if err != nil {
		return nil, fmt.Errorf("glossreview: read idiom function-word version: %w", err)
	}
	store, err := persistence.Open(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	provider, err := enrichment.NewLLMProvider(environment.Provider.ProviderName, environment.Provider.ProviderVersion, environment.ProviderClient)
	if err != nil {
		return nil, errors.Join(err, store.Close())
	}
	return &databaseIdiomSampleSource{
		store:        store,
		index:        index,
		indexVersion: persistence.IdiomIndexVersion(index.Version(), functionWordsVersion, digest),
		enricher:     enrichment.NewService(enrichment.Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 1}, provider),
	}, nil
}
