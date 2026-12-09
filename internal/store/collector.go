package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/internal/collector/contract"
)

// CollectorStatus says whether a collector can be run.
type CollectorStatus string

// The states of a discovered collector.
const (
	// CollectorOK is a collector whose executable was found and described
	// itself validly.
	CollectorOK CollectorStatus = "ok"
	// CollectorInvalid is a collector whose executable was found but whose
	// ID or describe output was rejected; see Collector.Error.
	CollectorInvalid CollectorStatus = "invalid"
	// CollectorMissing is a collector whose executable is gone. Its settings
	// and owned rows are kept until it is deleted.
	CollectorMissing CollectorStatus = "missing"
)

// Collector is an executable in the collectors folder that returns addresses
// and geo objects to sync. Its ID is derived from its filename.
type Collector struct {
	ID          string                 `json:"id"`
	Path        string                 `json:"path"`
	Status      CollectorStatus        `json:"status"`
	Error       *string                `json:"error,omitempty"`
	Name        string                 `json:"name"`
	Version     string                 `json:"version"`
	Description contract.LocalizedText `json:"description,omitempty"`
	// SettingsSchema is the settings list of the collector's last valid
	// describe output.
	SettingsSchema []contract.SettingSpec `json:"settingsSchema"`
	// Settings holds the configured values by setting key, secrets included,
	// so it is never serialized as is; the API renders it with secrets masked.
	Settings map[string]json.RawMessage `json:"-"`
	// Schedule is the cron expression that starts runs, empty for none; see
	// ParseSchedule.
	Schedule string `json:"schedule"`
	// ScheduledUntil is when the schedule was last set or last started a run:
	// the next run is due at the schedule's first time after it.
	ScheduledUntil *time.Time `json:"-"`
	DiscoveredAt   time.Time  `json:"discoveredAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// RunStatus is the state of a collector run.
type RunStatus string

// The states of a collector run. Only RunRunning is not final.
const (
	RunRunning   RunStatus = "running"
	RunSucceeded RunStatus = "succeeded"
	RunFailed    RunStatus = "failed"
	RunCancelled RunStatus = "cancelled"
)

// RunPhase is the part of a running collector run that is in progress.
type RunPhase string

// The phases of a collector run.
const (
	// PhaseCollecting is while the collector process runs.
	PhaseCollecting RunPhase = "collecting"
	// PhaseApplying is while its output is synced into the database.
	PhaseApplying RunPhase = "applying"
)

// CollectorRun is one execution of a collector and its outcome.
type CollectorRun struct {
	ID          uuid.UUID  `json:"id"`
	CollectorID string     `json:"collectorId"`
	Status      RunStatus  `json:"status"`
	Phase       *RunPhase  `json:"phase,omitempty"`
	TriggeredBy string     `json:"triggeredBy"`
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
	ExitCode    *int       `json:"exitCode,omitempty"`
	Error       *string    `json:"error,omitempty"`
	Stats       *SyncStats `json:"stats,omitempty"`
	// Issues lists the first MaxRunIssues entries of each kind; Stats holds
	// the full counts.
	Issues []SyncIssue `json:"issues,omitempty"`
	// Log is the tail of the collector's stderr.
	Log string `json:"log,omitempty"`
}

// EntityStats counts what a sync did to one kind of row.
type EntityStats struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Adopted   int `json:"adopted"`
	Deleted   int `json:"deleted"`
	Released  int `json:"released"`
	Skipped   int `json:"skipped"`
	Conflicts int `json:"conflicts"`
}

// SyncStats counts what a sync did, per kind of row.
type SyncStats struct {
	Streets      EntityStats `json:"streets"`
	HouseNumbers EntityStats `json:"houseNumbers"`
	GeoObjects   EntityStats `json:"geoObjects"`
}

// IssueKind classifies a SyncIssue.
type IssueKind string

// The kinds of SyncIssue.
const (
	// IssueSkipped is an output entry that was not applied: it was invalid,
	// a duplicate, or its geo object could not be placed.
	IssueSkipped IssueKind = "skipped"
	// IssueConflict is an output entry that matches a row owned by someone
	// else, which was left untouched.
	IssueConflict IssueKind = "conflict"
	// IssueAdopted is a manual house number the collector took over.
	IssueAdopted IssueKind = "adopted"
	// IssueReleased is an owned row the collector no longer returns but that
	// could not be deleted because foreign rows depend on it; it became a
	// manual row.
	IssueReleased IssueKind = "released"
)

// IssueEntity names what a SyncIssue is about.
type IssueEntity string

// The entities a SyncIssue can be about.
const (
	EntityAddress     IssueEntity = "address"
	EntityGeoObject   IssueEntity = "geoObject"
	EntityStreet      IssueEntity = "street"
	EntityHouseNumber IssueEntity = "houseNumber"
)

// SyncIssue is one noteworthy thing that happened during a sync.
type SyncIssue struct {
	Kind   IssueKind   `json:"kind"`
	Entity IssueEntity `json:"entity"`
	// Index is the entry's position in the collector output's addresses or
	// geoObjects, when the issue is about an output entry.
	Index *int `json:"index,omitempty"`
	// Key describes the entry or row in human-readable form.
	Key    string     `json:"key"`
	Reason string     `json:"reason"`
	RowID  *uuid.UUID `json:"rowId,omitempty"`
}

// collectorRunsActiveKey is the unique index that allows one running run per
// collector, created by the baseline migration.
const collectorRunsActiveKey = "collector_runs_active_key"

// MaxRunIssues caps the issues of each kind stored with a run.
const MaxRunIssues = 1000

var (
	// ErrCollectorAvailable is returned when deleting a collector whose
	// executable is still present and valid.
	ErrCollectorAvailable = errors.New("only missing or invalid collectors can be deleted")

	// ErrRunActive is returned when a collector already has a running run.
	ErrRunActive = errors.New("the collector already has a running run")

	// ErrInvalidSettings is wrapped by the errors of settings that don't fit
	// the collector's schema.
	ErrInvalidSettings = errors.New("invalid settings")
)

// collectorColumns lists the columns of a Collector, for SELECT and
// RETURNING.
const collectorColumns = `id, path, status, error, name, version, description, settings_schema, settings,
	schedule, scheduled_until, discovered_at, updated_at`

// CollectorStore reads and writes collectors, their runs, and syncs their
// output.
type CollectorStore struct {
	db *pgxpool.Pool
}

// NewCollectorStore returns a CollectorStore backed by db.
func NewCollectorStore(db *pgxpool.Pool) *CollectorStore {
	return &CollectorStore{db: db}
}

// Discovered is a collector found in the collectors folder. Description is
// nil when the collector is invalid, in which case Error says why.
type Discovered struct {
	ID          string
	Path        string
	Description *contract.Description
	Error       string
}

// SaveDiscovered records the outcome of scanning the collectors folder: found
// collectors are created or updated, and stored ones that weren't found are
// marked missing. Settings are kept. An invalid collector keeps the metadata
// of its last valid description, so the UI can still name it.
func (cs *CollectorStore) SaveDiscovered(ctx context.Context, found []Discovered) error {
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
			WHERE status <> $1 AND NOT (id = ANY($3))`, CollectorMissing, now, ids)

		return err
	})
}

// saveDiscovered creates or updates the collector d. Only a valid
// description replaces the stored metadata.
func saveDiscovered(ctx context.Context, tx pgx.Tx, d Discovered, now time.Time) error {
	c := Collector{ID: d.ID, Path: d.Path, Status: CollectorOK, SettingsSchema: []contract.SettingSpec{}}
	updates := "path = EXCLUDED.path, status = EXCLUDED.status, error = EXCLUDED.error, updated_at = EXCLUDED.updated_at"

	if d.Description == nil {
		c.Status, c.Error = CollectorInvalid, &d.Error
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
func (cs *CollectorStore) List(ctx context.Context) ([]Collector, error) {
	return queryAll[Collector](ctx, cs.db, "SELECT "+collectorColumns+" FROM collectors ORDER BY id")
}

// Get returns the collector with the given ID, or ErrNotFound.
func (cs *CollectorStore) Get(ctx context.Context, id string) (Collector, error) {
	return getCollector(ctx, cs.db, id, "")
}

// getCollector returns the collector with the given ID, or ErrNotFound;
// lock is appended to the query, such as "FOR UPDATE".
func getCollector(ctx context.Context, q querier, id, lock string) (Collector, error) {
	return queryOne[Collector](ctx, q, "SELECT "+collectorColumns+" FROM collectors WHERE id = $1 "+lock, id)
}

// SettingsInput replaces a collector's settings. Absent keys are unset,
// except secrets, which are kept so that clients never need to know their
// value; a JSON null unsets a secret too.
type SettingsInput map[string]json.RawMessage

// UpdateSettings validates input against the collector's schema, applies it,
// and returns the updated collector. It returns ErrNotFound for an unknown
// collector and an error wrapping ErrInvalidSettings for input that doesn't
// fit the schema.
func (cs *CollectorStore) UpdateSettings(ctx context.Context, id string, input SettingsInput) (Collector, error) {
	var c Collector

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
		return Collector{}, err
	}

	return c, nil
}

// MergeSettings returns the settings that result from applying input to
// current under schema; see SettingsInput.
func MergeSettings(
	schema []contract.SettingSpec, current map[string]json.RawMessage, input SettingsInput,
) (map[string]json.RawMessage, error) {
	specs := make(map[string]contract.SettingSpec, len(schema))
	for _, s := range schema {
		specs[s.Key] = s
	}

	for _, key := range slices.Sorted(maps.Keys(input)) {
		if _, ok := specs[key]; !ok {
			return nil, fmt.Errorf("%w: unknown setting %q", ErrInvalidSettings, key)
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
				return nil, fmt.Errorf("%w: %s %w", ErrInvalidSettings, spec.Key, err)
			}

			merged[spec.Key] = value
		case spec.Type == contract.SettingSecret && current[spec.Key] != nil:
			merged[spec.Key] = current[spec.Key]
		}
	}

	return merged, nil
}

// MissingRequiredSettings returns the keys of required settings that have
// neither a value nor a default.
func (c Collector) MissingRequiredSettings() []string {
	var missing []string

	for _, s := range c.SettingsSchema {
		if s.Required && c.Settings[s.Key] == nil && s.Default == nil {
			missing = append(missing, s.Key)
		}
	}

	return missing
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

		if c.Status == CollectorOK {
			return ErrCollectorAvailable
		}

		var running bool

		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM collector_runs WHERE collector_id = $1 AND status = $2)",
			id, RunRunning).Scan(&running)
		if err != nil {
			return err
		}

		if running {
			return ErrRunActive
		}

		if deleteData {
			if _, _, err := syncTx(ctx, tx, id, contract.Output{}, SyncOptions{}); err != nil {
				return fmt.Errorf("delete data of collector %s: %w", id, err)
			}
		}

		_, err = tx.Exec(ctx, "DELETE FROM collectors WHERE id = $1", id)

		return err
	})
}
