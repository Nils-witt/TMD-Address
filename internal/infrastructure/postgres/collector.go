package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/internal/domain/contract"
)

// collectorRunsActiveKey is the unique index that allows one running run per
// collector, created by the baseline migration.
const collectorRunsActiveKey = "collector_runs_active_key"

// MaxRunIssues caps the issues of each kind stored with a run.
const MaxRunIssues = 1000

// collectorColumns lists the columns of a Collector, for SELECT and
// RETURNING.
const collectorColumns = `id, path, status, error, name, version, description, settings_schema, settings,
	schedule, scheduled_until, discovered_at, updated_at,
	EXISTS (SELECT 1 FROM hidden_collectors hc WHERE hc.collector_id = collectors.id) AS hidden`

// CollectorStore reads and writes collectors, their runs, and syncs their
// output.
type CollectorStore struct {
	db *pgxpool.Pool
}

// NewCollectorStore returns a CollectorStore backed by db.
func NewCollectorStore(db *pgxpool.Pool) *CollectorStore {
	return &CollectorStore{db: db}
}

// SaveDiscovered records the outcome of scanning the collectors folder: found
// collectors are created or updated, and stored ones that weren't found are
// marked missing. Settings are kept. An invalid collector keeps the metadata
// of its last valid description, so the UI can still name it.
func (cs *CollectorStore) SaveDiscovered(ctx context.Context, found []domain.Discovered) error {
	now := time.Now()

	return pgx.BeginFunc(ctx, cs.db, func(tx pgx.Tx) error {
		ids := make([]string, len(found))

		for i, d := range found {
			ids[i] = d.ID

			if err := saveDiscovered(ctx, tx, d, now); err != nil {
				return fmt.Errorf("save collector %s: %w", d.ID, err)
			}
		}

		_, err := tx.Exec(ctx, `UPDATE collectors SET status = $1, error = NULL, updated_at = $2
			WHERE status <> $1 AND NOT (id = ANY($3))`, domain.CollectorMissing, now, ids)

		return err
	})
}

// saveDiscovered creates or updates the collector d. Only a valid
// description replaces the stored metadata.
func saveDiscovered(ctx context.Context, tx pgx.Tx, d domain.Discovered, now time.Time) error {
	c := domain.Collector{ID: d.ID, Path: d.Path, Status: domain.CollectorOK, SettingsSchema: []contract.SettingSpec{}}
	updates := "path = EXCLUDED.path, status = EXCLUDED.status, error = EXCLUDED.error, updated_at = EXCLUDED.updated_at"

	if d.Description == nil {
		c.Status, c.Error = domain.CollectorInvalid, &d.Error
	} else {
		c.Name, c.Version = d.Description.Name, d.Description.Version
		c.Description = d.Description.Description

		if d.Description.Settings != nil {
			c.SettingsSchema = d.Description.Settings
		}

		updates += `, name = EXCLUDED.name, version = EXCLUDED.version, description = EXCLUDED.description,
			settings_schema = EXCLUDED.settings_schema`
	}

	_, err := tx.Exec(ctx, `INSERT INTO collectors
		(id, path, status, error, name, version, description, settings_schema, settings, discovered_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, '{}', $9, $9)
		ON CONFLICT (id) DO UPDATE SET `+updates,
		c.ID, c.Path, c.Status, c.Error, c.Name, c.Version, c.Description, c.SettingsSchema, now)

	return err
}

// List returns every collector, ordered by ID.
func (cs *CollectorStore) List(ctx context.Context) ([]domain.Collector, error) {
	return queryAll[domain.Collector](ctx, cs.db, "SELECT "+collectorColumns+" FROM collectors ORDER BY id")
}

// Get returns the collector with the given ID, or ErrNotFound.
func (cs *CollectorStore) Get(ctx context.Context, id string) (domain.Collector, error) {
	return getCollector(ctx, cs.db, id, "")
}

// getCollector returns the collector with the given ID, or ErrNotFound;
// lock is appended to the query, such as "FOR UPDATE".
func getCollector(ctx context.Context, q querier, id, lock string) (domain.Collector, error) {
	return queryOne[domain.Collector](ctx, q, "SELECT "+collectorColumns+" FROM collectors WHERE id = $1 "+lock, id)
}

// UpdateSettings validates input against the collector's schema, applies it,
// and returns the updated collector. It returns ErrNotFound for an unknown
// collector and an error wrapping ErrInvalidSettings for input that doesn't
// fit the schema.
func (cs *CollectorStore) UpdateSettings(ctx context.Context, id string, input domain.SettingsInput) (domain.Collector, error) {
	var c domain.Collector

	err := pgx.BeginFunc(ctx, cs.db, func(tx pgx.Tx) error {
		var err error

		c, err = getCollector(ctx, tx, id, "FOR UPDATE")
		if err != nil {
			return err
		}

		settings, err := MergeSettings(c.SettingsSchema, c.Settings, input)
		if err != nil {
			return err
		}

		c.Settings, c.UpdatedAt = settings, time.Now()

		_, err = tx.Exec(ctx, "UPDATE collectors SET settings = $1, updated_at = $2 WHERE id = $3",
			c.Settings, c.UpdatedAt, c.ID)

		return err
	})
	if err != nil {
		return domain.Collector{}, err
	}

	return c, nil
}

// MergeSettings returns the settings that result from applying input to
// current under schema; see SettingsInput.
func MergeSettings(
	schema []contract.SettingSpec, current map[string]json.RawMessage, input domain.SettingsInput,
) (map[string]json.RawMessage, error) {
	specs := make(map[string]contract.SettingSpec, len(schema))
	for _, s := range schema {
		specs[s.Key] = s
	}

	for _, key := range slices.Sorted(maps.Keys(input)) {
		if _, ok := specs[key]; !ok {
			return nil, fmt.Errorf("%w: unknown setting %q", domain.ErrInvalidSettings, key)
		}
	}

	merged := make(map[string]json.RawMessage, len(schema))

	for _, spec := range schema {
		value, given := input[spec.Key]

		switch {
		case given && isJSONNull(value):
			continue
		case given:
			if err := spec.ValidateValue(value); err != nil {
				return nil, fmt.Errorf("%w: %s %w", domain.ErrInvalidSettings, spec.Key, err)
			}

			merged[spec.Key] = value
		case spec.Type == contract.SettingSecret && current[spec.Key] != nil:
			merged[spec.Key] = current[spec.Key]
		}
	}

	return merged, nil
}

func isJSONNull(v json.RawMessage) bool {
	return strings.TrimSpace(string(v)) == "null"
}

// Delete removes a missing or invalid collector and its runs. Its rows
// become manual ones, unless deleteData is set: then they are deleted as if
// the collector had returned nothing, so rows that others depend on are
// released rather than deleted. It returns ErrNotFound, ErrCollectorAvailable
// for a collector that can still run, and ErrRunActive while it runs.
func (cs *CollectorStore) Delete(ctx context.Context, id string, deleteData bool) error {
	return pgx.BeginFunc(ctx, cs.db, func(tx pgx.Tx) error {
		c, err := getCollector(ctx, tx, id, "FOR UPDATE")
		if err != nil {
			return err
		}

		if c.Status == domain.CollectorOK {
			return domain.ErrCollectorAvailable
		}

		var running bool

		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM collector_runs WHERE collector_id = $1 AND status = $2)",
			id, domain.RunRunning).Scan(&running)
		if err != nil {
			return err
		}

		if running {
			return domain.ErrRunActive
		}

		if deleteData {
			if _, _, err := syncTx(ctx, tx, id, contract.Output{}, domain.SyncOptions{}); err != nil {
				return fmt.Errorf("delete data of collector %s: %w", id, err)
			}
		}

		_, err = tx.Exec(ctx, "DELETE FROM collectors WHERE id = $1", id)

		return err
	})
}
