package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureAccountSignsInWithThePasswordOnly(t *testing.T) {
	t.Parallel()
	service := auth.New(NewAuthStore(), 0, time.Now)

	token, err := service.Login(t.Context(), Username, Password)
	require.NoError(t, err)
	assert.NotEmpty(t, token)

	_, err = service.Login(t.Context(), Username, Password+"-wrong")
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)
}
