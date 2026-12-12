//go:build integration && budget

package testutil

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

func TestDifferentTemplatesBuildAtTheSameTime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	urlA, templateA := templateFixture(t)
	_, templateB := templateFixture(t)
	started := map[string]chan struct{}{templateA: make(chan struct{}), templateB: make(chan struct{})}
	// Each build waits for the other to start, which only happens when
	// neither blocks the other.
	build := func(own, other string) func(string) error {
		return func(string) error {
			close(started[own])
			select {
			case <-started[other]:
				return nil
			case <-time.After(20 * time.Second):
				return errors.New("the other template's build never started")
			}
		}
	}
	var group errgroup.Group
	for _, pair := range [][2]string{{templateA, templateB}, {templateB, templateA}} {
		group.Go(func() error {
			admin, err := pgx.Connect(ctx, urlA)
			if err != nil {
				return err
			}
			defer func() { _ = admin.Close(context.Background()) }() //nolint:errcheck // test connection
			return ensureTemplateDatabase(ctx, admin, urlA, pair[0], build(pair[0], pair[1]))
		})
	}
	require.NoError(t, group.Wait())
}

func TestConcurrentRequestsBuildAMissingTemplateOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	adminURL, template := templateFixture(t)
	var builds atomic.Int32
	migrate := func(databaseURL string) error {
		builds.Add(1)
		time.Sleep(200 * time.Millisecond) // let the other requests queue behind the lock
		return migrateFreshTemplate(databaseURL)
	}
	var group errgroup.Group
	for range 6 {
		group.Go(func() error {
			admin, err := pgx.Connect(ctx, adminURL)
			if err != nil {
				return err
			}
			defer func() { _ = admin.Close(context.Background()) }() //nolint:errcheck // test connection
			return ensureTemplateDatabase(ctx, admin, adminURL, template, migrate)
		})
	}
	require.NoError(t, group.Wait())
	require.EqualValues(t, 1, builds.Load())
}

func TestATemplateIsNotVisibleWhileItIsBeingBuilt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	adminURL, template := templateFixture(t)
	admin := connect(t, adminURL)
	exists := func() bool {
		var found bool
		require.NoError(t, admin.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, template).Scan(&found))
		return found
	}
	var duringBuild bool
	migrate := func(databaseURL string) error {
		duringBuild = exists()
		return migrateFreshTemplate(databaseURL)
	}
	builder := connect(t, adminURL)
	require.NoError(t, ensureTemplateDatabase(ctx, builder, adminURL, template, migrate))
	require.False(t, duringBuild)
	require.True(t, exists())
}

func TestCleanupKeepsATemplateThatIsBeingCloned(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanupFixture(t)
	template := f.create(t, f.policy.templatePrefix+"cloning", true)
	age()
	// A session in the template stands in for a clone in progress.
	databaseURL, err := withDatabase(f.url, template)
	require.NoError(t, err)
	conn, err := pgx.Connect(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close(context.Background())) })

	require.Error(t, cleanupDatabases(ctx, f.admin, f.policy))
	require.True(t, f.exists(t, template))
	var isTemplate bool
	require.NoError(t, f.admin.QueryRow(ctx,
		`SELECT datistemplate FROM pg_database WHERE datname = $1`, template).Scan(&isTemplate))
	require.True(t, isTemplate)
}

func TestCleanupKeepsATemplateThatIsBeingBuilt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanupFixture(t)
	template := f.create(t, f.policy.templatePrefix+"building", true)
	age()
	holder := connect(t, f.url)
	unlock, err := lockTemplate(ctx, holder, template)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, unlock()) })

	require.NoError(t, cleanupDatabases(ctx, f.admin, f.policy))
	require.True(t, f.exists(t, template))
}
