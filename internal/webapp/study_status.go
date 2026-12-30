package webapp

import (
	"context"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyStatusReadStore is the Study status read alone: the status the learner
// chose for each language, a language with none absent. The shared studyStatus
// helper takes it, so Today and Study details read the status without the
// family's writes (ADR 0145).
type studyStatusReadStore interface {
	StudyLanguageStatuses(ctx context.Context, owner string) (map[string]domain.StudyStatus, error)
}

// studyStatusWriteStore is the reads and writes choosing a language's status
// makes: the prior status read, the write, and the operation that re-plans
// today's plan for it and returns the previous status (ADR 0145, ADR 0193 §6).
type studyStatusWriteStore interface {
	studyStatusReadStore
	SetStudyLanguageStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error
	SetStudyStatusAndReplan(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error
	ChangeStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error)
}

// studyLastStudiedStore is each study language's latest recognition or
// Production review time; a language with none is absent (ADR 0195 §4).
type studyLastStudiedStore interface {
	StudyLanguageLastStudied(ctx context.Context, owner string) (map[string]time.Time, error)
}

// studyDueCountStore is the grouped count of today's plans' incomplete entries,
// every language with some left in one query: the figure the Study tab's chip,
// the overview's rows and Today share (ADR 0193 §5).
type studyDueCountStore interface {
	CountIncompleteStudyDayPlanItemsByLanguage(ctx context.Context, owner string, now time.Time) (map[string]int, error)
}

// studyHeldPlanStore reports which languages' daily plans for today have held
// an entry: at least one item row, removed rows included (ADR 0193 A4). A
// language whose plan has never held an entry is absent.
type studyHeldPlanStore interface {
	StudyDayPlanHeldLanguages(ctx context.Context, owner string, now time.Time) (map[string]bool, error)
}

// studyProgressStore is the learner's Study progress in one language: the read
// the overview's work-left rule takes. A helper that only asks whether a
// language has work left takes it rather than its family's writes.
type studyProgressStore interface {
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
}

// studyStatusStore is the aggregate the Study status reads and handlers hold
// (ADR 0145): the status chosen per language, each language's last-studied
// time, the grouped due count, and the progress read the Study pages make. Helpers
// take only the seam they call — the shared studyStatus helper reads through
// studyStatusReadStore, and the overview's order through studyLastStudiedStore
// — and the Study store embeds the aggregate, so wiring still passes one value
// (ADR 0088). No interface grows past ten entries.
type studyStatusStore interface {
	studyStatusReadStore
	studyStatusWriteStore
	studyLastStudiedStore
	studyDueCountStore
	studyHeldPlanStore
	studyProgressStore
}

// setStudyStatus records the Study status the learner chose for a study
// language on its Study details page (ADR 0145, ADR 0195 §2). It changes no
// progress or material, and choosing Acquiring queues planning. A language
// Study does not serve, or that is not one of the learner's study languages,
// is refused: a status never adds a study language.
func (h *Handler) setStudyStatus(store studyStatusWriteStore, w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	owner := user(r).ID
	language := canonicalization.NormalizeLanguage(r.FormValue("language"))
	status, valid := domain.ParseStudyStatus(r.FormValue("status"))
	if language == "" || !h.services.StudyAvailable(language) {
		http.NotFound(w, r)
		return
	}
	if !valid {
		http.Error(w, "unknown Study status", http.StatusBadRequest)
		return
	}
	shell, err := h.loadShellView(r.Context(), owner)
	if err != nil {
		fail(w, err)
		return
	}
	if !slices.ContainsFunc(shell.Options, func(option activeStudyLanguageOption) bool { return option.Language == language }) {
		http.NotFound(w, r)
		return
	}
	previous, err := h.setStudyStatusValue(r.Context(), store, owner, language, status, h.now())
	if err != nil {
		fail(w, err)
		return
	}
	if status == domain.StudyStatusAcquiring && h.services.Study != nil {
		// Back to Acquiring: plan new words at once, as opening Today does.
		// Best effort, as on the page: the status is already saved.
		if err := h.services.Study.EnqueueStudyPreparation(r.Context(), owner, language); err != nil {
			log.Printf("mouseion: enqueue study preparation: %v", err)
		}
	}
	saved := "status"
	if studyStatusMovesTowardAcquiring(previous, status) {
		saved = "status-next-day"
	}
	redirect(w, r, studyLanguagePath(pageKindStudyDetails, language)+"?saved="+saved)
}

// studyStatusMovesTowardAcquiring reports whether a status change adds cards
// only on later plans: Paused to Maintaining or Acquiring, and Maintaining to
// Acquiring (ADR 0193 amendment A2).
func studyStatusMovesTowardAcquiring(previous, status domain.StudyStatus) bool {
	switch previous {
	case domain.StudyStatusPaused:
		return status == domain.StudyStatusMaintaining || status == domain.StudyStatusAcquiring
	case domain.StudyStatusMaintaining:
		return status == domain.StudyStatusAcquiring
	case domain.StudyStatusAcquiring:
		return false
	}
	return false
}

// setStudyStatusValue records the status and re-plans today's plan through the
// Study service when there is one, else through the store, returning the
// previous status read in the same committed write.
func (h *Handler) setStudyStatusValue(ctx context.Context, store studyStatusWriteStore, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error) {
	if h.services.Study != nil {
		return h.services.Study.ChangeStudyStatus(ctx, owner, language, status, now)
	}
	return store.ChangeStudyStatus(ctx, owner, language, status, now)
}
