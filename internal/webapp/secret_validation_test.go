package webapp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/deploysecret"
)

func TestNewWithErrorRejectsMissingSecret(t *testing.T) {
	t.Parallel()
	_, err := NewWithError(Services{})
	require.ErrorIs(t, err, deploysecret.ErrSecretRequired)
}

func TestNewWithErrorRejectsWeakSecret(t *testing.T) {
	t.Parallel()
	_, err := NewWithError(Services{Secret: "too-short"})
	require.ErrorIs(t, err, deploysecret.ErrSecretWeak)
}
