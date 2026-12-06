package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/stretchr/testify/require"
)

// openNoIdiomSampleSource is the opener a test that requests no sample passes:
// opening a sample source without -book would be a bug.
func openNoIdiomSampleSource(context.Context, string, reviewEnvironment, *dictionary.Index) (idiomSampleSource, error) {
	return nil, errors.New("glossreview: no sample source should open without -book")
}

// fakeIdiomSampleSource runs the real sample runner over a fake confirmation
// operation, so a unit test never needs PostgreSQL or a dictionary index.
type fakeIdiomSampleSource struct {
	headwords []string
	confirm   idiomSampleConfirmer
}

func (f fakeIdiomSampleSource) Sample(ctx context.Context, options idiomSampleOptions) (idiomSampleReport, error) {
	return runIdiomSample(ctx, orderIdiomSample(f.headwords, options.BookID, options.Seed), f.confirm, options)
}

func (fakeIdiomSampleSource) Close() error { return nil }

func TestOrderIdiomSampleIsDeterministicForBookAndSeed(t *testing.T) {
	headwords := []string{"in gamba", "di fronte", "in giro", "a cavallo"}
	ordered := orderIdiomSample(headwords, "book-a", "2026-12-05")

	t.Run("same Book and seed", func(t *testing.T) {
		require.Equal(t, ordered, orderIdiomSample(headwords, "book-a", "2026-12-05"))
	})
	t.Run("another seed", func(t *testing.T) {
		require.NotEqual(t, ordered, orderIdiomSample(headwords, "book-a", "2026-12-06"))
	})
	t.Run("another Book", func(t *testing.T) {
		require.NotEqual(t, ordered, orderIdiomSample(headwords, "book-b", "2026-12-05"))
	})
	t.Run("input order does not matter", func(t *testing.T) {
		reversed := slices.Clone(headwords)
		slices.Reverse(reversed)
		require.Equal(t, ordered, orderIdiomSample(reversed, "book-a", "2026-12-05"))
	})
	t.Run("a repeated headword is one item", func(t *testing.T) {
		require.Equal(t, ordered, orderIdiomSample(append(slices.Clone(headwords), "in gamba"), "book-a", "2026-12-05"))
	})
}

func TestRunIdiomSampleStopsAtTheSampleSizeAndListsUnconfirmedItems(t *testing.T) {
	headwords := make([]string, 0, 40)
	for i := range 40 {
		headwords = append(headwords, string(rune('a'+i%26))+"-idiom-"+strings.Repeat("x", i/26+1))
	}
	confirmed := func(context.Context, string) (study.IdiomConfirmation, error) {
		return study.IdiomConfirmation{Outcome: study.IdiomConfirmed}, nil
	}
	options := idiomSampleOptions{Requested: true, BookID: "book-a", Language: "it", Seed: "seed"}

	t.Run("stops at thirty", func(t *testing.T) {
		report, err := runIdiomSample(context.Background(), orderIdiomSample(headwords, options.BookID, options.Seed), confirmed, options)
		require.NoError(t, err)
		require.Len(t, report.Cards, idiomSampleSize)
		require.Equal(t, idiomSampleSize, report.Sent())
		require.Empty(t, report.Unconfirmed)
		require.Equal(t, len(headwords), report.Found)
	})
	t.Run("a short Book is not padded", func(t *testing.T) {
		short := headwords[:5]
		report, err := runIdiomSample(context.Background(), orderIdiomSample(short, options.BookID, options.Seed), confirmed, options)
		require.NoError(t, err)
		require.Len(t, report.Cards, 5)
		require.Equal(t, 5, report.Sent())
		require.Equal(t, 5, report.Found)
	})
	t.Run("unconfirmed outcomes are listed", func(t *testing.T) {
		unconfirmed := func(context.Context, string) (study.IdiomConfirmation, error) {
			return study.IdiomConfirmation{Outcome: study.IdiomLiteralUse, Reason: "literal use"}, nil
		}
		report, err := runIdiomSample(context.Background(), orderIdiomSample(headwords[:3], options.BookID, options.Seed), unconfirmed, options)
		require.NoError(t, err)
		require.Empty(t, report.Cards)
		require.Len(t, report.Unconfirmed, 3)
		require.Equal(t, study.IdiomLiteralUse, report.Unconfirmed[0].Outcome)
	})
	t.Run("Study-side outcomes are listed but not counted as sent", func(t *testing.T) {
		studySide := func(context.Context, string) (study.IdiomConfirmation, error) {
			return study.IdiomConfirmation{Outcome: study.IdiomAwaitingRead}, nil
		}
		report, err := runIdiomSample(context.Background(), orderIdiomSample(headwords[:3], options.BookID, options.Seed), studySide, options)
		require.NoError(t, err)
		require.Len(t, report.Unconfirmed, 3)
		require.Zero(t, report.Sent(), "nothing reached the provider")
	})
	t.Run("an infrastructure error aborts the sample", func(t *testing.T) {
		broken := func(context.Context, string) (study.IdiomConfirmation, error) {
			return study.IdiomConfirmation{}, errors.New("database read failed")
		}
		report, err := runIdiomSample(context.Background(), orderIdiomSample(headwords, options.BookID, options.Seed), broken, options)
		require.ErrorContains(t, err, "database read failed")
		require.Empty(t, report.Cards)
	})
	t.Run("a provider failure is listed as unconfirmed", func(t *testing.T) {
		failing := func(context.Context, string) (study.IdiomConfirmation, error) {
			return study.IdiomConfirmation{Outcome: study.IdiomProviderError}, errors.New("provider unavailable")
		}
		report, err := runIdiomSample(context.Background(), orderIdiomSample(headwords[:2], options.BookID, options.Seed), failing, options)
		require.NoError(t, err)
		require.Len(t, report.Unconfirmed, 2)
		require.Equal(t, study.IdiomProviderError, report.Unconfirmed[0].Outcome)
	})
	t.Run("stops on cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		stop := func(context.Context, string) (study.IdiomConfirmation, error) {
			cancel()
			return study.IdiomConfirmation{Outcome: study.IdiomConfirmed}, nil
		}
		report, err := runIdiomSample(ctx, orderIdiomSample(headwords, options.BookID, options.Seed), stop, options)
		require.NoError(t, err)
		require.Equal(t, 1, report.Sent())
	})
}

func TestWriteIdiomSampleReportsTheCountsAndEveryNotConfirmedReason(t *testing.T) {
	report := idiomReviewReport{
		Now:                    time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		Provider:               idiomTestProviderMetadata(),
		CaseSetVersion:         "idiom-review-test",
		MatcherVersion:         "idiom-matcher/2",
		GapBound:               2,
		DictionaryIndexVersion: "fixture-v1",
		Sample: idiomSampleReport{
			Requested: true, BookID: "book-a", Language: "it", Seed: "2026-12-05", Limit: idiomSampleSize, Found: 3,
			Cards: []idiomSampleResult{{
				Headword: "in gamba",
				Confirmation: study.IdiomConfirmation{
					Headword: "in gamba", Sentence: "È un ragazzo in gamba.", MatchedForms: []string{"in", "gamba"},
					Meaning: enrichment.ContextualMeaning{Translation: "capable", Gloss: "capable", SentenceTranslation: "He is a capable guy."},
					Outcome: study.IdiomConfirmed,
				},
				Outcome: study.IdiomConfirmed,
			}},
			Unconfirmed: []idiomSampleResult{
				{Headword: "di fronte", Confirmation: study.IdiomConfirmation{Headword: "di fronte", Outcome: study.IdiomLiteralUse, Reason: "the sentence uses the words literally"}, Outcome: study.IdiomLiteralUse},
				{Headword: "in giro", Confirmation: study.IdiomConfirmation{Headword: "in giro", Outcome: study.IdiomAwaitingRead}, Outcome: study.IdiomAwaitingRead},
			},
		},
	}

	var output strings.Builder
	require.NoError(t, writeIdiomReport(&output, report))
	rendered := output.String()
	for name, fragment := range map[string]string{
		"sample header":        "- Sample: 30 confirmed idiom cards requested from Book `book-a` in `it` (seed `2026-12-05`); 3 Idiom candidates found, 2 sent, 1 confirmed",
		"shortfall":            "Only 1 idiom items were confirmed; the gate requires 30.",
		"confirmed heading":    "### Confirmed",
		"gloss":                "- Gloss: `capable`",
		"translation":          "- Translation: `capable`",
		"sentence translation": "- Sentence translation: `He is a capable guy.`",
		"not confirmed":        "### Not confirmed",
		"literal outcome":      "- Outcome: `literal_use`",
		"literal reason":       "- Reason: `the sentence uses the words literally`",
		"awaiting outcome":     "- Outcome: `awaiting_read`",
		"awaiting reason":      "- Reason: `every usable sentence lies in the unread part of a Started Book`",
		"blank verdict":        "- [ ] Meaning in context (correct, near-miss or misleading) — verdict: __________",
	} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, rendered, fragment)
		})
	}
	t.Run("no sample requested says the gate cannot pass", func(t *testing.T) {
		var blank strings.Builder
		require.NoError(t, writeIdiomReport(&blank, idiomReviewReport{Provider: idiomTestProviderMetadata(), Now: time.Now()}))
		require.Contains(t, blank.String(), "No sample was requested. Run with `-book <id>` before evaluating the gate.")
		require.Contains(t, blank.String(), "- Sample: not requested; the rollout gate cannot pass without one")
	})
}

func TestWriteIdiomReportShowsARejectedCitationsValidationError(t *testing.T) {
	report := idiomReviewReport{
		Now:      time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		Provider: idiomTestProviderMetadata(),
		Sample: idiomSampleReport{
			Requested: true, BookID: "book-a", Language: "it", Seed: "2026-12-05", Limit: idiomSampleSize, Found: 1,
			Unconfirmed: []idiomSampleResult{{
				Headword:     "in gamba",
				Outcome:      study.IdiomInvalidResponse,
				Confirmation: study.IdiomConfirmation{Headword: "in gamba", Outcome: study.IdiomInvalidResponse, Failure: "enrichment: invalid evidence citation"},
			}},
		},
	}

	var output strings.Builder
	require.NoError(t, writeIdiomReport(&output, report))
	t.Run("the validation error is shown", func(t *testing.T) {
		require.Contains(t, output.String(), "- Validation error: `enrichment: invalid evidence citation`")
	})
	t.Run("the item is not counted as sent", func(t *testing.T) {
		require.Contains(t, output.String(), "1 Idiom candidates found, 1 sent, 0 confirmed")
	})
}

func TestParseReviewCommandSeedsFromTheReportDateAndRequiresALanguageWithABook(t *testing.T) {
	t.Run("the seed defaults to the report date", func(t *testing.T) {
		options, err := parseReviewCommand([]string{"-review", "idiom", "-date", "2026-12-05"})
		require.NoError(t, err)
		require.Equal(t, "2026-12-05", options.Seed)
	})
	t.Run("the language defaults to it", func(t *testing.T) {
		options, err := parseReviewCommand([]string{"-review", "idiom", "-date", "2026-12-05"})
		require.NoError(t, err)
		require.Equal(t, "it", options.Language)
	})
	t.Run("an explicit Book and seed are kept", func(t *testing.T) {
		options, err := parseReviewCommand([]string{"-review", "idiom", "-book", "book-a", "-seed", "seed-1"})
		require.NoError(t, err)
		require.Equal(t, "book-a", options.BookID)
		require.Equal(t, "seed-1", options.Seed)
	})
	t.Run("a Book without a language is rejected", func(t *testing.T) {
		_, err := parseReviewCommand([]string{"-review", "idiom", "-book", "book-a", "-language", ""})
		require.ErrorContains(t, err, "-language is required with -book")
	})
}

func TestParseReviewCommandRejectsIdiomFlagsWithoutTheIdiomReview(t *testing.T) {
	for _, name := range []string{"book", "language", "seed"} {
		t.Run("-"+name, func(t *testing.T) {
			_, err := parseReviewCommand([]string{"-" + name, "value"})
			require.ErrorContains(t, err, "-"+name+" applies only to -review idiom")
		})
	}
}

func TestOpenIdiomSampleSourceRefusesMissingConfiguration(t *testing.T) {
	t.Parallel()
	environment := reviewEnvironment{Provider: idiomTestProviderMetadata(), ProviderClient: &enrichment.OpenAITranslationClient{}}
	index := openIdiomSampleTestIndex(t)
	t.Run("missing database", func(t *testing.T) {
		t.Parallel()
		_, err := openIdiomSampleSource(context.Background(), "", environment, index)
		require.ErrorContains(t, err, "MOUSEION_DATABASE_URL is required when -book is set")
	})
	t.Run("missing index", func(t *testing.T) {
		t.Parallel()
		_, err := openIdiomSampleSource(context.Background(), "postgres://unused", environment, nil)
		require.ErrorContains(t, err, "needs the opened dictionary index")
	})
	t.Run("missing provider client", func(t *testing.T) {
		t.Parallel()
		_, err := openIdiomSampleSource(context.Background(), "postgres://unused", reviewEnvironment{Provider: idiomTestProviderMetadata()}, index)
		require.ErrorContains(t, err, "needs the configured provider client")
	})
}

// openIdiomSampleTestIndex opens the minimal idiom index the sample opener
// pins, and closes it after the test.
func openIdiomSampleTestIndex(t *testing.T) *dictionary.Index {
	t.Helper()
	index, err := dictionary.OpenIndex(t.Context(), writeIdiomReviewIndex(t, inGamba()))
	require.NoError(t, err)
	t.Cleanup(func() {
		if err := index.Close(); err != nil {
			t.Errorf("idiom sample index cleanup failed: %v", err)
		}
	})
	return index
}

func TestExecuteIdiomCommandWritesTheSampleThroughAStubbedSource(t *testing.T) {
	t.Parallel()
	indexPath := writeIdiomReviewIndex(t, inGamba())
	client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
		return idiomStubAnswer{translation: "review", gloss: "review"}
	})
	source := fakeIdiomSampleSource{
		headwords: []string{"in gamba", "di fronte"},
		confirm: func(_ context.Context, headword string) (study.IdiomConfirmation, error) {
			if headword == "di fronte" {
				return study.IdiomConfirmation{Headword: headword, Outcome: study.IdiomAmbiguous}, nil
			}
			return study.IdiomConfirmation{
				Headword: headword, Sentence: "È un ragazzo in gamba.", MatchedForms: []string{"in", "gamba"},
				Meaning: enrichment.ContextualMeaning{Translation: "capable", Gloss: "capable", SentenceTranslation: "He is a capable guy."},
				Outcome: study.IdiomConfirmed,
			}, nil
		},
	}
	path := t.TempDir() + "/idiom-sample.md"
	options, err := parseReviewCommand([]string{"-review", "idiom", "-book", "book-a", "-language", "it", "-seed", "seed-1", "-date", "2026-12-05", "-out", path})
	require.NoError(t, err)
	options.DictionaryIndexPath = indexPath
	var output strings.Builder
	require.NoError(t, executeIdiomCommand(context.Background(), options, &output,
		func() (reviewEnvironment, error) {
			return reviewEnvironment{Client: client, Provider: idiomTestProviderMetadata()}, nil
		}, func(context.Context, string, reviewEnvironment, *dictionary.Index) (idiomSampleSource, error) {
			return source, nil
		}))
	rendered, err := os.ReadFile(path) //nolint:gosec // path is inside t.TempDir().
	require.NoError(t, err)
	reportText := string(rendered)

	t.Run("the summary names the sample size", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, output.String(), "sample=1")
	})
	t.Run("the report states the sample counts", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, reportText, "- Sample: 30 confirmed idiom cards requested from Book `book-a` in `it` (seed `seed-1`); 2 Idiom candidates found, 2 sent, 1 confirmed")
	})
	t.Run("the unconfirmed item shows its outcome", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, reportText, "- Outcome: `ambiguous`")
	})
	t.Run("the report states the shortfall", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, reportText, "Only 1 idiom items were confirmed; the gate requires 30.")
	})
}
