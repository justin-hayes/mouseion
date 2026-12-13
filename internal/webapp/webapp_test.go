package webapp

import (
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/stretchr/testify/require"
)

// NewWithError reports a broken Classical catalog manifest instead of
// returning a handler that cannot serve the Catalog.
//
//nolint:paralleltest // it replaces a package-wide loader.
func TestNewWithErrorReportsAFailedClassicalCatalogLoad(t *testing.T) {
	original := loadClassicalCatalog
	loadClassicalCatalog = func([]byte) (*classical.Catalog, error) {
		return nil, errors.New("manifest is broken")
	}
	t.Cleanup(func() { loadClassicalCatalog = original })

	_, err := NewWithError(Services{Clock: time.Now})
	require.ErrorContains(t, err, "load Classical catalog manifest")
	require.ErrorContains(t, err, "manifest is broken")
}
