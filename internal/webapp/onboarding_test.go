package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderOnboarding(t *testing.T, view onboardingView) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, OnboardingChecklist("csrf-token", view).Render(context.Background(), &output))
	return output.String()
}

func myBookIn(id string, bucket domain.ReadingBucket) domain.MyBook {
	return domain.MyBook{Book: domain.Book{ID: id}, ReadingBucket: bucket}
}

func TestOnboardingVisibilityRule(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		books   []domain.MyBook
		view    onboardingView
		visible bool
	}{
		{name: "no Book", visible: true},
		{name: "a To Read Book with steps 2 and 3 open", books: []domain.MyBook{myBookIn("a", domain.ReadingBucketToRead)}, view: onboardingView{HasBook: true}, visible: true},
		{name: "all three steps done", books: []domain.MyBook{myBookIn("a", domain.ReadingBucketToRead)}, view: onboardingView{HasBook: true, HasConnection: true, HasWords: true}, visible: false},
		{name: "a Started Book", books: []domain.MyBook{myBookIn("a", domain.ReadingBucketStarted)}, view: onboardingView{HasBook: true}, visible: false},
		{name: "an On hold Book", books: []domain.MyBook{myBookIn("a", domain.ReadingBucketOnHold)}, view: onboardingView{HasBook: true}, visible: false},
		{name: "a skipped e-reader step with steps 1 and 3 open", books: []domain.MyBook{myBookIn("a", domain.ReadingBucketToRead)}, view: onboardingView{HasBook: true, EreaderSkipped: true}, visible: true},
		{name: "a skipped e-reader step with steps 1 and 3 done", books: []domain.MyBook{myBookIn("a", domain.ReadingBucketToRead)}, view: onboardingView{HasBook: true, EreaderSkipped: true, HasWords: true}, visible: false},
		{name: "a Read Book", books: []domain.MyBook{myBookIn("a", domain.ReadingBucketRead)}, view: onboardingView{HasBook: true}, visible: false},
		{name: "a To Read Book beside a Started one", books: []domain.MyBook{myBookIn("a", domain.ReadingBucketToRead), myBookIn("b", domain.ReadingBucketStarted)}, view: onboardingView{HasBook: true}, visible: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.visible, onboardingVisible(onboardingStartedBook(test.books), test.view))
		})
	}
}

func TestOnboardingStepsFollowTheLearnersState(t *testing.T) {
	t.Parallel()
	state := func(view onboardingView) []string {
		var states []string
		for _, step := range view.steps() {
			states = append(states, onboardingStepState(step))
		}
		return states
	}
	tests := []struct {
		name    string
		view    onboardingView
		want    []string
		current int
	}{
		{name: "a new learner", view: onboardingView{}, want: []string{"todo", "todo", "locked"}, current: 1},
		{name: "a connected e-reader", view: onboardingView{HasConnection: true}, want: []string{"todo", "done", "locked"}, current: 1},
		{name: "a Book", view: onboardingView{HasBook: true}, want: []string{"done", "todo", "todo"}, current: 2},
		{name: "a Book and an e-reader", view: onboardingView{HasBook: true, HasConnection: true}, want: []string{"done", "done", "todo"}, current: 3},
		{name: "a skipped e-reader step", view: onboardingView{EreaderSkipped: true}, want: []string{"todo", "todo", "locked"}, current: 1},
		{name: "a Book and a skipped e-reader step", view: onboardingView{HasBook: true, EreaderSkipped: true}, want: []string{"done", "todo", "todo"}, current: 3},
		{name: "a skipped e-reader step, then a connection", view: onboardingView{HasBook: true, EreaderSkipped: true, HasConnection: true}, want: []string{"done", "done", "todo"}, current: 3},
		{name: "everything", view: onboardingView{HasBook: true, HasConnection: true, HasWords: true}, want: []string{"done", "done", "done"}, current: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, state(test.view))
			assert.Equal(t, test.current, test.view.current())
		})
	}
}

func TestOnboardingChecklistRendersEachStepWithItsAction(t *testing.T) {
	t.Parallel()
	html := renderOnboarding(t, onboardingView{Username: "justin"})
	for _, want := range []string{
		"Welcome, justin",
		"Let's set up your reading desk",
		`aria-label="Setup steps"`,
		`id="onboarding-book" class="onboarding-step onboarding-step--todo onboarding-step--current" data-step-state="todo" aria-current="step"`,
		`href="/catalogs">Browse the Catalog</a>`,
		`href="/devices#connect-calibre">Connect Calibre</a>`,
		`href="/devices#connect-ereader">Connect e-reader</a>`,
		`id="onboarding-words" class="onboarding-step onboarding-step--locked" data-step-state="locked"`,
		"After step 1",
		"Optional",
		"How Mouseion works",
	} {
		assert.Contains(t, html, want)
	}
	assert.NotContains(t, html, "Open Study", "learning words waits for a Book")
}

func TestOnboardingChecklistMarksDoneStepsWithoutActions(t *testing.T) {
	t.Parallel()
	html := renderOnboarding(t, onboardingView{Username: "justin", HasBook: true, HasConnection: true})
	assert.Contains(t, html, `id="onboarding-book" class="onboarding-step onboarding-step--done"`)
	assert.Contains(t, html, `id="onboarding-device" class="onboarding-step onboarding-step--done"`)
	assert.Contains(t, html, "Connected")
	assert.Contains(t, html, `<span class="sr-only">Done</span>`)
	assert.NotContains(t, html, "Browse the Catalog")
	assert.NotContains(t, html, "Connect e-reader")
	assert.Contains(t, html, `href="/study">Open Study</a>`, "the step to take next links to Study")
	assert.Contains(t, html, `id="onboarding-words" class="onboarding-step onboarding-step--todo onboarding-step--current"`)
}

type failingOnboardingDevices struct {
	*auth.DeviceService
}

func (failingOnboardingDevices) ListDevices(context.Context, string) ([]domain.Device, error) {
	return nil, errors.New("device store unavailable")
}

type failingOnboardingCalibre struct {
	*auth.CalibreService
}

func (failingOnboardingCalibre) ListCalibreLibraries(context.Context, string) ([]domain.CalibreLibrary, error) {
	return nil, errors.New("calibre store unavailable")
}

type failingOnboardingShell struct {
	ShellStore
}

func (failingOnboardingShell) ListStudyProgressLanguages(context.Context, string) ([]domain.StudyLanguage, error) {
	return nil, errors.New("study store unavailable")
}

func TestOnboardingForLeavesAStepUndoneWhenItsReadFails(t *testing.T) {
	t.Parallel()
	h, _, _, _ := readingFixtureSessionWith(t, func(s *Services) {
		s.Store.Devices = auth.NewDeviceService(fixtures.NewDeviceStore(), time.Now)
		s.Store.CalibreLibraries = failingOnboardingCalibre{auth.NewCalibreService(fixtures.NewCalibreLibraryStore(), time.Now)}
		s.Store.Shell = failingOnboardingShell{s.Store.Shell}
	})
	view := requireHandler(t, h).onboardingFor(context.Background(), domain.User{ID: fixtures.OwnerID, Username: "justin"}, nil)
	require.NotNil(t, view)
	assert.False(t, view.HasConnection)
	assert.False(t, view.HasWords)
}

func TestReadingShowsTheChecklistToALearnerWithoutBooks(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	store.StartAsNewLearner()

	page := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Header().Get("Location"))
	body := page.Body.String()
	assert.Contains(t, body, `id="onboarding-title"`)
	assert.Contains(t, body, `id="onboarding-book" class="onboarding-step onboarding-step--todo`)
	assert.Contains(t, body, `id="onboarding-device" class="onboarding-step onboarding-step--todo`)
	assert.Contains(t, body, `id="onboarding-words" class="onboarding-step onboarding-step--locked`)
	assert.NotContains(t, body, "Find your first Book", "the checklist replaces the empty state")
	assert.NotContains(t, body, `id="library-page-title"`)
}

func TestReadingHidesTheChecklistOnceThereIsABook(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	for _, path := range []string{"/reading", "/reading"} {
		page := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Header().Get("Location"))
		assert.NotContains(t, page.Body.String(), "onboarding-title", path)
	}
}

func TestOnboardingForHidesWithAStartedBookAndSurvivesAFailedDevicesRead(t *testing.T) {
	t.Parallel()
	h, _, _, _ := readingFixtureSessionWith(t, func(s *Services) {
		s.Store.Devices = failingOnboardingDevices{auth.NewDeviceService(fixtures.NewDeviceStore(), time.Now)}
		s.Store.CalibreLibraries = auth.NewCalibreService(fixtures.NewCalibreLibraryStore(), time.Now)
	})
	handler := requireHandler(t, h)
	user := domain.User{ID: fixtures.OwnerID, Username: "justin"}

	assert.Nil(t, handler.onboardingFor(context.Background(), user, []domain.MyBook{myBookIn("a", domain.ReadingBucketStarted)}), "a started Book hides the checklist")

	view := handler.onboardingFor(context.Background(), user, nil)
	require.NotNil(t, view)
	assert.Equal(t, "justin", view.Username)
	assert.False(t, view.HasConnection, "a failed Devices read leaves the step undone")
}

func TestOnboardingForCountsADeviceACalibreLibraryAndStudyProgress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	user := domain.User{ID: fixtures.OwnerID, Username: "justin"}
	build := func(t *testing.T) (*Handler, *fixtures.DeviceStore, *fixtures.CalibreLibraryStore, *fixtures.Store) {
		t.Helper()
		devices, calibre := fixtures.NewDeviceStore(), fixtures.NewCalibreLibraryStore()
		h, _, _, store := readingFixtureSessionWith(t, func(s *Services) {
			s.Store.Devices = auth.NewDeviceService(devices, time.Now)
			s.Store.CalibreLibraries = auth.NewCalibreService(calibre, time.Now)
		})
		return requireHandler(t, h), devices, calibre, store
	}

	t.Run("nothing yet", func(t *testing.T) {
		t.Parallel()
		handler, _, _, store := build(t)
		store.StartAsNewLearner()
		view := handler.onboardingFor(ctx, user, nil)
		require.NotNil(t, view)
		assert.False(t, view.HasConnection)
		assert.False(t, view.HasWords)
		assert.False(t, view.HasBook)
	})
	t.Run("a Device", func(t *testing.T) {
		t.Parallel()
		handler, devices, _, _ := build(t)
		_, err := devices.CreateDevice(ctx, fixtures.OwnerID, "Palma", "palma", "hash")
		require.NoError(t, err)
		assert.True(t, handler.onboardingFor(ctx, user, nil).HasConnection)
	})
	t.Run("a Calibre library", func(t *testing.T) {
		t.Parallel()
		handler, _, calibre, _ := build(t)
		_, err := calibre.CreateCalibreLibrary(ctx, fixtures.OwnerID, "Library", "library", "hash")
		require.NoError(t, err)
		assert.True(t, handler.onboardingFor(ctx, user, nil).HasConnection)
	})
	t.Run("a word in Study", func(t *testing.T) {
		t.Parallel()
		handler, _, _, store := build(t)
		assert.True(t, handler.onboardingFor(ctx, user, nil).HasWords, "the fixture learner has a word in Study")
		store.StartAsNewLearner()
		assert.False(t, handler.onboardingFor(ctx, user, nil).HasWords)
	})
}

func TestReadingKeepsTheChecklistBesideAToReadBook(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	store.StartAsLearnerWithAToReadBook()

	page := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Header().Get("Location"))
	body := page.Body.String()
	assert.Contains(t, body, `id="onboarding-title"`)
	assert.Contains(t, body, `id="onboarding-book" class="onboarding-step onboarding-step--done`)
	assert.Contains(t, body, `id="onboarding-words" class="onboarding-step onboarding-step--todo`)
	assert.Contains(t, body, "Der erste Band", "the Book list follows the checklist")
	assert.Less(t, strings.Index(body, `id="onboarding-title"`), strings.Index(body, "Der erste Band"))
	assert.NotContains(t, body, `id="library-page-title"`)
}

func TestReadingHidesTheChecklistWithAStartedBook(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	store.StartAsLearnerWithAToReadBook()
	store.SeedBookStatus(fixtures.OwnerID, "fixture-first-book", "digest-first", "device-1", "2026-01-02", domain.BookStatusReading, time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC))

	page := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Header().Get("Location"))
	assert.NotContains(t, page.Body.String(), "onboarding-title")
}

func TestOnboardingForHidesWhenAllThreeStepsAreDone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	devices := fixtures.NewDeviceStore()
	h, _, _, _ := readingFixtureSessionWith(t, func(s *Services) {
		s.Store.Devices = auth.NewDeviceService(devices, time.Now)
	})
	_, err := devices.CreateDevice(ctx, fixtures.OwnerID, "Palma", "palma", "hash")
	require.NoError(t, err)
	user := domain.User{ID: fixtures.OwnerID, Username: "justin"}
	books := []domain.MyBook{myBookIn("a", domain.ReadingBucketToRead)}

	assert.Nil(t, requireHandler(t, h).onboardingFor(ctx, user, books), "a Book, a Device and a word in Study finish the checklist")
}

func TestOnboardingChecklistOffersSkipForNowOnTheEreaderStepOnly(t *testing.T) {
	t.Parallel()
	for _, view := range []onboardingView{{Username: "justin"}, {Username: "justin", HasBook: true}} {
		html := renderOnboarding(t, view)
		assert.Equal(t, 1, strings.Count(html, "Skip for now"))
		assert.Contains(t, html, `<form class="inline-action" method="post" action="/onboarding/ereader/skip"><input type="hidden" name="csrf_token" value="csrf-token">`)
	}
}

func TestOnboardingChecklistShowsASkippedEreaderStepWithoutSkip(t *testing.T) {
	t.Parallel()
	html := renderOnboarding(t, onboardingView{Username: "justin", HasBook: true, EreaderSkipped: true})
	assert.Contains(t, html, `id="onboarding-device" class="onboarding-step onboarding-step--todo" data-step-state="todo">`, "a skipped step is not the current step")
	assert.Contains(t, html, `<span class="onboarding-step__tag">Skipped</span>`)
	assert.Contains(t, html, "With the KOReader plugin, your reading position")
	assert.Contains(t, html, `<a class="button button--outline" href="/devices#connect-ereader">Connect e-reader</a>`)
	assert.NotContains(t, html, "Skip for now")
	assert.NotContains(t, html, "Optional")
	assert.Contains(t, html, `id="onboarding-words" class="onboarding-step onboarding-step--todo onboarding-step--current"`)
}

func TestOnboardingChecklistShowsAConnectedEreaderStepAfterASkip(t *testing.T) {
	t.Parallel()
	html := renderOnboarding(t, onboardingView{Username: "justin", HasBook: true, EreaderSkipped: true, HasConnection: true})
	assert.Contains(t, html, `id="onboarding-device" class="onboarding-step onboarding-step--done"`)
	assert.Contains(t, html, "Connected")
	assert.NotContains(t, html, "Skipped")
	assert.NotContains(t, html, "Skip for now")
}

func TestSkipOnboardingEreaderStoresTheSkipAndReturnsToReading(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	store.StartAsNewLearner()

	forged := readingTestRequest(t, h, "/onboarding/ereader/skip", url.Values{"csrf_token": {"forged"}}, cookies)
	assert.Equal(t, http.StatusForbidden, forged.Code)
	skipped, err := store.OnboardingEreaderStepSkipped(context.Background(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.False(t, skipped, "a refused request stores nothing")

	for range 2 {
		response := readingTestRequest(t, h, "/onboarding/ereader/skip", url.Values{"csrf_token": {csrf}}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/reading", response.Header().Get("Location"))
	}
	skipped, err = store.OnboardingEreaderStepSkipped(context.Background(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.True(t, skipped)

	page := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="onboarding-book" class="onboarding-step onboarding-step--todo onboarding-step--current"`)
	assert.Contains(t, body, "Skipped")
	assert.NotContains(t, body, "Skip for now")
}

func TestOnboardingForHidesOnceTheEreaderStepIsSkippedAndTheRestIsDone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, _, _, store := readingFixtureSession(t)
	handler := requireHandler(t, h)
	user := domain.User{ID: fixtures.OwnerID, Username: "justin"}
	books := []domain.MyBook{myBookIn("a", domain.ReadingBucketToRead)}

	view := handler.onboardingFor(ctx, user, books)
	require.NotNil(t, view, "a Book and a word in Study leave the e-reader step open")
	assert.False(t, view.EreaderSkipped)

	require.NoError(t, store.SkipOnboardingEreaderStep(ctx, fixtures.OwnerID, time.Now()))
	assert.Nil(t, handler.onboardingFor(ctx, user, books))
}
