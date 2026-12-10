//go:build integration

package webapp

// answerPage is the Study page with the current card's answer shown.
func (s *studyHarness) answerPage() string {
	s.t.Helper()
	return getAs(s.t, s.h, "/de/study?answer=1", s.cookies).Body.String()
}
