package postgres

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"nilswitt.dev/tmd-kit/replica"
	"nilswitt.dev/tmd-kit/tokens"
)

// TableLogouts holds the back-channel logouts, which a cache applies when
// they arrive.
const TableLogouts = "provider_logouts"

// ReplicaTables says for every table whether the read-only caches get it.
// Setup refuses a table that is in neither list, so a new one has to be put
// in one of them: a table with secrets, or with a state of this instance,
// into Local.
func ReplicaTables() replica.Tables {
	return replica.Tables{
		Replicated: []replica.Table{{Name: "streets"}, {Name: "house_numbers"}, {Name: tableGeoObjects}, {Name: "hidden_collectors"}, {Name: TableLogouts}},
		Local: []string{
			// The settings and the runs' logs may hold credentials of the
			// sources. A cache runs no collectors.
			"collectors", "collector_runs",
			// Personal data. A cache takes no client certificates.
			"users",
			"api_tokens", "mcp_tokens", "mcp_token_scopes", "goose_db_version", tokens.VersionTable,
		},
	}
}

// SchemaVersion returns the newest applied migration: instances exchange
// data only at the same one.
func SchemaVersion(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	provider, err := newMigrationProvider(db)
	if err != nil {
		return "", err
	}

	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return "", fmt.Errorf("read the migration version: %w", err)
	}

	return strconv.FormatInt(version, 10), nil
}
