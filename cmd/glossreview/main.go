// Command glossreview runs a frozen contextual-Gloss or idiom-card review case
//
//	set through the real codec and the configured OpenAI-compatible provider. It
//
// writes a dated Markdown report under doc/reviews/ and never runs in CI.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
)

const usage = "usage: glossreview [-review gloss|idiom] [-language <code>] [-book <book-id>] [-seed <value>] [-out <report.md>] [-date YYYY-MM-DD]"

// glossReviewCases and idiomReviewCases are the versioned repository case sets.
// Embedding them keeps a review tied to the code that produced it and makes the
// command independent of the caller's working directory outside the repository.
//
//go:embed testdata/gloss_review_cases.json
var glossReviewCases []byte

//go:embed testdata/idiom_review_cases.json
var idiomReviewCases []byte

// reviewKind selects the frozen case set and provider contract one run uses.
type reviewKind string

const (
	reviewKindGloss reviewKind = "gloss"
	reviewKindIdiom reviewKind = "idiom"
)

// reviewCommandOptions is the parsed command line one review run uses.
type reviewCommandOptions struct {
	Kind     reviewKind
	Now      time.Time
	OutPath  string
	BookID   string
	Language string
	Seed     string
	// DictionaryIndexPath and DatabaseURL come from the deployment environment
	// (MOUSEION_DICTIONARY_INDEX, MOUSEION_DATABASE_URL). run reads them once so
	// the rest of the command never consults process-wide state.
	DictionaryIndexPath string
	DatabaseURL         string
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}

// reviewEnvironment is the configured provider and the metadata the report
// pins. Tests inject a real client whose HTTP transport is stubbed, so the
// command path never reaches the network in CI. Codec is the configured codec
// the review runs with.
type reviewEnvironment struct {
	Client   translationClient
	Provider providerMetadata
	Codec    *enrichment.TranslationCodec
	// ProviderClient is the concrete configured client the idiom sample builds
	// Study's provider service from. It is nil when a test supplies only the
	// narrow review client.
	ProviderClient *enrichment.OpenAITranslationClient
}

type reviewEnvironmentOpener func() (reviewEnvironment, error)

// run parses the command and writes the report. It refuses to run when the
// deployed provider is not configured.
func run(ctx context.Context, args []string, output io.Writer) error {
	options, err := parseReviewCommand(args)
	if err != nil {
		return err
	}
	options.DictionaryIndexPath = strings.TrimSpace(os.Getenv("MOUSEION_DICTIONARY_INDEX"))
	options.DatabaseURL = strings.TrimSpace(os.Getenv("MOUSEION_DATABASE_URL"))
	if options.Kind == reviewKindIdiom {
		return executeIdiomCommand(ctx, options, output, openIdiomReviewEnvironment, openIdiomSampleSource)
	}
	return executeGlossCommand(ctx, options, output, openReviewEnvironment)
}

// openReviewEnvironment reads the provider configuration and builds the real
// contextual Gloss client. It is separate from run so a test can supply a stub
// without touching the environment or the network.
func openReviewEnvironment() (reviewEnvironment, error) {
	cfg, codec, client, err := openProvider()
	if err != nil {
		return reviewEnvironment{}, err
	}
	return newReviewEnvironment(cfg.Model, cfg.ReasoningEffort, codec, client, codec.ContextualGlossProviderVersion(), codec.ContextualGlossPromptContract()), nil
}

// openIdiomReviewEnvironment reads the same configured provider and pins the
// idiom-card contract and its reasoning effort instead of the lemma Gloss
// contract.
func openIdiomReviewEnvironment() (reviewEnvironment, error) {
	cfg, codec, client, err := openProvider()
	if err != nil {
		return reviewEnvironment{}, err
	}
	return newReviewEnvironment(cfg.Model, codec.IdiomCardReasoningEffort(), codec, client, codec.IdiomCardProviderVersion(), codec.IdiomCardPromptContract()), nil
}

// newReviewEnvironment builds the client and pinned metadata one report records.
func newReviewEnvironment(model, reasoningEffort string, codec *enrichment.TranslationCodec, client *enrichment.OpenAITranslationClient, providerVersion, promptContract string) reviewEnvironment {
	return reviewEnvironment{
		Client:         client,
		ProviderClient: client,
		Codec:          codec,
		Provider: providerMetadata{
			Model:           model,
			ReasoningEffort: reasoningEffort,
			ProviderName:    codec.ProviderName(),
			ProviderVersion: providerVersion,
			PromptContract:  promptContract,
		},
	}
}

// openProvider builds the configured client and codec the review uses.
func openProvider() (enrichment.LLMConfig, *enrichment.TranslationCodec, *enrichment.OpenAITranslationClient, error) {
	cfg, err := enrichment.LLMConfigFromEnv()
	if err != nil {
		return enrichment.LLMConfig{}, nil, nil, err
	}
	if !cfg.Enabled {
		return enrichment.LLMConfig{}, nil, nil, errors.New("glossreview: no provider is configured; set MOUSEION_LLM_ENABLED=true, MOUSEION_LLM_API_KEY and MOUSEION_LLM_MODEL, then rerun")
	}
	client, err := enrichment.NewOpenAITranslationClient(cfg, nil)
	if err != nil {
		return enrichment.LLMConfig{}, nil, nil, err
	}
	codec, err := enrichment.NewTranslationCodec(cfg)
	if err != nil {
		return enrichment.LLMConfig{}, nil, nil, err
	}
	return cfg, codec, client, nil
}

// parseReviewCommand parses the shared flags and resolves the dated report
// header. An explicit date keeps a re-rendered report reproducible; otherwise
// the command uses UTC today.
func parseReviewCommand(args []string) (reviewCommandOptions, error) {
	flags := flag.NewFlagSet("glossreview", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	kindValue := flags.String("review", string(reviewKindGloss), "review to run: gloss or idiom")
	outPath := flags.String("out", "", "report path under doc/reviews (default: dated report for the chosen review)")
	dateValue := flags.String("date", "", "report date in YYYY-MM-DD (default: today)")
	bookID := flags.String("book", "", "Book ID whose Idiom candidate counts the idiom sample draws from")
	language := flags.String("language", "it", "language the idiom review is run for")
	seed := flags.String("seed", "", "deterministic idiom sample seed (default: report date)")
	if err := flags.Parse(args); err != nil {
		return reviewCommandOptions{}, fmt.Errorf("%s: %w", usage, err)
	}
	if flags.NArg() != 0 {
		return reviewCommandOptions{}, errors.New(usage)
	}
	set := make(map[string]bool, 3)
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
	now, err := reportTime(*dateValue)
	if err != nil {
		return reviewCommandOptions{}, err
	}
	kind := reviewKind(strings.TrimSpace(*kindValue))
	if kind != reviewKindGloss && kind != reviewKindIdiom {
		return reviewCommandOptions{}, fmt.Errorf("%s: unknown review %q", usage, *kindValue)
	}
	if kind != reviewKindIdiom {
		for _, name := range []string{"book", "language", "seed"} {
			if set[name] {
				return reviewCommandOptions{}, fmt.Errorf("%s: -%s applies only to -review idiom", usage, name)
			}
		}
	}
	options := reviewCommandOptions{
		Kind:     kind,
		Now:      now,
		OutPath:  strings.TrimSpace(*outPath),
		BookID:   strings.TrimSpace(*bookID),
		Language: strings.TrimSpace(*language),
		Seed:     strings.TrimSpace(*seed),
	}
	if options.Seed == "" {
		options.Seed = now.Format("2006-01-02")
	}
	if kind == reviewKindIdiom && options.BookID != "" && options.Language == "" {
		return reviewCommandOptions{}, errors.New("glossreview: -language is required with -book")
	}
	return options, nil
}

// executeIdiomCommand runs the idiom-card review case set, checking the
// lemma-card controls through Study's avoidance rule, and, when a Book is
// named, appends the deterministic sample from that Book's Idiom candidates.
// The sample reads through Study's own confirmation operation in one read-only
// transaction and writes nothing.
func executeIdiomCommand(ctx context.Context, options reviewCommandOptions, output io.Writer, open reviewEnvironmentOpener, openSample idiomSampleSourceOpener) (err error) {
	environment, err := open()
	if err != nil {
		return err
	}
	cases, err := loadIdiomCaseSet(bytes.NewReader(idiomReviewCases))
	if err != nil {
		return err
	}
	index, err := openIdiomDictionaryIndex(ctx, options.DictionaryIndexPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, index.Close()) }()
	digest, err := index.IdiomDigest(ctx)
	if err != nil {
		return fmt.Errorf("glossreview: fingerprint idiom entries: %w", err)
	}
	functionWordsVersion, err := index.IdiomFunctionWordsVersion(ctx)
	if err != nil {
		return fmt.Errorf("glossreview: read idiom function-word version: %w", err)
	}
	sampleOptions := idiomSampleOptions{
		Requested: options.BookID != "",
		BookID:    options.BookID,
		Language:  options.Language,
		Seed:      options.Seed,
	}
	var sample idiomSampleReport
	if sampleOptions.Requested {
		source, sourceErr := openSample(ctx, options.DatabaseURL, environment, index)
		if sourceErr != nil {
			return sourceErr
		}
		defer func() { err = errors.Join(err, source.Close()) }()
		sample, err = source.Sample(ctx, sampleOptions)
		if err != nil {
			return err
		}
	}
	// The report pins the requested language's matching rules: a German run
	// records the German matcher version the review approves.
	parameters := idiom.ParametersForLanguage(options.Language)
	report := reviewIdiom(ctx, idiomReviewOptions{
		Now:                    options.Now,
		Cases:                  cases,
		Client:                 environment.Client,
		Provider:               environment.Provider,
		MatcherVersion:         parameters.Version,
		GapBound:               parameters.GapBound,
		DictionaryIndexVersion: index.Version(),
		IdiomIndexVersion:      persistence.IdiomIndexVersion(index.Version(), functionWordsVersion, digest),
		Sample:                 sample,
		Idioms: &study.IdiomAvoidance{
			Index:   index,
			Enabled: func(string) bool { return true },
		},
	})
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("glossreview: idiom review interrupted; no report written: %w", err)
	}
	path := options.OutPath
	if path == "" {
		path = filepath.Join("doc", "reviews", fmt.Sprintf("idiom-review-%s.md", options.Now.Format("2006-01-02")))
	}
	return writeReviewFile(output, path, func(writer io.Writer) error { return writeIdiomReport(writer, report) },
		fmt.Sprintf("idiom review report written: path=%s cases=%d sample=%d\n", path, len(report.Cases), len(report.Sample.Cards)))
}

// openIdiomDictionaryIndex opens the dictionary index the lemma-card controls
// read. The controls check Study's avoidance rule, so a missing or unreadable
// index is a hard error: without one the gate can never pass.
func openIdiomDictionaryIndex(ctx context.Context, path string) (*dictionary.Index, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("glossreview: the idiom review needs MOUSEION_DICTIONARY_INDEX to check Study's avoidance rule on the lemma-card controls")
	}
	index, err := dictionary.OpenIndex(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("glossreview: open dictionary index %s: %w", path, err)
	}
	if !index.HasIdiomEntries() {
		return nil, errors.Join(
			fmt.Errorf("glossreview: dictionary index %s has no idiom lookup; rebuild it with idiom entries", path),
			index.Close(),
		)
	}
	return index, nil
}

// executeGlossCommand runs the contextual Gloss review.
func executeGlossCommand(ctx context.Context, options reviewCommandOptions, output io.Writer, open reviewEnvironmentOpener) error {
	environment, err := open()
	if err != nil {
		return err
	}
	cases, err := loadCaseSet(bytes.NewReader(glossReviewCases))
	if err != nil {
		return err
	}
	report := review(ctx, reviewOptions{
		Now:      options.Now,
		Cases:    cases,
		Client:   environment.Client,
		Provider: environment.Provider,
	})
	path := options.OutPath
	if path == "" {
		path = filepath.Join("doc", "reviews", fmt.Sprintf("contextual-gloss-%s.md", options.Now.Format("2006-01-02")))
	}
	return writeReviewFile(output, path, func(writer io.Writer) error { return writeReport(writer, report) }, fmt.Sprintf("gloss review report written: path=%s cases=%d\n", path, len(report.Cases)))
}

// writeReviewFile renders one report to its dated path and prints the summary.
func writeReviewFile(output io.Writer, path string, render func(io.Writer) error, summary string) error {
	var rendered bytes.Buffer
	if err := render(&rendered); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(path, rendered.Bytes(), 0o600); err != nil {
		return err
	}
	_, err := io.WriteString(output, summary)
	return err
}

// reportTime resolves the dated report header. An explicit date keeps a
// re-rendered report reproducible; otherwise the command uses UTC today.
func reportTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Now().UTC(), nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, fmt.Errorf("glossreview: -date must be YYYY-MM-DD: %w", err)
	}
	return parsed.UTC(), nil
}
