// Command highlightwidthrun measures how wide the English target highlights are
// in German Study material on real model output (issues #2800 and #3583). It runs the
// production Study material worker once per word, in Study's new-word order,
// and writes a Markdown report.
//
// It is a prototype and never merges. Three guards keep it harmless:
//
//   - It reads MOUSEION_EVIDENCE_DATABASE_URL only, never MOUSEION_DATABASE_URL,
//     so it is pointed at a restored copy, not the live database.
//   - Its store records nothing: every write the worker makes is captured in
//     memory and reported.
//   - The provider payload is the one Study already sends: the unchanged
//     contextual-Gloss contract compiled into the binary, through
//     enrichment.Service.
//
// MOUSEION_LLM_* is read at run time. The API key is never printed or written,
// and no request body or header is kept.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}

const maxResponseBytes = 4 << 20

// wordResult is one word's outcome.
type wordResult struct {
	Item      domain.StudyItem
	Outcome   string
	Called    bool
	Candidate enrichment.Candidate
	Meaning   enrichment.ContextualMeaning
	// RawTargets and RawTranslation are the provider's answer before
	// normalization, so a highlight the validator discarded is still counted.
	RawTargets     []string
	RawTranslation string
	Failure        string
	Calls          int64
}

func run(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("highlightwidthrun", flag.ContinueOnError)
	language := flags.String("language", "de", "study language")
	count := flags.Int("n", 50, "number of words that reach the provider, in Study's new-word order")
	maxWalk := flags.Int("max-walk", 120, "stop after trying this many words")
	reportPath := flags.String("out", "", "JSON results path (required unless -dry)")
	dry := flags.Bool("dry", false, "list the words; send nothing")
	owner := flags.String("owner", "", "learner ID; defaults to the only learner with Books in the language")
	lemmas := flags.String("lemmas", "", "comma-separated lemma:UPOS list to run instead of the new-word order, in or out of study")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !*dry && *reportPath == "" {
		return errors.New("-out is required unless -dry")
	}
	databaseURL := strings.TrimSpace(os.Getenv("MOUSEION_EVIDENCE_DATABASE_URL"))
	if databaseURL == "" {
		return errors.New("MOUSEION_EVIDENCE_DATABASE_URL must name a restored copy of the database")
	}
	store, err := persistence.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	learner, err := resolveOwner(ctx, store, *owner, *language)
	if err != nil {
		return err
	}
	var words []domain.StudyItem
	if *lemmas != "" {
		words, err = namedWords(ctx, store, learner, *language, *lemmas)
	} else {
		words, err = newWords(ctx, store, learner, *language, *maxWalk)
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "owner %s: %d words in order\n", learner, len(words))
	if *dry {
		for i, word := range words {
			_, _ = fmt.Fprintf(out, "%3d %s (%s)\n", i+1, word.CanonicalLemma, word.UPOS)
		}
		return nil
	}

	cfg, err := enrichment.LLMConfigFromEnv()
	if err != nil {
		return err
	}
	if !cfg.Enabled {
		return errors.New("the provider is not enabled (MOUSEION_LLM_ENABLED)")
	}
	codec, err := enrichment.NewTranslationCodec(cfg)
	if err != nil {
		return err
	}
	transport := &countingTransport{base: http.DefaultTransport}
	provider, err := enrichment.NewConfiguredLLMProvider(cfg, &http.Client{Transport: transport, Timeout: cfg.Timeout})
	if err != nil {
		return err
	}
	service := enrichment.NewService(enrichment.Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 3}, provider)
	capture := &captureEnricher{Service: service}

	started := time.Now()
	var results []wordResult
	reached := 0
	for _, word := range words {
		if reached == *count {
			break
		}
		result, err := runWord(ctx, store, capture, transport, learner, word)
		if err != nil {
			return err
		}
		if result.Called {
			reached++
		}
		results = append(results, result)
		_, _ = fmt.Fprintf(out, "%s (%s): %s\n", word.CanonicalLemma, word.UPOS, result.Outcome)
	}
	report := struct {
		Owner, Language, Date, Model, Reasoning, ProviderVersion string
		Calls, MaxRequest                                        int64
		Results                                                  []wordResult
	}{
		Owner: learner, Language: *language, Date: started.UTC().Format("2006-01-02"),
		Model: cfg.Model, Reasoning: cfg.ReasoningEffort, ProviderVersion: codec.ContextualGlossProviderVersion(),
		Calls: transport.calls.Load(), MaxRequest: transport.maxRequest.Load(), Results: results,
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*reportPath, encoded, 0o600)
}

func resolveOwner(ctx context.Context, store *persistence.PostgresStore, given, language string) (string, error) {
	if given != "" {
		return given, nil
	}
	rows, err := store.Pool().Query(ctx, `SELECT DISTINCT owner_id::text FROM books WHERE language_tag = $1`, language)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var owners []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		owners = append(owners, id)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(owners) != 1 {
		return "", fmt.Errorf("%d learners have %s Books; pass -owner", len(owners), language)
	}
	return owners[0], nil
}

// newWords is Study's new-word order as PlanPreparation derives it: the stream
// with its reading signals, without words in study, held or discarded, and
// without words below the frequency floor. Idioms are off in the deployment.
func newWords(ctx context.Context, store *persistence.PostgresStore, owner, language string, n int) ([]domain.StudyItem, error) {
	stream, err := store.GetStudyStream(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	reports, err := store.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, err
	}
	discards, err := store.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	ordered := domain.WithoutStudyProgress(stream.Ordered(nil), progress, domain.StudyUnofferedIdentities(reports, discards))
	table := store.StudyFrequencyTable(language)
	var words []domain.StudyItem
	for start := 0; start < len(ordered) && len(words) < n; start += 500 {
		end := min(start+500, len(ordered))
		batch := make([]domain.StudyItem, 0, end-start)
		for _, c := range ordered[start:end] {
			batch = append(batch, c.StudyItem)
		}
		forms, err := store.ListStudyFrequencyForms(ctx, owner, language, batch)
		if err != nil {
			return nil, err
		}
		for _, item := range batch {
			if len(words) == n {
				break
			}
			if item.IsIdiom() || domain.StudyFrequencyBelowFloor(item, forms[item], table) {
				continue
			}
			words = append(words, item)
		}
	}
	return words, nil
}

// namedWords finds each named lemma:UPOS in the stream, whether or not it is in
// study, so the earlier run's problem words can be checked again.
func namedWords(ctx context.Context, store *persistence.PostgresStore, owner, language, list string) ([]domain.StudyItem, error) {
	stream, err := store.GetStudyStream(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	var words []domain.StudyItem
	for _, name := range strings.Split(list, ",") {
		lemma, upos, _ := strings.Cut(strings.TrimSpace(name), ":")
		found := false
		for _, c := range stream.Ordered(nil) {
			if c.CanonicalLemma == lemma && c.UPOS == upos && !c.IsIdiom() {
				words, found = append(words, c.StudyItem), true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("%s is not in the %s stream", name, language)
		}
	}
	return words, nil
}

func runWord(ctx context.Context, store *persistence.PostgresStore, enricher *captureEnricher, transport *countingTransport, owner string, item domain.StudyItem) (wordResult, error) {
	result := wordResult{Item: item}
	recording := &recordingStore{PostgresStore: store, material: domain.StudyMaterial{
		ID: "evidence-run", OwnerID: owner, StudyItem: item, State: domain.StudyMaterialPending,
	}}
	enricher.reset()
	transport.reset()
	before := transport.calls.Load()
	worker := &study.MaterialWorker{Store: recording, Enricher: enricher}
	err := worker.Work(ctx, &river.Job[study.PrepareMaterialArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   study.PrepareMaterialArgs{OwnerID: owner, MaterialID: "evidence-run"},
	})
	result.Calls = transport.calls.Load() - before
	result.Called, result.Candidate, result.Meaning = enricher.called, enricher.candidate, enricher.meaning
	result.RawTargets, result.RawTranslation = transport.lastTargets()
	var snooze *river.JobSnoozeError
	switch {
	case errors.As(err, &snooze):
		result.Outcome = "waiting (worker snoozed)"
	case err != nil:
		result.Outcome, result.Failure = "provider or store failure", err.Error()
	case recording.ready != nil:
		result.Outcome = "ready"
	case recording.readingEvidence:
		result.Outcome = "waiting on Read text"
	case recording.omission != "":
		result.Outcome = "omission " + recording.omission
	default:
		result.Outcome = "no outcome recorded"
	}
	return result, nil
}

type captureEnricher struct {
	*enrichment.Service
	called    bool
	candidate enrichment.Candidate
	meaning   enrichment.ContextualMeaning
}

func (c *captureEnricher) reset() {
	c.called, c.candidate, c.meaning = false, enrichment.Candidate{}, enrichment.ContextualMeaning{}
}

func (c *captureEnricher) EnrichExternalContextual(ctx context.Context, candidate enrichment.Candidate) (enrichment.ContextualMeaning, error) {
	c.called, c.candidate = true, candidate
	meaning, err := c.Service.EnrichExternalContextual(ctx, candidate)
	c.meaning = meaning
	return meaning, err
}

// recordingStore reads the restored database and records what the worker
// would have written. None of its writes reach the database.
type recordingStore struct {
	*persistence.PostgresStore
	material        domain.StudyMaterial
	ready           *domain.StudyMaterialReadyContent
	omission        string
	readingEvidence bool
	mismatches      []domain.StudyOccurrenceRef
}

func (s *recordingStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return s.material, nil
}

func (s *recordingStore) RecordStudyMaterialReady(_ context.Context, _, _ string, content domain.StudyMaterialReadyContent) error {
	s.ready = &content
	return nil
}

func (s *recordingStore) RecordStudyMaterialUnpreparable(_ context.Context, _, _, reason string) error {
	s.omission = reason
	return nil
}

func (s *recordingStore) RecordStudyMaterialNoDictionaryEntry(_ context.Context, _, _, _ string) error {
	s.omission = domain.StudyOmissionNoDictionaryEntry
	return nil
}

func (s *recordingStore) SetStudyMaterialEvidence(context.Context, string, string, string) error {
	return nil
}

func (s *recordingStore) SetStudyMaterialReadingEvidence(context.Context, string, string, string) error {
	s.readingEvidence = true
	return nil
}

func (s *recordingStore) DeleteStudyRefresh(context.Context, string, string) error { return nil }

// RecordStudyLemmaMismatch keeps a lemma_mismatch rejection in memory, so the
// worker moves to the word's next sentence as Study would (#2723) and nothing
// reaches the database.
func (s *recordingStore) RecordStudyLemmaMismatch(_ context.Context, _ string, _ domain.StudyItem, occurrence domain.StudyOccurrenceRef) error {
	s.mismatches = append(s.mismatches, occurrence)
	return nil
}

func (s *recordingStore) ListStudyLemmaMismatches(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	return append([]domain.StudyOccurrenceRef(nil), s.mismatches...), nil
}

// countingTransport counts provider requests, measures request bodies and
// keeps the last answer's highlights. It keeps no request, header or key.
type countingTransport struct {
	base       http.RoundTripper
	calls      atomic.Int64
	maxRequest atomic.Int64
	targets    []string
	translated string
}

func (t *countingTransport) reset() { t.targets, t.translated = nil, "" }

func (t *countingTransport) lastTargets() ([]string, string) { return t.targets, t.translated }

func (t *countingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	t.calls.Add(1)
	if request.Body != nil {
		sent, err := io.ReadAll(request.Body)
		_ = request.Body.Close()
		if err != nil {
			return nil, err
		}
		if size := int64(len(sent)); size > t.maxRequest.Load() {
			t.maxRequest.Store(size)
		}
		request.Body = io.NopCloser(bytes.NewReader(sent))
	}
	response, err := t.base.RoundTrip(request)
	if err != nil {
		return response, err
	}
	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	_ = response.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(body, &completion) == nil && len(completion.Choices) > 0 {
		var answer struct {
			SentenceTranslation        string   `json:"sentence_translation"`
			SentenceTranslationTargets []string `json:"sentence_translation_targets"`
		}
		if json.Unmarshal([]byte(completion.Choices[0].Message.Content), &answer) == nil {
			t.targets, t.translated = answer.SentenceTranslationTargets, answer.SentenceTranslation
		}
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	return response, nil
}
