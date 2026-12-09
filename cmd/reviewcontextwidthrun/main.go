// Command reviewcontextwidthrun measures how wide the English target highlights
// are in German Review-context preparation on real model output (issue #3595).
// It runs the production study.ReviewContextWorker once per Mature German word,
// in Review-context preparation order, and writes a JSON report.
//
// It is a prototype and never merges. Three guards keep it harmless:
//
//   - It reads MOUSEION_EVIDENCE_DATABASE_URL only, never MOUSEION_DATABASE_URL,
//     so it is pointed at a restored copy, not the live database.
//   - Its store records nothing: the two writes the worker makes are captured in
//     memory and reported.
//   - The provider payload is the one Study already sends: the unchanged
//     learned-meaning agreement contract compiled into the binary, through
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

// rawAnswer is one provider answer before normalization, so a highlight the
// validator discarded is still counted.
type rawAnswer struct {
	Reason              string   `json:"reason"`
	Gloss               string   `json:"gloss"`
	SentenceTranslation string   `json:"sentence_translation"`
	Targets             []string `json:"sentence_translation_targets"`
}

// wordResult is one word's outcome.
type wordResult struct {
	Item           domain.StudyItem
	ProgressID     string
	LearnedMeaning string
	Outcome        string
	Called         bool
	Calls          int64
	Exhausted      bool
	Records        []domain.ReviewContextRecord
	Answers        []rawAnswer
	Failure        string
}

// skippedWord is a word the preparation filter removed before the walk.
type skippedWord struct {
	Item               domain.StudyItem
	ProgressID, Reason string
}

func run(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("reviewcontextwidthrun", flag.ContinueOnError)
	language := flags.String("language", "de", "study language")
	count := flags.Int("n", 50, "number of words that reach the provider, in Review-context preparation order")
	maxWalk := flags.Int("max-walk", 400, "stop after trying this many words")
	reportPath := flags.String("out", "", "JSON results path (required unless -dry)")
	dry := flags.Bool("dry", false, "list the words; send nothing")
	owner := flags.String("owner", "", "learner ID; defaults to the only learner with Books in the language")
	lemmas := flags.String("lemmas", "", "comma-separated lemma:UPOS list to run instead of preparation order, in or out of study")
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
	var words []domain.StudyProgress
	var skipped []skippedWord
	if *lemmas != "" {
		words, skipped, err = namedWords(ctx, store, learner, *language, *lemmas)
	} else {
		words, skipped, err = preparationWords(ctx, store, learner, *language)
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "owner %s: %d words in order, %d skipped before the walk\n", learner, len(words), len(skipped))
	if *dry {
		for i, word := range words {
			_, _ = fmt.Fprintf(out, "%3d %s (%s) %s\n", i+1, word.CanonicalLemma, word.UPOS, word.ID)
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

	started := time.Now()
	var results []wordResult
	reached := 0
	for i, word := range words {
		if reached == *count || i >= *maxWalk {
			break
		}
		result, err := runWord(ctx, store, service, transport, learner, word)
		if err != nil {
			return err
		}
		if result.Called {
			reached++
		}
		results = append(results, result)
		_, _ = fmt.Fprintf(out, "%s (%s): %s (%d calls, %d records)\n", word.CanonicalLemma, word.UPOS, result.Outcome, result.Calls, len(result.Records))
	}
	providerVersion := agreementProviderVersion(cfg, codec)
	report := struct {
		Owner, Language, Date, Model, Reasoning, ProviderVersion, PromptContract string
		Calls, MaxRequest                                                        int64
		Walked, Reached                                                          int
		Skipped                                                                  []skippedWord
		Results                                                                  []wordResult
	}{
		Owner: learner, Language: *language, Date: started.UTC().Format("2006-01-02"),
		Model: cfg.Model, Reasoning: cfg.ReasoningEffort,
		ProviderVersion: providerVersion, PromptContract: codec.LearnedMeaningAgreementPromptContract(),
		Calls: transport.calls.Load(), MaxRequest: transport.maxRequest.Load(),
		Walked: len(results), Reached: reached, Skipped: skipped, Results: results,
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*reportPath, encoded, 0o600)
}

// agreementProviderVersion composes the version string of the agreement call
// the way provider assessment records it: the configured model, the agreement
// prompt contract and the reasoning effort when the deployment sends one.
func agreementProviderVersion(cfg enrichment.LLMConfig, codec *enrichment.TranslationCodec) string {
	version := cfg.Model + "/" + codec.LearnedMeaningAgreementPromptContract()
	if cfg.SupportsReasoningEffort {
		version += "-reasoning-" + cfg.ReasoningEffort
	}
	return version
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

// preparationWords is Review-context preparation order: every word in study,
// oldest introduction first, without a ready context and without a scan that
// still exhausts its Corpus. Skipped words are reported with their reason.
func preparationWords(ctx context.Context, store *persistence.PostgresStore, owner, language string) ([]domain.StudyProgress, []skippedWord, error) {
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	contexts, err := store.ListStudyReviewContexts(ctx, owner, language, "")
	if err != nil {
		return nil, nil, err
	}
	scans, err := store.ListStudyReviewContextScans(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	corpusChangedAt, err := store.StudyCorpusChangedAt(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	ready := map[string]bool{}
	for _, item := range contexts {
		if item.Ready() {
			ready[item.ProgressID] = true
		}
	}
	exhausted := map[string]bool{}
	for _, scan := range scans {
		if scan.Exhausts(corpusChangedAt) {
			exhausted[scan.ProgressID] = true
		}
	}
	var walked []domain.StudyProgress
	var skipped []skippedWord
	for _, item := range progress {
		var reason string
		switch {
		case !domain.StudyReviewRotates(item):
			reason = "not a rotating Mature word"
		case item.Held:
			reason = "held"
		case ready[item.ID]:
			reason = "already has a ready context"
		case exhausted[item.ID]:
			reason = "Corpus scan still exhausts it"
		}
		if reason != "" {
			skipped = append(skipped, skippedWord{Item: item.StudyItem, ProgressID: item.ID, Reason: reason})
			continue
		}
		walked = append(walked, item)
	}
	return walked, skipped, nil
}

// namedWords finds each named lemma:UPOS among the learner's words in study, in
// the given order, so an earlier run's problem words can be checked again. A
// stream word not in study is reported instead: it has no learned meaning, so no
// agreement can be sent for it.
func namedWords(ctx context.Context, store *persistence.PostgresStore, owner, language, list string) ([]domain.StudyProgress, []skippedWord, error) {
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	stream, err := store.GetStudyStream(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	var words []domain.StudyProgress
	var skipped []skippedWord
	for _, name := range strings.Split(list, ",") {
		lemma, upos, _ := strings.Cut(strings.TrimSpace(name), ":")
		var found *domain.StudyProgress
		for i := range progress {
			if progress[i].CanonicalLemma == lemma && progress[i].UPOS == upos && !progress[i].IsIdiom() {
				found = &progress[i]
				break
			}
		}
		if found != nil {
			words = append(words, *found)
			continue
		}
		inStream := false
		for _, c := range stream.Ordered(nil) {
			if c.CanonicalLemma == lemma && c.UPOS == upos && !c.IsIdiom() {
				skipped = append(skipped, skippedWord{Item: c.StudyItem, Reason: "not in study (no learned meaning)"})
				inStream = true
				break
			}
		}
		if !inStream {
			return nil, nil, fmt.Errorf("%s is not in the %s stream", name, language)
		}
	}
	return words, skipped, nil
}

func runWord(ctx context.Context, store *persistence.PostgresStore, enricher study.ReviewContextEnricher, transport *countingTransport, owner string, word domain.StudyProgress) (wordResult, error) {
	result := wordResult{Item: word.StudyItem, ProgressID: word.ID, LearnedMeaning: word.LearnedMeaning}
	recording := &recordingStore{PostgresStore: store}
	transport.reset()
	before := transport.calls.Load()
	worker := &study.ReviewContextWorker{
		Store: recording, Enricher: enricher,
		MaySend: func(string) error { return nil },
	}
	err := worker.Work(ctx, &river.Job[study.PrepareReviewContextArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   study.PrepareReviewContextArgs{OwnerID: owner, ProgressID: word.ID},
	})
	result.Calls = transport.calls.Load() - before
	result.Called = result.Calls > 0
	result.Records = recording.records
	result.Exhausted = recording.exhausted
	result.Answers = transport.answers()
	var snooze *river.JobSnoozeError
	switch {
	case errors.As(err, &snooze):
		result.Outcome = "waiting (worker snoozed)"
	case err != nil:
		result.Outcome, result.Failure = "provider or store failure", err.Error()
	case recording.ready():
		result.Outcome = "ready"
	case len(recording.records) > 0:
		result.Outcome = "assessed (no occurrence agreed)"
	case recording.exhausted:
		result.Outcome = "exhausted (no candidate left)"
	default:
		result.Outcome = "no outcome recorded"
	}
	return result, nil
}

// recordingStore reads the restored database and records what the worker
// would have written. None of its writes reach the database.
type recordingStore struct {
	*persistence.PostgresStore
	records   []domain.ReviewContextRecord
	exhausted bool
}

func (s *recordingStore) RecordStudyReviewContext(_ context.Context, _ string, record domain.ReviewContextRecord) error {
	s.records = append(s.records, record)
	return nil
}

func (s *recordingStore) RecordStudyReviewContextExhausted(context.Context, string, string, time.Time) error {
	s.exhausted = true
	return nil
}

// ready reports whether the word stored an agreeing context.
func (s *recordingStore) ready() bool {
	for _, record := range s.records {
		if record.Agreement == domain.LearnedMeaningAgrees {
			return true
		}
	}
	return false
}

// countingTransport counts provider requests, measures request bodies and
// keeps every answer's raw fields. It keeps no request, header or key.
type countingTransport struct {
	base       http.RoundTripper
	calls      atomic.Int64
	maxRequest atomic.Int64
	kept       []rawAnswer
}

func (t *countingTransport) reset() { t.kept = nil }

func (t *countingTransport) answers() []rawAnswer {
	return append([]rawAnswer(nil), t.kept...)
}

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
		var answer rawAnswer
		if json.Unmarshal([]byte(completion.Choices[0].Message.Content), &answer) == nil {
			t.kept = append(t.kept, answer)
		}
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	return response, nil
}
