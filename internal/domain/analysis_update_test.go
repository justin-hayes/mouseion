package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAnalysisUpdateOfferNeverChangesEvidence(t *testing.T) {
	contents := []ContentSignal{ContentNotAcquired, ContentNoCurrentRevision, ContentNonEPUB, ContentCurrentEPUB, ContentCurrentImported}
	publications := []PublishedAnalysisSignal{PublishedNone, PublishedCurrent, PublishedStale}
	runs := []LatestRunSignal{RunNone, RunQueued, RunRunning, RunPublicationPending, RunPublicationFailed, RunFailed, RunCancelled, RunCompleted}
	for _, content := range contents {
		for _, published := range publications {
			for _, run := range runs {
				for _, toRead := range []bool{false, true} {
					signals := AnalysisSignals{Content: content, Published: published, LatestRun: run}
					before := ClassifyBookEvidence(signals, toRead, "de")
					signals.PipelineOutdated = true
					after := ClassifyBookEvidence(signals, toRead, "de")
					assert.Equal(t, AnalysisUpdateNone, before.Update, "%+v", signals)
					after.Update = before.Update
					assert.Equal(t, before, after, "an outdated pipeline changes only the offer for %+v", signals)
				}
			}
		}
	}
}

func TestAnalysisUpdateOfferEligibility(t *testing.T) {
	outdated := AnalysisSignals{Content: ContentCurrentEPUB, Published: PublishedCurrent, LatestRun: RunCompleted, PipelineOutdated: true}
	with := func(change func(*AnalysisSignals)) AnalysisSignals {
		signals := outdated
		change(&signals)
		return signals
	}
	tests := []struct {
		name    string
		signals AnalysisSignals
		toRead  bool
		want    AnalysisUpdateOffer
	}{
		{"outdated To Read Book", outdated, true, AnalysisUpdateAvailable},
		{"other bucket", outdated, false, AnalysisUpdateNone},
		{"imported analysis", with(func(s *AnalysisSignals) { s.Content = ContentCurrentImported }), true, AnalysisUpdateAvailable},
		{"current pipeline", with(func(s *AnalysisSignals) { s.PipelineOutdated = false }), true, AnalysisUpdateNone},
	}
	for _, run := range []LatestRunSignal{RunQueued, RunRunning, RunFailed, RunCancelled, RunPublicationPending} {
		tests = append(tests, struct {
			name    string
			signals AnalysisSignals
			toRead  bool
			want    AnalysisUpdateOffer
		}{"newer " + string(run) + " run keeps its own status", with(func(s *AnalysisSignals) { s.LatestRun = run }), true, AnalysisUpdateNone})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ClassifyBookEvidence(tt.signals, tt.toRead, "de").Update)
		})
	}
}

func TestSummaryAndMyBookDeriveTheOfferFromTheCandidate(t *testing.T) {
	candidate := &AnalysisUpdateCandidate{PublishedRunID: "run"}
	summary := SourceMaterialSummary{Source: SourceMaterial{Language: "de"}, Signals: AnalysisSignals{Content: ContentCurrentEPUB, Published: PublishedCurrent, LatestRun: RunCompleted}, AnalysisUpdate: candidate}
	assert.Equal(t, AnalysisUpdateAvailable, summary.EvidenceClassification().Update)
	book := MyBook{Book: Book{LanguageState: LanguageChosen, LanguageTag: "de"}, ReadingBucket: ReadingBucketToRead, Acquired: &summary}
	assert.Equal(t, AnalysisUpdateAvailable, book.Classification().Update)
	book.IsCurrentReading = true
	assert.Equal(t, AnalysisUpdateAvailable, book.Classification().Update, "the Current reading is offered the ordinary update")
	summary.AnalysisUpdate = nil
	assert.Equal(t, AnalysisUpdateNone, summary.EvidenceClassification().Update)
}

func TestAnalysisUpdateTargetKey(t *testing.T) {
	assert.Equal(t, "a/3/french/2", AnalysisUpdateTarget{AnalyzerName: "a", AnalyzerVersion: "3", NormalizationProfile: "french", NormalizationVersion: "2"}.Key())
}
