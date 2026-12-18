//go:build integration

package objectstore_test

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
)

func TestS3Contract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	config := testutil.Garage(t, ctx)
	runContract(t, config.Store)
}
