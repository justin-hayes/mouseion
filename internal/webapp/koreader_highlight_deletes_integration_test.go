//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func highlightsDeleteBody(upserts []string, keys ...string) string {
	var deletes []string
	for _, key := range keys {
		deletes = append(deletes, `{"digest":"`+lookupsDigest+`","key":"`+key+`"}`)
	}
	return `{"upserts":[` + strings.Join(upserts, ",") + `],"deletes":[` + strings.Join(deletes, ",") + `]}`
}

func TestKoreaderHighlightDeleteContractFixturesReplayAsThePluginSendsThem(t *testing.T) {
	// The replay of the highlights directory runs every fixture, the delete ones
	// included; this keeps a failing delete fixture named as such.
	replayContractFixtures(t, "highlights", (*lookupsSetup).highlightsAsAlice)
}

func TestKoreaderHighlightDeleteRemovesTheHighlightFromBookDetail(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("keep", "Bleibt stehen", "", 1), highlightJSON("drop", "Wird gelöscht", "", 2)))
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, s.aliceDetail(t, ""), "Wird gelöscht")

	status, body = s.highlightsAsAlice(t, highlightsDeleteBody(nil, "drop"))

	assert.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"upserted":0,"deleted":1}`, body)
	detail := s.aliceDetail(t, "")
	assert.NotContains(t, detail, "Wird gelöscht")
	assert.Contains(t, detail, "Bleibt stehen")
}

func TestKoreaderHighlightDeleteRepeatedIsANoOp(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Einmal", "", 1)))
	require.Equal(t, http.StatusOK, status, body)
	for _, want := range []string{`{"upserted":0,"deleted":1}`, `{"upserted":0,"deleted":0}`} {
		status, body = s.highlightsAsAlice(t, highlightsDeleteBody(nil, "k"))

		assert.Equal(t, http.StatusOK, status, body)
		assert.JSONEq(t, want, body)
	}
	assert.NotContains(t, s.aliceDetail(t, ""), "Einmal")
}

func TestKoreaderHighlightUpsertThenDeleteInOneBatchLeavesNothing(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)

	status, body := s.highlightsAsAlice(t, highlightsDeleteBody([]string{highlightJSON("k", "Kurzlebig", "", 1)}, "k"))

	assert.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"upserted":1,"deleted":1}`, body)
	assert.NotContains(t, s.aliceDetail(t, ""), "Kurzlebig")
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlights`).Scan(&stored))
	assert.Zero(t, stored)
}

func TestKoreaderHighlightDeleteIsTheOwnersOwn(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Alices Satz", "", 1)))
	require.Equal(t, http.StatusOK, status, body)

	status, body = s.highlights(t, s.bobUser, auth.DeviceKey(lookupsPassword), highlightsDeleteBody(nil, "k"))

	assert.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"upserted":0,"deleted":0}`, body)
	assert.Contains(t, s.aliceDetail(t, ""), "Alices Satz")
}
