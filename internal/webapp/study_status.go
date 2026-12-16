package webapp

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyStatusReadStore is the Study status read alone: the status the learner
// chose for each language, a language with none absent. The shared studyStatus
// helper takes it, so Today and Screening read the status without the family's
// writes (ADR 0145).
type studyStatusReadStore interface {
	StudyLanguageStatuses(ctx context.Context, owner string) (map[string]domain.StudyStatus, error)
}

// studyStatusWriteStore is the one write choosing a language's status makes
// and the operation that re-plans today's plan for it (ADR 0145, ADR 0193 §6).
type studyStatusWriteStore interface {
	SetStudyLanguageStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error
	SetStudyStatusAndReplan(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error
}

// studyPriorityStore is the order the learner placed their study languages in
// and the write that records it (ADR 0145).
type studyPriorityStore interface {
	StudyLanguagePriorities(ctx context.Context, owner string) (map[string]int, error)
	SetStudyLanguagePriorities(ctx context.Context, owner string, positions map[string]int, now time.Time) error
}

// studyDueCountStore is the grouped count of today's plans' incomplete entries,
// every language with some left in one query: the figure the Study tab's chip,
// the overview's rows and Today share (ADR 0193 §5).
type studyDueCountStore interface {
	CountIncompleteStudyDayPlanItemsByLanguage(ctx context.Context, owner string, now time.Time) (map[string]int, error)
}

// studyProgressStore is the learner's Study progress in one language: the read
// the overview's work-left rule takes. A helper that only asks whether a
// language has work left takes it rather than its family's writes.
type studyProgressStore interface {
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
}

// studyStatusStore is the aggregate the Study status and priority handlers hold
// (ADR 0145): the status and priority the learner chose per language, the
// grouped due count, and the progress read the overview's work-left rule makes.
// Helpers take only the seam they call — the shared studyStatus helper reads
// through studyStatusReadStore, and studyWorkLeft through studyProgressStore —
// and the Study store embeds the aggregate, so wiring still passes one value
// (ADR 0088). No interface grows past ten entries.
type studyStatusStore interface {
	studyStatusReadStore
	studyStatusWriteStore
	studyPriorityStore
	studyDueCountStore
	studyProgressStore
}

// setStudyStatus records the Study status the learner chose for a study
// language on the Study overview (ADR 0145). It changes no progress or material, and choosing Acquiring queues planning. A language Study does not
// serve, or that is not one of the learner's study languages, is refused: a
// status never adds a study language.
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
	if err := h.setStudyStatusValue(r.Context(), store, owner, language, status, h.now()); err != nil {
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
	if r.FormValue("origin") == "details" {
		redirect(w, r, studyLanguagePath(pageKindStudyDetails, language)+"?saved=status")
		return
	}
	redirect(w, r, "/study?"+url.Values{"status_language": {language}, "status": {string(status)}}.Encode())
}

// setStudyStatusValue records the status and re-plans today's plan through the
// Study service when there is one, else through the store.
func (h *Handler) setStudyStatusValue(ctx context.Context, store studyStatusWriteStore, owner, language string, status domain.StudyStatus, now time.Time) error {
	if h.services.Study != nil {
		return h.services.Study.SetStudyStatus(ctx, owner, language, status, now)
	}
	return store.SetStudyStatusAndReplan(ctx, owner, language, status, now)
}

// studyStatusNotice is the confirmation the overview shows after a status was
// chosen, from the redirect's query. It names the status the row now shows,
// not the one the query claims, and is empty unless the query names a real
// status and a language Study serves.
func studyStatusNotice(query url.Values, rows []studyOverviewRow) string {
	if _, ok := domain.ParseStudyStatus(query.Get("status")); !ok {
		return ""
	}
	for _, row := range rows {
		if row.Language == query.Get("status_language") && row.Available {
			return row.Label + " is now " + row.Status.Label() + "."
		}
	}
	return ""
}
