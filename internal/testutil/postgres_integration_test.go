//go:build integration

package testutil

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// migrateFreshTemplate stands in for an application migration, so a test can
// build a template database instead of reusing one.
func migrateFreshTemplate(databaseURL string) (err error) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close(context.Background())) }()
	_, err = conn.Exec(ctx, `CREATE TABLE fresh_probe(id bigint PRIMARY KEY)`)
	return err
}

func TestTemplateDatabaseInstallsTheWorkExtension(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	adminURL := integrationServerURL(t, ctx)
	admin, err := pgx.Connect(ctx, adminURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(context.Background())) })
	// A random name builds a new template every run instead of repairing the
	// one a previous run left behind.
	template := "mouseion_tmpl_" + randomHex(t)
	Cleanup(t, "built template database", func() error {
		if _, err := admin.Exec(context.Background(),
			"ALTER DATABASE "+quoteIdent(template)+" WITH is_template false"); err != nil {
			return err
		}
		return dropDatabase(context.Background(), adminURL, template)
	})

	require.NoError(t, ensureTemplateDatabase(ctx, admin, adminURL, template, migrateFreshTemplate))

	databaseURL, err := withDatabase(adminURL, template)
	require.NoError(t, err)
	pool, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	t.Run("the template's migration ran", func(t *testing.T) {
		var exists bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('fresh_probe') IS NOT NULL`).Scan(&exists))
		require.True(t, exists)
	})
	t.Run("the work extension was installed", func(t *testing.T) {
		var installed bool
		require.NoError(t, pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_stat_statements')`).Scan(&installed))
		require.True(t, installed)
	})
}

func TestRepairTemplateReportsAnInstallFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	adminURL := integrationServerURL(t, ctx)
	name := "mouseion_t_" + randomHex(t)
	role := "mouseion_work_" + randomHex(t)
	admin, err := pgx.Connect(ctx, adminURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(context.Background())) })
	t.Cleanup(func() {
		_, err := admin.Exec(context.Background(), "DROP ROLE "+quoteIdent(role))
		require.NoError(t, err)
	})
	_, err = admin.Exec(ctx, "CREATE ROLE "+quoteIdent(role)+" LOGIN PASSWORD 'postgres'")
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(name)+" TEMPLATE template0")
	require.NoError(t, err)
	Cleanup(t, "database without the work extension", func() error {
		return dropDatabase(context.Background(), adminURL, name)
	})

	limitedURL, err := url.Parse(adminURL)
	require.NoError(t, err)
	limitedURL.User = url.UserPassword(role, "postgres")
	limitedURL.Path = "/" + name

	err = repairTemplateOnce(ctx, limitedURL.String(), name)
	require.ErrorContains(t, err, "create pg_stat_statements in template database")
	require.Contains(t, err.Error(), "CREATE EXTENSION pg_stat_statements")
}

func TestRepairTemplateReportsAnInvalidServerURL(t *testing.T) {
	t.Parallel()
	err := repairTemplateOnce(context.Background(), "://bad", "mouseion_bad_"+randomHex(t))
	require.Error(t, err)
}

func TestInstallDatabaseWorkExtensionReportsAnUnreachableDatabase(t *testing.T) {
	t.Parallel()
	err := installDatabaseWorkExtension(context.Background(), "://bad")
	require.ErrorContains(t, err, "open template database")
}
