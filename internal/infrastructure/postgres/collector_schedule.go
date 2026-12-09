package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"
)

// TriggeredBySchedule is the CollectorRun.TriggeredBy of runs the schedule
// started.
const TriggeredBySchedule = "schedule"

// UpdateSchedule sets the collector's schedule, or removes it for an empty
// expr, and returns the updated collector. Runs are due from now on, so a
// new schedule never starts runs for times that have already passed. It
// returns ErrNotFound for an unknown collector and an error wrapping
// ErrInvalidSchedule for an expression that doesn't parse.
func (cs *CollectorStore) UpdateSchedule(ctx context.Context, id, expr string) (domain.Collector, error) {
	expr = strings.TrimSpace(expr)
	if expr != "" {
		if _, err := domain.ParseSchedule(expr); err != nil {
			return domain.Collector{}, err
		}
	}

	now := time.Now()

	return queryOne[domain.Collector](ctx, cs.db, `UPDATE collectors SET schedule = $1, scheduled_until = $2, updated_at = $2
		WHERE id = $3 RETURNING `+collectorColumns, expr, now, id)
}

// DueScheduledRuns returns the collectors whose schedule has a run due at
// now. Each is still to be claimed with ClaimScheduledRun.
func (cs *CollectorStore) DueScheduledRuns(ctx context.Context, now time.Time) ([]domain.Collector, error) {
	scheduled, err := queryAll[domain.Collector](ctx, cs.db,
		"SELECT "+collectorColumns+" FROM collectors WHERE schedule <> '' ORDER BY id")
	if err != nil {
		return nil, err
	}

	due := scheduled[:0]

	for _, c := range scheduled {
		if next, ok := c.NextScheduledRun(); ok && !next.After(now) {
			due = append(due, c)
		}
	}

	return due, nil
}

// ClaimScheduledRun marks the due run of c, as DueScheduledRuns returned it,
// as handled up to now. It is false when another instance claimed it first,
// or the schedule changed since c was read, so that each due run starts at
// most once. Runs missed while no instance ran collapse into this one.
func (cs *CollectorStore) ClaimScheduledRun(ctx context.Context, c domain.Collector, now time.Time) (bool, error) {
	tag, err := cs.db.Exec(ctx, `UPDATE collectors SET scheduled_until = $1
		WHERE id = $2 AND schedule = $3 AND scheduled_until IS NOT DISTINCT FROM $4`,
		now, c.ID, c.Schedule, c.ScheduledUntil)
	if err != nil {
		return false, fmt.Errorf("claim scheduled run of %s: %w", c.ID, err)
	}

	return tag.RowsAffected() == 1, nil
}
