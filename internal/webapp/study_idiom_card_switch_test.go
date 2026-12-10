package webapp

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// idiomSwitchStudy is the Study service's idiom switch over a fixed answer.
type idiomSwitchStudy struct {
	Study
	on bool
}

func (s idiomSwitchStudy) IdiomsActive(string) bool { return s.on }

// TestStudyIdiomCardOffersItsReportOnlyWhileTheSwitchIsOn holds the handler's
// NoReport flag and the card's answer side together: with the switch off the
// Idiom's Report is withheld, while its Gloss is still shown.
func TestStudyIdiomCardOffersItsReportOnlyWhileTheSwitchIsOn(t *testing.T) {
	t.Parallel()
	card := domain.StudyCard{
		Progress: domain.StudyProgress{
			ID: "p1", StudyItem: domain.IdiomItem("de", "mit dem haus"), MaterialID: "m1",
		},
		Material: domain.StudyMaterial{
			ID: "m1", StudyItem: domain.IdiomItem("de", "mit dem haus"), State: domain.StudyMaterialReady,
			Sentence: "Anna ist nicht mit dem Haus.", TargetWord: "mit dem Haus",
			SentenceTranslation: "Anna is not at home.",
		},
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study?answer=1", nil)

	for name, on := range map[string]bool{"the switch is on": true, "the switch is off": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := &Handler{services: Services{Study: idiomSwitchStudy{on: on}}}
			view := studyPageView{Language: "de", LanguageLabel: "German", Available: true}
			require.NoError(t, h.loadStudyCard(request, "owner", card, nil, time.Time{}, &view))
			require.Equal(t, !on, view.Card.NoReport, "the Report is offered exactly while the switch is on")

			page := renderStudyPage(t, view)
			require.Contains(t, page, `id="study-gloss"`, "the answer is still shown")
			if on {
				require.Contains(t, page, `id="study-report"`)
			} else {
				require.NotContains(t, page, `id="study-report"`)
			}
		})
	}
}
