package study

import "testing"

// newPrimerPlanner is newPlanner with the temporary Pre-screened entrance
// wired and on, kept until #4147 retires the entrance and its tests.
//
//nolint:unparam // the surviving pre-screen tests take the recording client too
func newPrimerPlanner(t *testing.T, store *planStore) (*Service, *recordingRiver) {
	t.Helper()
	service, client := newPlanner(t, store)
	service.primerRead = store
	return service.WithPrimer(true), client
}
