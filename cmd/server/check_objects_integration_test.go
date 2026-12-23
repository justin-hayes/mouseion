//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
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
	require.Equal(t, "checked 0 objects: 0 missing, 0 damaged\n", out.String())
}

func TestCheckObjectsAndReportFailsOnADamagedObject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	objects := testutil.Garage(t, ctx).Store(t)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(objects))
	require.NoError(t, err)
	testutil.Cleanup(t, "check store", store.Close)
	owner, err := store.CreateUser(ctx, "check-owner")
	require.NoError(t, err)
	content := []byte("check damaged source")
	_, err = store.PutSourceMaterial(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "de", SourceIdentifier: "check-damaged-source",
		Title: "Check Damaged Source", MediaType: "text/plain", ContentHash: "check-damaged-hash",
		Content: content, FullText: string(content),
	})
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	key := objectstore.PrefixSources + hex.EncodeToString(sum[:])
	require.NoError(t, objects.Put(ctx, key, []byte("altered bytes")))
	var out bytes.Buffer

	err = checkObjectsAndReport(ctx, &out, objects, store)

	require.EqualError(t, err, "check-objects: 0 missing, 1 damaged")
	require.Equal(t, "damaged "+key+"\nchecked 1 objects: 0 missing, 1 damaged\n", out.String())
}
