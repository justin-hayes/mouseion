package testutil_test

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPasswordHashVerifiesThroughAuth(t *testing.T) {
	t.Parallel()
	hash := testutil.PasswordHash("correct horse")

	ok, err := auth.VerifyPassword(hash, "correct horse")
	require.NoError(t, err)
	assert.True(t, ok, "the test hash verifies its own password")

	ok, err = auth.VerifyPassword(hash, "wrong horse")
	require.NoError(t, err)
	assert.False(t, ok, "the test hash rejects another password")

	assert.NotEqual(t, hash, testutil.PasswordHash("correct horse"), "each hash gets its own salt")
}
