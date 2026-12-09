package postgres

import (
	"context"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// interruptedRunError is the error of runs that were still running when the
// app stopped.
const interruptedRunError = "interrupted by restart"

// collectorRunColumns lists the columns of a CollectorRun but its issues
// and log, which only GetRun and FinishRun load.
const collectorRunColumns = "id, collector_id, status, phase, triggered_by, started_at, finished_at, exit_code, error, stats"

// CreateRun records a new running run of the collector. It returns
// ErrNotFound for an unknown collector and ErrRunActive if one is already
// running.
func (cs *CollectorStore) CreateRun(ctx context.Context, collectorID, triggeredBy string) (domain.CollectorRun, error) {
	// The partial unique index on running runs settles races between two
	// starts, including from another instance.
	run, err := queryOne[domain.CollectorRun](ctx, cs.db, `INSERT INTO collector_runs
		(collector_id, status, phase, triggered_by, started_at) VALUES ($1, $2, $3, $4, $5)
		RETURNING `+collectorRunColumns+", issues, log",
		collectorID, domain.RunRunning, domain.PhaseCollecting, triggeredBy, time.Now())

	switch {
	case isUniqueViolation(err):
		return domain.CollectorRun{}, domain.ErrRunActive
	case isForeignKeyViolation(err):
		return domain.CollectorRun{}, domain.ErrNotFound
	case err != nil:
		return domain.CollectorRun{}, err
	}

	return run, nil
}

// SetRunPhase records that the running run with the given ID moved to phase.
func (cs *CollectorStore) SetRunPhase(ctx context.Context, id uuid.UUID, phase domain.RunPhase) error {
	return execOne(ctx, cs.db, "UPDATE collector_runs SET phase = $1 WHERE id = $2 AND status = $3", phase, id, domain.RunRunning)
}

// SetRunLog replaces the log of the running run with the given ID with the
// output so far. It returns ErrNotFound once the run has finished, whose log
// FinishRun has the last word on.
func (cs *CollectorStore) SetRunLog(ctx context.Context, id uuid.UUID, log string) error {
	return execOne(ctx, cs.db, "UPDATE collector_runs SET log = $1 WHERE id = $2 AND status = $3", log, id, domain.RunRunning)
}

// FinishRun records the outcome of the running run with the given ID, then
// deletes the collector's oldest finished runs beyond keep.
func (cs *CollectorStore) FinishRun(ctx context.Context, id uuid.UUID, outcome domain.RunOutcome, keep int) (domain.CollectorRun, error) {
	var run domain.CollectorRun

	err := pgx.BeginFunc(ctx, cs.db, func(tx pgx.Tx) error {
		var err error

		// A nil Stats or Issues stores SQL NULL, as before.
		run, err = queryOne[domain.CollectorRun](ctx, tx, `UPDATE collector_runs SET status = $1, phase = NULL,
				finished_at = $2, exit_code = $3, error = $4, stats = $5, issues = $6, log = $7
			WHERE id = $8 AND status = $9 RETURNING `+collectorRunColumns+", issues, log",
			outcome.Status, time.Now(), outcome.ExitCode, outcome.Error, outcome.Stats, outcome.Issues, outcome.Log,
			id, domain.RunRunning)
		if err != nil {
			return err
		}

		return pruneRuns(ctx, tx, run.CollectorID, keep)
	})
	if err != nil {
		return domain.CollectorRun{}, err
	}

	return run, nil
}

// pruneRuns deletes the collector's finished runs beyond the keep newest.
func pruneRuns(ctx context.Context, tx pgx.Tx, collectorID string, keep int) error {
	if keep <= 0 {
		return nil
	}

	_, err := tx.Exec(ctx, `DELETE FROM collector_runs WHERE id IN (
		SELECT id FROM collector_runs WHERE collector_id = $1 AND status <> $2
		ORDER BY started_at DESC OFFSET $3)`, collectorID, domain.RunRunning, keep)

	return err
}

// GetRun returns the run with the given ID, or ErrNotFound.
func (cs *CollectorStore) GetRun(ctx context.Context, id uuid.UUID) (domain.CollectorRun, error) {
	return queryOne[domain.CollectorRun](ctx, cs.db,
		"SELECT "+collectorRunColumns+", issues, log FROM collector_runs WHERE id = $1", id)
}

// ListRuns returns the collector's runs, newest first, without their issues
// and logs, which only GetRun loads.
func (cs *CollectorStore) ListRuns(ctx context.Context, collectorID string, limit, offset int) ([]domain.CollectorRun, error) {
	return queryAllLax[domain.CollectorRun](ctx, cs.db, "SELECT "+collectorRunColumns+` FROM collector_runs
		WHERE collector_id = $1 ORDER BY started_at DESC, id LIMIT $2 OFFSET $3`, collectorID, limit, offset)
}

// LastRuns returns the newest run of each collector that has one, by
// collector ID, without issues and logs.
func (cs *CollectorStore) LastRuns(ctx context.Context) (map[string]domain.CollectorRun, error) {
	runs, err := queryAllLax[domain.CollectorRun](ctx, cs.db, "SELECT DISTINCT ON (collector_id) "+collectorRunColumns+`
		FROM collector_runs ORDER BY collector_id, started_at DESC`)
	if err != nil {
		return nil, err
	}

	last := make(map[string]domain.CollectorRun, len(runs))
	for _, r := range runs {
		last[r.CollectorID] = r
	}

	return last, nil
}

// FailInterruptedRuns marks every running run as failed. The app calls it at
// startup, before it starts runs of its own: a run still marked running then
// belonged to a process that stopped, killing its collector with it.
func (cs *CollectorStore) FailInterruptedRuns(ctx context.Context) (int64, error) {
	tag, err := cs.db.Exec(ctx, `UPDATE collector_runs SET status = $1, phase = NULL, finished_at = $2, error = $3
		WHERE status = $4`, domain.RunFailed, time.Now(), interruptedRunError, domain.RunRunning)

	return tag.RowsAffected(), err
}
