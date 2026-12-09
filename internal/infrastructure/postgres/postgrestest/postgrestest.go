// Package postgrestest provides databases for the tests of packages that use
// the postgres.
package postgrestest

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
)

// OpenIsolated returns a migrated database whose tables live in a fresh
// schema of the database at ADDRESS_SERV_TEST_DSN, dropped when the test
// ends. It skips the test when the variable is unset.
//
// Tests need it when they touch rows they don't own: reloading collectors,
// for one, marks every collector it doesn't find as missing.
func OpenIsolated(tb testing.TB) *pgxpool.Pool {
	tb.Helper()

	dsn := os.Getenv("ADDRESS_SERV_TEST_DSN")
	if dsn == "" {
		tb.Skip("ADDRESS_SERV_TEST_DSN not set")
	}

	admin, err := postgres.Open(tb.Context(), dsn)
	if err != nil {
		tb.Fatal(err)
	}

	tb.Cleanup(admin.Close)

	// Creates the extensions in public, where the schema's search_path finds
	// them, unless another test already has.
	if err := postgres.Migrate(tb.Context(), admin); err != nil {
		tb.Fatal(err)
	}

	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(tb.Context(), "CREATE SCHEMA "+schema); err != nil {
		tb.Fatal(err)
	}

	// The test's context is cancelled by the time cleanups run.
	tb.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })

	u, err := url.Parse(dsn)
	if err != nil {
		tb.Fatal(err)
	}

	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()

	db, err := postgres.Open(tb.Context(), u.String())
	if err != nil {
		tb.Fatal(err)
	}

	tb.Cleanup(db.Close)

	if err := postgres.Migrate(tb.Context(), db); err != nil {
		tb.Fatal(err)
	}

	return db
}
