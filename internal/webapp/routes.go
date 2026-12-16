package webapp

import "net/http"

// registerRoutes attaches every route to the handler's mux. The groups follow
// the surfaces they serve, so a new route lands beside its siblings.
func (h *Handler) registerRoutes() {
	h.registerShellRoutes()
	h.registerAccountRoutes()
	h.registerReadingRoutes()
	h.registerStudyRoutes()
	h.registerDeviceRoutes()
	h.registerCatalogRoutes()
	h.registerActivityRoutes()
	h.registerLanguageRoutes()
}

// registerShellRoutes serves the addresses owned by the app shell: the root
// and the retired settings address both redirect into Reading.
func (h *Handler) registerShellRoutes() {
	h.mux.Handle("GET /{$}", h.user(http.HandlerFunc(h.redirectRootToReading)))
	h.mux.Handle("GET /settings", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirect(w, r, "/reading")
	})))
}

// registerAccountRoutes serves sign-in, onboarding, appearance, and logout.
func (h *Handler) registerAccountRoutes() {
	h.mux.HandleFunc("GET /login", h.loginPage)
	h.mux.HandleFunc("POST /login", h.login)
	h.mux.HandleFunc("POST /onboarding", h.onboard)
	h.mux.Handle("POST /onboarding/ereader/skip", h.user(http.HandlerFunc(h.skipOnboardingEreader)))
	h.mux.Handle("POST /logout-all", h.user(http.HandlerFunc(h.logoutAll)))
	h.mux.Handle("POST /appearance", h.user(http.HandlerFunc(h.setAppearance)))
	h.mux.Handle("POST /logout", h.user(http.HandlerFunc(h.logout)))
}

// registerReadingRoutes serves the reading page, book detail, and the book
// actions reached from them.
func (h *Handler) registerReadingRoutes() {
	// Reading is one page at /reading (ADR 0155 §1). Its retired prefixed
	// addresses redirect there permanently, handled in matchLanguagePage.
	h.mux.Handle("GET /reading", h.user(http.HandlerFunc(h.library)))
	h.mux.Handle("GET /library", h.user(http.HandlerFunc(retiredLibraryRedirect)))
	h.mux.Handle("GET /reading/switch", h.user(http.HandlerFunc(h.switchReadingPage)))
	h.mux.Handle("POST /reading/books/{id}/reanalyze", h.user(http.HandlerFunc(h.reanalyzeToReadBook)))
	h.mux.Handle("POST /reading/books/{id}/retry-device-file", h.user(http.HandlerFunc(h.retryDeviceFile)))
	h.mux.Handle("POST /reading/books/{id}/analysis-update", h.user(http.HandlerFunc(h.updateToReadBookAnalysis)))
	h.mux.Handle("POST /reading/books/{id}/source-structure-update", h.user(http.HandlerFunc(h.updateBookSourceStructure)))
	h.mux.Handle("GET /books/{id}", h.user(http.HandlerFunc(h.bookDetailPage)))
	h.mux.Handle("GET /books/{id}/cover", h.user(http.HandlerFunc(h.bookCover)))
	h.mux.Handle("GET /books/{id}/analysis.conllu", h.user(http.HandlerFunc(h.bookAnalysisExport)))
	h.mux.Handle("POST /library/books/{id}/previously-read", h.user(http.HandlerFunc(h.markBookPreviouslyRead)))
	h.mux.Handle("GET /books/{id}/analyses/{runID}", h.user(http.HandlerFunc(h.analysisResult)))
}

// registerStudyRoutes serves Study, its card actions, and the corpus pages
// reached from a word.
func (h *Handler) registerStudyRoutes() {
	h.perLanguagePrefixedOnly(pageKindStudy, h.study)
	h.mux.Handle("GET /study", h.user(http.HandlerFunc(h.studyOverview)))
	h.mux.Handle("GET /study/keep-going", h.user(http.HandlerFunc(retiredStudyStreamPageRedirect)))
	h.perLanguage(pageKindStudyReports, h.studyReports)
	h.perLanguage(pageKindStudyEvidence, h.studyEvidence)
	h.perLanguage(pageKindStudyChecklist, h.studyChecklist)
	h.perLanguage(pageKindStudyChecklistMostCommon, h.studyChecklistMostCommon)
	h.perLanguage(pageKindStudyChecklistComingUp, h.studyChecklistComingUp)
	h.perLanguage(pageKindStudyChecklistComingUpSession, h.studyChecklistComingUpSession)
	h.mux.Handle("POST /study/checklist/coming-up/start", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.startStudyChecklistComingUp(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/checklist/coming-up/confirm", h.user(http.HandlerFunc(h.confirmStudyChecklistComingUp)))
	h.mux.Handle("POST /study/checklist/coming-up/cards/grades", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.answerStudyChecklistComingUpCard(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/checklist/coming-up/cards/reveals", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.revealStudyChecklistComingUpCard(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/checklist/coming-up/cards/discards", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.discardStudyChecklistComingUpCard(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/checklist/coming-up/cards/reports", h.user(http.HandlerFunc(h.reportStudyChecklistComingUpCard)))
	h.mux.Handle("POST /study/priming/start", h.user(http.HandlerFunc(h.retiredStudyComingUpPostRedirect)))
	h.mux.Handle("POST /study/status", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.setStudyStatus(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/run", h.user(http.HandlerFunc(h.retiredStudyRunRedirect)))
	h.mux.Handle("GET /study/run/continue", h.user(http.HandlerFunc(retiredStudyRunPageRedirect)))
	h.mux.Handle("GET /study/run/done", h.user(http.HandlerFunc(retiredStudyRunPageRedirect)))
	h.mux.Handle("POST /study/priority", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.setStudyPriority(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/new-words-per-day", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.setStudyNewWordsPerDay(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/no-new-words-today", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.setStudyNoNewWordsToday(h.services.Store.Study, true, w, r)
	})))
	h.mux.Handle("POST /study/no-new-words-today/undo", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.setStudyNoNewWordsToday(h.services.Store.Study, false, w, r)
	})))
	h.mux.Handle("GET /study/batches/take", h.user(http.HandlerFunc(h.retiredStudyBatchPageRedirect)))
	h.mux.Handle("GET /study/batches/decline", h.user(http.HandlerFunc(h.retiredStudyBatchPageRedirect)))
	h.mux.Handle("POST /study/batches/take", h.user(http.HandlerFunc(h.retiredStudyBatchPostRedirect)))
	h.mux.Handle("POST /study/batches/decline", h.user(http.HandlerFunc(h.retiredStudyBatchPostRedirect)))
	h.mux.Handle("POST /study/primer/grades", h.user(http.HandlerFunc(h.retiredStudyComingUpPostRedirect)))
	h.mux.Handle("POST /study/primer/reveals", h.user(http.HandlerFunc(h.retiredStudyComingUpPostRedirect)))
	h.mux.Handle("POST /study/primer/already-known/undo", h.user(http.HandlerFunc(h.retiredStudyComingUpPostRedirect)))
	h.mux.Handle("POST /study/primer/discards", h.user(http.HandlerFunc(h.retiredStudyComingUpPostRedirect)))
	h.mux.Handle("POST /study/grades", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.gradeStudyCard(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/production/grades", h.user(http.HandlerFunc(h.gradeStudyProductionCard)))
	h.mux.Handle("POST /study/production/choices", h.user(http.HandlerFunc(h.setStudyProductionChoice)))
	h.mux.Handle("POST /study/production/choices/undo", h.user(http.HandlerFunc(h.undoStudyProductionChoice)))
	h.mux.Handle("POST /study/already-known", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.alreadyKnownStudyCard(h.services.Store.Study, w, r)
	})))
	h.mux.Handle("POST /study/screening", h.user(http.HandlerFunc(h.retiredStudyScreeningRedirect)))
	h.mux.Handle("POST /study/checklist/most-common/confirm", h.user(http.HandlerFunc(h.confirmStudyChecklistMostCommon)))
	h.mux.Handle("POST /study/reports", h.user(http.HandlerFunc(h.reportStudyCard)))
	h.mux.Handle("POST /study/reports/{id}/dismiss", h.user(http.HandlerFunc(h.dismissStudyReport)))
	h.mux.Handle("GET /study/reports/{id}/remediation", h.user(http.HandlerFunc(h.studyRemediation)))
	h.mux.Handle("POST /study/reports/{id}/remediation", h.user(http.HandlerFunc(h.decideStudyRemediation)))
	h.mux.Handle("POST /study/reports/{id}/undo", h.user(http.HandlerFunc(h.undoStudyReport)))
	h.mux.Handle("POST /study/reports/{id}/next", h.user(http.HandlerFunc(h.nextAfterStudyReport)))
	h.mux.Handle("POST /study/discards", h.user(http.HandlerFunc(h.discardStudyCard)))
	h.mux.Handle("POST /study/discards/{id}/restore", h.user(http.HandlerFunc(h.restoreStudyDiscard)))
	h.mux.Handle("POST /study/discards/{id}/undo", h.user(http.HandlerFunc(h.undoStudyDiscard)))
	h.perLanguage(pageKindCorpus, h.corpusConcordancePage)
	h.perLanguage(pageKindConcordance, h.corpusConcordancePage)
	h.perLanguage(pageKindSentenceStudy, h.corpusSentenceStudyPage)
}

// registerDeviceRoutes serves device management, the reader-plugin downloads,
// and the documents devices push.
func (h *Handler) registerDeviceRoutes() {
	h.mux.Handle("GET /devices", h.user(http.HandlerFunc(h.devices)))
	h.mux.Handle("POST /devices", h.user(http.HandlerFunc(h.addDevice)))
	h.mux.Handle("POST /devices/{id}/revoke", h.user(http.HandlerFunc(h.revokeDevice)))
	h.mux.Handle("GET /devices/calibre-plugin.zip", h.user(http.HandlerFunc(h.calibrePluginZip)))
	h.mux.Handle("GET /devices/koreader-plugin.zip", h.user(http.HandlerFunc(h.koreaderPluginZip)))
	h.mux.Handle("POST /devices/calibre-libraries", h.user(http.HandlerFunc(h.addCalibreLibrary)))
	h.mux.Handle("POST /devices/calibre-libraries/{id}/revoke", h.user(http.HandlerFunc(h.revokeCalibreLibrary)))
	h.mux.Handle("POST /devices/documents/{digest}/link", h.user(http.HandlerFunc(h.linkUnlinkedDocument)))
	h.mux.Handle("POST /devices/documents/{digest}/resolve", h.user(http.HandlerFunc(h.resolveAmbiguousDocument)))
	h.mux.Handle("POST /library/books/{id}/links/{digest}/unlink", h.user(http.HandlerFunc(h.unlinkDocument)))
	h.mux.Handle("POST /devices/documents/{digest}/dismiss", h.user(http.HandlerFunc(h.dismissUnlinkedDocument)))
}

// registerCatalogRoutes serves Calibre library connections and the Classical
// catalog.
func (h *Handler) registerCatalogRoutes() {
	h.mux.Handle("GET /catalogs", h.user(http.HandlerFunc(h.connections)))
	h.mux.Handle("GET /catalogs/sources", h.user(http.HandlerFunc(redirectToCalibreSettings)))
	h.mux.Handle("GET /catalogs/classical", h.user(http.HandlerFunc(h.classicalAuthorIndex)))
	h.mux.Handle("GET /catalogs/classical/authors/{author}", h.user(http.HandlerFunc(h.classicalAuthor)))
	h.mux.Handle("GET /catalogs/classical/works/{workKey}", h.user(http.HandlerFunc(h.classicalWork)))
	h.mux.Handle("POST /catalogs/classical/units/{unitKey}/add", h.user(http.HandlerFunc(h.addClassicalUnit)))
	h.mux.Handle("POST /catalogs/classical/units/{unitKey}/previously-read", h.user(http.HandlerFunc(h.markClassicalUnitPreviouslyRead)))
	h.mux.Handle("GET /catalogs/classical/books/{bookID}/in-my-books", h.user(http.HandlerFunc(h.classicalBookInMyBooks)))
	h.mux.Handle("GET /catalogs/books/{bookID}/in-my-books", h.user(http.HandlerFunc(h.catalogBookInMyBooks)))
	h.mux.Handle("GET /connections", h.user(http.HandlerFunc(redirectToCalibreSettings)))
}

// registerActivityRoutes serves Activity, its job actions, and the retired
// /jobs addresses.
func (h *Handler) registerActivityRoutes() {
	h.mux.Handle("GET "+activityPath, h.user(http.HandlerFunc(h.activity)))
	// /jobs and /jobs/{id} are Activity's former addresses; the status
	// fragment is the poll of a job page opened before Activity replaced it.
	h.mux.Handle("GET /jobs", h.user(http.HandlerFunc(redirectJobsToActivity)))
	h.mux.Handle("GET /jobs/{id}", h.user(http.HandlerFunc(h.redirectJobToActivity)))
	h.mux.Handle("GET /jobs/{id}/status", h.services.WebAuth.RequireUser(http.HandlerFunc(h.redirectJobToActivity)))
	// The activity pill's poll reads only its count, not the shell view.
	h.mux.Handle("GET "+activityIndicatorPath, h.services.WebAuth.RequireUser(http.HandlerFunc(h.activityIndicator)))
	h.mux.Handle("POST /jobs/{id}/retry", h.user(http.HandlerFunc(h.retryJob)))
	h.mux.Handle("POST /jobs/{id}/cancel", h.user(http.HandlerFunc(h.cancelJob)))
}

// registerLanguageRoutes serves the study-language switch and the retired
// per-language addresses.
func (h *Handler) registerLanguageRoutes() {
	for path, retired := range legacyLanguagePages {
		h.legacyLanguage(path, retired)
	}
	h.mux.Handle("GET /study-language", h.user(http.HandlerFunc(h.studyLanguageSwitch)))
}
