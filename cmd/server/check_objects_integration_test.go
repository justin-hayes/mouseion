//go:build integration

package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunCheckObjectsOnAnEmptyMigratedDatabase(t *testing.T) {
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	t.Setenv("MOUSEION_DATABASE_URL", databaseURL)
	useGarageS3Env(t, testutil.Garage(t, ctx))
	var out bytes.Buffer

	err := runCheckObjects(ctx, &out)

	require.NoError(t, err)
	assert.Equal(t, "checked 0 objects: 0 missing, 0 damaged\n", out.String())
}
