package webapp

import (
	"context"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
)

// studyScreeningWordView is one word on a Checklist page: its citation
// headword, with its article for a German noun the dictionary index gives one
// for, and its part of speech. DiscardHeadword and DiscardPartOfSpeech name the
// word on its Discard control, as the card's Discard control is named. Identity
// is what the Most-common page's form posts.
type studyScreeningWordView struct {
	Identity                             domain.StudyItem
	Headword, PartOfSpeech               string
	DiscardHeadword, DiscardPartOfSpeech string
}

// studyScreeningCandidates is the language's eligible words in Screening order.
// The store supplies the Corpus facts; the learner state and the status decide
// eligibility, and the domain orders what passes.
func (h *Handler) studyScreeningCandidates(ctx context.Context, owner, language string, status domain.StudyStatus) ([]domain.StudyScreeningCandidate, error) {
	reserved, err := h.activePlannedNewWords(ctx, owner, language, h.now())
	if err != nil {
		return nil, err
	}
	return h.studyScreeningCandidatesWithReserved(ctx, owner, language, status, reserved)
}

// studyScreeningCandidatesWithReserved is studyScreeningCandidates with the
// active planned new-word identities already read, so a page that must not make
// a missing plan can pass the existing plan's reservations.
func (h *Handler) studyScreeningCandidatesWithReserved(ctx context.Context, owner, language string, status domain.StudyStatus, reserved map[domain.StudyItem]bool) ([]domain.StudyScreeningCandidate, error) {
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
	held, discarded, err := h.studyHolds(ctx, store, owner, language)
	if err != nil {
		return nil, err
	}
	progressItems := make([]domain.StudyItem, 0, len(progress))
	for _, item := range progress {
		progressItems = append(progressItems, item.StudyItem)
	}
	inStudy := screeningItemSet(progressItems)
	heldSet := screeningItemSet(held)
	discardedSet := screeningItemSet(discarded)
	table := h.studyFrequencyTable(store, language)
	eligible := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if reservedPlannedNewWord(reserved, language, candidate.StudyItem) {
			continue
		}
		candidate.InStudy = inStudy[candidate.StudyItem]
		candidate.Held = heldSet[candidate.StudyItem]
		candidate.Discarded = discardedSet[candidate.StudyItem]
		if domain.StudyScreeningEligible(candidate, status, table) {
			eligible = append(eligible, candidate)
		}
	}
	return domain.OrderStudyScreening(eligible, table), nil
}

// screeningItemSet is the set of the given identities.
func screeningItemSet(items []domain.StudyItem) map[domain.StudyItem]bool {
	set := make(map[domain.StudyItem]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

// studyCitationHeadword is a word's citation headword, with its article for a
// noun the dictionary index gives one for, and the entry it read it from. It
// reports false when there is no dictionary entry, so a caller that shows forms
// reads nothing twice.
func (h *Handler) studyCitationHeadword(ctx context.Context, language string, item domain.StudyItem) (string, enrichment.LexicalEntry, bool) {
	headword := lemmadisplay.Format(language, item.CanonicalLemma, item.UPOS)
	if h.services.Dictionary == nil || item.IsIdiom() || !studyFormsApply(language, item.UPOS) {
		return headword, enrichment.LexicalEntry{}, false
	}
	entry, found, err := h.services.Dictionary.Lookup(ctx, enrichment.LexicalLookupRequest{
		Language: language, CanonicalLemma: item.CanonicalLemma, UPOS: item.UPOS,
	})
	if err != nil {
		log.Printf("mouseion: look up citation forms: %v", err)
		return headword, enrichment.LexicalEntry{}, false
	}
	if !found {
		return headword, enrichment.LexicalEntry{}, false
	}
	if strings.EqualFold(strings.TrimSpace(string(item.UPOS)), "NOUN") {
		if article := strings.TrimSpace(entry.Article); article != "" {
			headword = withArticle(article, headword)
		}
	}
	return headword, entry, true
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

// recordScreeningAnswer validates a confirmed Screening-style page and records
// it through Screening's unchanged transaction, returning how many submitted
// words were no longer eligible. It answers the request itself on an invalid
// page (400) or a failed write (500).
func (h *Handler) recordScreeningAnswer(w http.ResponseWriter, r *http.Request, language string) (skipped int, ok bool) {
	answer, err := parseScreeningAnswers(r.Form, language)
	if err != nil || len(answer.Words) == 0 || len(answer.Words) > domain.ScreeningPageSize {
		http.Error(w, "invalid answer", http.StatusBadRequest)
		return 0, false
	}
	answer.AnsweredAt = h.now()
	stale, err := h.services.Store.Study.RecordStudyScreeningPage(r.Context(), user(r).ID, language, answer)
	if err != nil {
		fail(w, err)
		return 0, false
	}
	return len(stale), true
}

// screeningWordValue encodes a word's identity in a Screening form: the page
// posts opaque values, and the language comes from the form itself. A query
// string carries the strings without an error path; an empty discriminator is
// simply absent.
func screeningWordValue(item domain.StudyItem) string {
	values := url.Values{
		"lemma":         {item.CanonicalLemma},
		"upos":          {string(item.UPOS)},
		"discriminator": {item.LexicalDiscriminator},
	}
	return base64.RawURLEncoding.EncodeToString([]byte(values.Encode()))
}

// errScreeningWord rejects a form value the page could not have written.
var errScreeningWord = errors.New("webapp: invalid Screening word")

// parseScreeningWords reads the identities a confirmed page posted, in the
// order it posted them. A value that is not an identity, or a repeated one, is
// rejected: the page writes one value per word.
func parseScreeningWords(values []string, language string) ([]domain.StudyItem, error) {
	words := make([]domain.StudyItem, 0, len(values))
	seen := make(map[domain.StudyItem]bool, len(values))
	for _, value := range values {
		payload, err := base64.RawURLEncoding.DecodeString(value)
		if err != nil {
			return nil, errScreeningWord
		}
		form, err := url.ParseQuery(string(payload))
		if err != nil || form.Get("lemma") == "" || form.Get("upos") == "" {
			return nil, errScreeningWord
		}
		item := domain.WordItem(language, form.Get("lemma"), domain.UPOS(form.Get("upos")), form.Get("discriminator"))
		if seen[item] {
			return nil, errScreeningWord
		}
		seen[item] = true
		words = append(words, item)
	}
	return words, nil
}

// parseScreeningAnswers reads a confirmed page's per-word answers: the
// identities it posted, in order, the ones turned Not yet and the ones
// Discarded. An absent value is Already known, the page's default. A value that
// is not an identity the page posted or a repeated value is rejected. A word
// may name both answers; the stores let Discard win, so the learner's later
// intent is not a failed page.
func parseScreeningAnswers(form url.Values, language string) (domain.StudyScreeningAnswer, error) {
	words, err := parseScreeningWords(form["word"], language)
	if err != nil {
		return domain.StudyScreeningAnswer{}, err
	}
	notYet, err := screeningAnswersOnPage(form["not_yet"], language, words)
	if err != nil {
		return domain.StudyScreeningAnswer{}, err
	}
	discarded, err := screeningAnswersOnPage(form["discard"], language, words)
	if err != nil {
		return domain.StudyScreeningAnswer{}, err
	}
	return domain.StudyScreeningAnswer{Words: words, NotYet: notYet, Discarded: discarded}, nil
}

// screeningAnswersOnPage reads the words a page answered with one control and
// rejects a value it did not post as a word.
func screeningAnswersOnPage(values []string, language string, words []domain.StudyItem) ([]domain.StudyItem, error) {
	answers, err := parseScreeningWords(values, language)
	if err != nil {
		return nil, err
	}
	onPage := screeningItemSet(words)
	for _, item := range answers {
		if !onPage[item] {
			return nil, errScreeningWord
		}
	}
	return answers, nil
}

// screeningSkipped is how many words the last confirmation left untouched.
func screeningSkipped(r *http.Request) int {
	skipped, err := strconv.Atoi(r.URL.Query().Get("skipped"))
	if err != nil || skipped < 0 {
		return 0
	}
	return skipped
}
