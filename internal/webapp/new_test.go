package webapp

// testSecret satisfies NewWithError's MOUSEION_SECRET validation in tests.
const testSecret = "webapp-test-secret-0123456789abcdef" //nolint:gosec // a fixed test-only value, never a deployment secret

// New builds the Handler for tests and panics when construction fails. A
// Services without a Secret gets testSecret.
func New(s Services) *Handler {
	if s.Secret == "" {
		s.Secret = testSecret
	}
	h, err := NewWithError(s)
	if err != nil {
		panic(err)
	}
	return h
}
