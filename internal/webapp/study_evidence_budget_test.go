//go:build integration && budget

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
)

// TestStudyEvidencePageStaysFastOnTheScaleLibrary checks that the page's
// language-wide derived read stays within the page budget on the scale library.
// The fixture cannot derive a large Encounter history cheaply, so the check
// holds the page's read of the language and its history to the same deadline.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyEvidencePageStaysFastOnTheScaleLibrary(t *testing.T) {
	s := newStudyHarness(t)
	book := s.seedBook("evidence-scale", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	s.prepareStudyBooks()
	device := s.encounterDevice()
	s.placeBookReadSpan(device, "evidence_scale", book, s.clock.Now().Add(-time.Hour))
	s.inflateLibrary(studyScaleIdentities)
	s.settle()
	s.within("the Study evidence page", func() int {
		return getAs(t, s.h, "/de/study/evidence", s.cookies).Code
	}, http.StatusOK)
}
