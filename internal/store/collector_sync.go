package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nilswitt.dev/tmd-address/internal/collector/contract"
)

// SyncOptions tunes a sync.
type SyncOptions struct {
	// GeoMaxDistanceMeters bounds the fallback that attaches a geo object
	// without a usable address to the nearest house number. 0 disables it.
	GeoMaxDistanceMeters float64
}

// Sync makes the rows the collector owns match its output, in one
// transaction: rows in the output are created or updated, owned rows missing
// from it are deleted, and rows owned by others are never changed. See
// docs/collectors/contract.md for the rules. Problems with single entries
// are reported as issues rather than errors; an error means nothing was
// applied.
func (cs *CollectorStore) Sync(
	ctx context.Context, collectorID string, out contract.Output, opts SyncOptions,
) (SyncStats, []SyncIssue, error) {
	var (
		stats  SyncStats
		issues []SyncIssue
	)

	err := pgx.BeginFunc(ctx, cs.db, func(tx pgx.Tx) error {
		var err error

		stats, issues, err = syncTx(ctx, tx, collectorID, out, opts)

		return err
	})
	if err != nil {
		return SyncStats{}, nil, err
	}

	return stats, issues, nil
}

// syncTx runs a sync inside tx.
func syncTx(
	ctx context.Context, tx pgx.Tx, collectorID string, out contract.Output, opts SyncOptions,
) (SyncStats, []SyncIssue, error) {
	// Serializes syncs of one collector, should two instances ever run it.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", "collector:"+collectorID); err != nil {
		return SyncStats{}, nil, fmt.Errorf("lock collector: %w", err)
	}

	s := &syncer{ctx: ctx, tx: tx, collectorID: collectorID, opts: opts, issues: newIssueLog()}
	groups := s.planAddresses(out.Addresses)
	geoObjects := s.planGeoObjects(out.GeoObjects)

	steps := []struct {
		name string
		run  func() error
	}{
		{"streets", func() error { return s.syncStreets(groups) }},
		{"house numbers", func() error { return s.syncHouseNumbers(groups) }},
		{"geo objects", func() error { return s.syncGeoObjects(geoObjects) }},
		{"stale streets", s.removeStaleStreets},
	}

	for _, step := range steps {
		if err := step.run(); err != nil {
			return SyncStats{}, nil, fmt.Errorf("sync %s: %w", step.name, err)
		}
	}

	return s.stats, s.issues.list, nil
}

// syncer holds the state of one sync.
type syncer struct {
	// ctx is the context of the sync, which runs as one call: the syncer
	// never outlives it.
	ctx         context.Context //nolint:containedctx // see above
	tx          pgx.Tx
	collectorID string
	opts        SyncOptions
	stats       SyncStats
	issues      *issueLog

	// ownedStreets holds the collector's streets, including those created
	// during this sync.
	ownedStreets *streetIndex
	// claimedStreets holds the streets that output entries matched or
	// created; the collector's other streets are stale.
	claimedStreets map[uuid.UUID]bool
	// keptStreets holds the collector's streets that output entries named
	// but couldn't update. They and their house numbers stay as they are.
	keptStreets map[uuid.UUID]bool
}

// issueLog collects issues, keeping at most MaxRunIssues of each kind.
type issueLog struct {
	counts map[IssueKind]int
	list   []SyncIssue
}

func newIssueLog() *issueLog {
	return &issueLog{counts: map[IssueKind]int{}}
}

func (l *issueLog) add(issue SyncIssue) {
	if l.counts[issue.Kind] < MaxRunIssues {
		l.list = append(l.list, issue)
	}

	l.counts[issue.Kind]++
}

// foreign is the SQL condition for rows not owned by the syncing collector,
// manual ones included; its one argument is the collector ID.
const foreign = "collector_id IS DISTINCT FROM $1"

// lookupBatchSize caps the values of one IN list. Street keys have four
// columns, so a batch stays well below PostgreSQL's 65535 bind parameters.
const lookupBatchSize = 1000

// findIn appends to dst the rows of query, a SELECT without WHERE, whose
// column matches one of values and that meet cond, if it isn't empty,
// querying in batches. A value is a []any for a column tuple such as
// "(a, b)". The placeholders of cond are numbered from $1, for args.
func findIn[T any](
	ctx context.Context, tx pgx.Tx, dst *[]T, query, column string, values []any, cond string, args ...any,
) error {
	for batch := range slices.Chunk(values, lookupBatchSize) {
		c := conds{args: slices.Clone(args)}
		if cond != "" {
			c.add(cond)
		}

		list := make([]string, len(batch))

		for i, v := range batch {
			tuple, ok := v.([]any)
			if !ok {
				list[i] = c.arg(v)
				continue
			}

			parts := make([]string, len(tuple))
			for k, part := range tuple {
				parts[k] = c.arg(part)
			}

			list[i] = "(" + strings.Join(parts, ", ") + ")"
		}

		c.add(column + " IN (" + strings.Join(list, ", ") + ")")

		rows, err := queryAll[T](ctx, tx, query+c.where(), c.args...)
		if err != nil {
			return err
		}

		*dst = append(*dst, rows...)
	}

	return nil
}

// withForeignRows returns those of ids that rows of table not owned by the
// collector reference in column.
func (s *syncer) withForeignRows(ids []uuid.UUID, table, column string) (map[uuid.UUID]bool, error) {
	held := map[uuid.UUID]bool{}

	if len(ids) == 0 {
		return held, nil
	}

	found, err := queryColumn[uuid.UUID](s.ctx, s.tx, "SELECT DISTINCT "+column+" FROM "+table+
		" WHERE "+foreign+" AND "+column+" = ANY($2)", s.collectorID, ids)
	if err != nil {
		return nil, err
	}

	for _, id := range found {
		held[id] = true
	}

	return held, nil
}

// release turns the collector's rows of table with the given IDs into manual
// ones. Their external IDs go too: only collectors' rows have one.
func (s *syncer) release(table string, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}

	_, err := s.tx.Exec(s.ctx, "UPDATE "+table+" SET collector_id = NULL, external_id = NULL WHERE id = ANY($1)", ids)

	return err
}

// deleteIDs deletes the rows of table with the given IDs and returns how many
// it deleted.
func (s *syncer) deleteIDs(table string, ids []uuid.UUID) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}

	tag, err := s.tx.Exec(s.ctx, "DELETE FROM "+table+" WHERE id = ANY($1)", ids)

	return int(tag.RowsAffected()), err
}

// ownerName describes who owns a row with the given collector ID.
func ownerName(collectorID *string) string {
	if collectorID == nil {
		return "a manually created row"
	}

	return fmt.Sprintf("collector %q", *collectorID)
}

// nearestHouseNumber returns the house number closest to lat and lon if it
// lies within maxMeters.
func nearestHouseNumber(ctx context.Context, tx pgx.Tx, lat, lon, maxMeters float64) (*HouseNumber, error) {
	rows, err := queryAll[struct {
		ID       uuid.UUID
		StreetID uuid.UUID
		Distance float64
	}](ctx, tx, `SELECT h.id, h.street_id,
			earth_distance(ll_to_earth(h.latitude, h.longitude), ll_to_earth(@lat, @lon)) AS distance
		FROM house_numbers h
		ORDER BY ll_to_earth(h.latitude, h.longitude) <-> ll_to_earth(@lat, @lon)
		LIMIT 1`, pgx.NamedArgs{"lat": lat, "lon": lon})
	if err != nil || len(rows) == 0 || rows[0].Distance > maxMeters {
		return nil, err
	}

	return &HouseNumber{ID: rows[0].ID, StreetID: rows[0].StreetID}, nil
}
