package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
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

// Sent is the number of items sent to the provider.
func (r idiomSampleReport) Sent() int { return len(r.Cards) + len(r.Unconfirmed) }

// idiomSampleConfirmer asks Study's own operation to confirm one headword.
type idiomSampleConfirmer func(ctx context.Context, headword string) (study.IdiomConfirmation, error)

// runIdiomSample asks for each ordered headword until idiomSampleSize are
// confirmed or the headwords run out. It stops when ctx is cancelled, so an
// interrupted run does not list the unsent items as provider errors; the caller
// then writes no report.
func runIdiomSample(ctx context.Context, ordered []string, confirm idiomSampleConfirmer, options idiomSampleOptions) idiomSampleReport {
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
		result := idiomSampleResult{Headword: headword, Confirmation: confirmation, Err: err, Outcome: confirmation.Outcome}
		if result.Outcome == "" && err != nil {
			result.Outcome = study.IdiomProviderError
		}
		if result.Outcome == study.IdiomConfirmed && err == nil {
			report.Cards = append(report.Cards, result)
			continue
		}
		report.Unconfirmed = append(report.Unconfirmed, result)
	}
	return report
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

type idiomSampleSourceOpener func(context.Context, reviewEnvironment) (idiomSampleSource, error)

// databaseIdiomSampleSource is the installation database, dictionary index and
// provider one sample reads. None of them is written.
type databaseIdiomSampleSource struct {
	store        *persistence.PostgresStore
	index        *dictionary.Index
	indexVersion string
	enricher     study.IdiomCardEnricher
}

func (s *databaseIdiomSampleSource) Close() error {
	return errors.Join(s.store.Close(), s.index.Close())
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
		return idiomSampleReport{}, fmt.Errorf("glossreview: Book %s has no current analysis in %s; the sample reads only a Book in My Books that is analyzed", codeSpan(options.BookID), codeSpan(options.Language))
	case !candidates.Ready:
		return idiomSampleReport{}, fmt.Errorf("glossreview: Book %s's Idiom candidate counts are not ready at the current idiom index version %s; wait for the rebuild, then rerun", codeSpan(options.BookID), codeSpan(s.indexVersion))
	}
	confirmer := &study.IdiomConfirmer{
		Store:    store,
		Enricher: s.enricher,
		Idioms: &study.IdiomAvoidance{
			Index:        s.index,
			Parameters:   idiom.DefaultParameters(),
			IndexVersion: s.indexVersion,
		},
	}
	ordered := orderIdiomSample(candidates.Headwords, options.BookID, options.Seed)
	return runIdiomSample(ctx, ordered, func(ctx context.Context, headword string) (study.IdiomConfirmation, error) {
		return confirmer.Confirm(ctx, owner, options.Language, headword, options.BookID)
	}, options), nil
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
	return "", fmt.Errorf("glossreview: Book %s is not in My Books", codeSpan(bookID))
}

// openIdiomSampleSource opens the installation database and dictionary index
// only when a sample was requested. An index without the idiom lookup tables
// can match no Idiom, so it is refused rather than reported as an empty sample.
func openIdiomSampleSource(ctx context.Context, environment reviewEnvironment) (idiomSampleSource, error) {
	databaseURL := strings.TrimSpace(os.Getenv("MOUSEION_DATABASE_URL"))
	if databaseURL == "" {
		return nil, errors.New("glossreview: MOUSEION_DATABASE_URL is required when -book is set")
	}
	indexPath := strings.TrimSpace(os.Getenv("MOUSEION_DICTIONARY_INDEX"))
	if indexPath == "" {
		return nil, errors.New("glossreview: MOUSEION_DICTIONARY_INDEX is required when -book is set")
	}
	if environment.ProviderClient == nil {
		return nil, errors.New("glossreview: the idiom sample needs the configured provider client")
	}
	index, err := dictionary.OpenIndex(ctx, indexPath)
	if err != nil {
		return nil, fmt.Errorf("glossreview: open dictionary index %s: %w", indexPath, err)
	}
	if !index.HasIdiomEntries() {
		return nil, errors.Join(fmt.Errorf("glossreview: dictionary index %s has no idiom lookup tables; rebuild it with the current derivation", indexPath), index.Close())
	}
	digest, err := index.IdiomDigest(ctx)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("glossreview: fingerprint idiom entries: %w", err), index.Close())
	}
	store, err := persistence.Open(ctx, databaseURL)
	if err != nil {
		return nil, errors.Join(err, index.Close())
	}
	provider, err := enrichment.NewLLMProvider(environment.Provider.ProviderName, environment.Provider.ProviderVersion, environment.ProviderClient)
	if err != nil {
		return nil, errors.Join(err, index.Close(), store.Close())
	}
	return &databaseIdiomSampleSource{
		store:        store,
		index:        index,
		indexVersion: persistence.IdiomIndexVersion(index.Version(), digest),
		enricher:     enrichment.NewService(enrichment.Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 1}, provider),
	}, nil
}
