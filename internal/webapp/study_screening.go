package webapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyScreeningPageView is what a Screening page renders: the words the
// learner could screen, in order, and nothing about any of them beyond the
// citation headword and its part of speech (ADR 0179 §2).
type studyScreeningPageView struct {
	Language, LanguageLabel string
	Words                   []studyScreeningWordView
	// Total is how many words are eligible, which may be more than Words holds.
	Total int
	// Skipped is how many words the last confirmation left untouched because
	// they were no longer eligible.
	Skipped int
}

// studyScreeningWordView is one word on a Screening page: its citation
// headword, with its article for a German noun the dictionary index gives one
// for, and its part of speech. DiscardHeadword and DiscardPartOfSpeech name the
// word on its Discard control, as the card's Discard control is named. Identity
// is what the page's form posts.
type studyScreeningWordView struct {
	Identity                             domain.StudyItem
	Headword, PartOfSpeech               string
	DiscardHeadword, DiscardPartOfSpeech string
}

// studyScreening serves /{language}/study/screening: the next page of words the
// learner could screen. It reads no Study material, sentence, Gloss or
// New-word reason and asks for no preparation (ADR 0179 §2). A language that
// does not offer Screening goes back to its Study page.
func (h *Handler) studyScreening(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	status, err := h.studyStatus(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	if !h.studyScreeningOffered(language, status) {
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	candidates, err := h.studyScreeningCandidates(r.Context(), owner, language, status)
	if err != nil {
		fail(w, err)
		return
	}
	view := studyScreeningPageView{Language: language, LanguageLabel: label, Total: len(candidates), Skipped: screeningSkipped(r)}
	if len(candidates) > domain.ScreeningPageSize {
		candidates = candidates[:domain.ScreeningPageSize]
	}
	for _, candidate := range candidates {
		view.Words = append(view.Words, h.studyScreeningWordView(r.Context(), language, candidate.StudyItem))
	}
	render(w, r, StudyScreeningPage(user(r), h.csrf(w, r), view))
}

// studyScreeningOffered reports whether the language offers Screening: Study
// serves it, it is Acquiring, and it has External frequency evidence to order
// the words by (ADR 0179 §1, §12).
func (h *Handler) studyScreeningOffered(language string, status domain.StudyStatus) bool {
	if !h.services.StudyAvailable(language) {
		return false
	}
	return status == domain.StudyStatusAcquiring && h.studyFrequencyTable(language) != nil
}

// studyScreeningCandidates is the language's eligible words in Screening order.
// The store supplies the Corpus facts; the learner state and the status decide
// eligibility, and the domain orders what passes.
func (h *Handler) studyScreeningCandidates(ctx context.Context, owner, language string, status domain.StudyStatus) ([]domain.StudyScreeningCandidate, error) {
	store := h.services.Store.Study
	candidates, err := store.ListStudyScreeningCandidates(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	held, discarded, err := h.studyHolds(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	inStudy := make(map[domain.StudyItem]bool, len(progress))
	for _, item := range progress {
		inStudy[item.StudyItem] = true
	}
	heldSet := make(map[domain.StudyItem]bool, len(held))
	for _, item := range held {
		heldSet[item] = true
	}
	discardedSet := make(map[domain.StudyItem]bool, len(discarded))
	for _, item := range discarded {
		discardedSet[item] = true
	}
	table := h.studyFrequencyTable(language)
	eligible := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		candidate.InStudy = inStudy[candidate.StudyItem]
		candidate.Held = heldSet[candidate.StudyItem]
		candidate.Discarded = discardedSet[candidate.StudyItem]
		if domain.StudyScreeningEligible(candidate, status, table) {
			eligible = append(eligible, candidate)
		}
	}
	return domain.OrderStudyScreening(eligible, table), nil
}

// studyScreeningWordView is one word's citation headword and part of speech.
func (h *Handler) studyScreeningWordView(ctx context.Context, language string, item domain.StudyItem) studyScreeningWordView {
	headword, _, _ := h.studyCitationHeadword(ctx, language, item)
	view := studyScreeningWordView{Identity: item, Headword: headword}
	if !item.IsIdiom() && item.UPOS != "" {
		view.PartOfSpeech = capitalized(concordancePartOfSpeechName(item.UPOS))
	}
	view.DiscardHeadword, view.DiscardPartOfSpeech = studyDiscardName(language, item)
	return view
}

// loadStudyScreeningLink fills Today's link to Screening while the language is
// Acquiring, has frequency data and has words waiting. A failed read is a
// degraded capability, not a failed page: the link is left out and the error
// logged.
func (h *Handler) loadStudyScreeningLink(ctx context.Context, owner string, view *studyPageView) {
	if !h.studyScreeningOffered(view.Language, view.Status) {
		return
	}
	candidates, err := h.studyScreeningCandidates(ctx, owner, view.Language, view.Status)
	if err != nil {
		log.Printf("mouseion: list Screening words for the Study link: %v", err)
		return
	}
	if len(candidates) == 0 {
		return
	}
	view.ScreeningWaiting = len(candidates)
	screened, err := h.services.Store.Study.CountStudyScreenedWords(ctx, owner, view.Language)
	if err != nil {
		log.Printf("mouseion: count screened words for the Study link: %v", err)
		return
	}
	view.ScreeningScreened = screened
}

// confirmStudyScreening records a confirmed Screening page's per-word answers,
// then sends the learner on to the next page or the empty state. A word no
// longer eligible is left untouched and the next page says so.
func (h *Handler) confirmStudyScreening(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	answers, err := parseScreeningAnswers(r.Form, language)
	if err != nil || len(answers) == 0 || len(answers) > domain.ScreeningPageSize {
		http.Error(w, "invalid answer", http.StatusBadRequest)
		return
	}
	skipped, err := h.services.Store.Study.RecordStudyScreeningPage(r.Context(), user(r).ID, language, domain.StudyScreeningAnswer{
		Answers: answers, AnsweredAt: h.now(),
	})
	if err != nil {
		fail(w, err)
		return
	}
	target := studyLanguagePath(pageKindStudyScreening, language)
	if len(skipped) > 0 {
		target = studyBackWith(target, "skipped="+strconv.Itoa(len(skipped)))
	}
	redirect(w, r, target)
}

// screeningWordForm is one word's identity as a Screening form carries it: the
// page posts opaque values, and the language comes from the form itself.
type screeningWordForm struct {
	Lemma         string `json:"lemma"`
	UPOS          string `json:"upos"`
	Discriminator string `json:"discriminator"`
}

// screeningWordValue encodes a word's identity in a Screening form.
func screeningWordValue(item domain.StudyItem) string {
	payload, err := json.Marshal(screeningWordForm{
		Lemma: item.CanonicalLemma, UPOS: item.UPOS, Discriminator: item.LexicalDiscriminator,
	})
	if err != nil {
		// A StudyItem's strings always encode.
		panic("webapp: encode a Screening word: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(payload)
}

// errScreeningWord rejects a form value the page could not have written.
var errScreeningWord = errors.New("webapp: invalid Screening word")

// parseScreeningAnswers reads a confirmed page's per-word answers: the
// identities it posted, in the order it posted them, each Already known unless
// the page answered it Discard. A value that is not an identity, a repeated
// identity, a discard the page did not list, or an answer other than the two
// the page writes is rejected: the page writes one answer per word.
func parseScreeningAnswers(form url.Values, language string) ([]domain.StudyScreeningWordAnswer, error) {
	words, err := parseScreeningWords(form["word"], language)
	if err != nil {
		return nil, err
	}
	discards := make(map[domain.StudyItem]bool, len(form["discard"]))
	for _, value := range form["discard"] {
		item, err := parseScreeningWord(value, language)
		if err != nil {
			return nil, err
		}
		discards[item] = true
	}
	answers := make([]domain.StudyScreeningWordAnswer, 0, len(words))
	for _, item := range words {
		answer := domain.StudyScreeningAnswerAlreadyKnown
		if discards[item] {
			answer = domain.StudyScreeningAnswerDiscard
			delete(discards, item)
		}
		answers = append(answers, domain.StudyScreeningWordAnswer{StudyItem: item, Answer: answer})
	}
	if len(discards) > 0 {
		return nil, errScreeningWord
	}
	return answers, nil
}

// parseScreeningWords reads the identities a confirmed page posted, in the
// order it posted them. A value that is not an identity, or a repeated one, is
// rejected: the page writes one value per word.
func parseScreeningWords(values []string, language string) ([]domain.StudyItem, error) {
	words := make([]domain.StudyItem, 0, len(values))
	seen := make(map[domain.StudyItem]bool, len(values))
	for _, value := range values {
		item, err := parseScreeningWord(value, language)
		if err != nil {
			return nil, err
		}
		if seen[item] {
			return nil, errScreeningWord
		}
		seen[item] = true
		words = append(words, item)
	}
	return words, nil
}

// parseScreeningWord reads one posted identity.
func parseScreeningWord(value, language string) (domain.StudyItem, error) {
	payload, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return domain.StudyItem{}, errScreeningWord
	}
	var form screeningWordForm
	if err := json.Unmarshal(payload, &form); err != nil || form.Lemma == "" || form.UPOS == "" {
		return domain.StudyItem{}, errScreeningWord
	}
	return domain.WordItem(language, form.Lemma, form.UPOS, form.Discriminator), nil
}

// screeningSkipped is how many words the last confirmation left untouched.
func screeningSkipped(r *http.Request) int {
	skipped, err := strconv.Atoi(r.URL.Query().Get("skipped"))
	if err != nil || skipped < 0 {
		return 0
	}
	return skipped
}
