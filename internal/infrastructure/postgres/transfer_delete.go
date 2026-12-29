package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"nilswitt.dev/tmd-address/internal/domain"
)

// Conditions that nothing depends on a row, so deleting it changes no other.
const (
	houseNumberUnused = "NOT EXISTS (SELECT 1 FROM geo_objects g WHERE g.house_number_id = house_numbers.id)"

	streetUnused = "NOT EXISTS (SELECT 1 FROM house_numbers h WHERE h.street_id = streets.id)" +
		" AND NOT EXISTS (SELECT 1 FROM geo_objects g WHERE g.street_id = streets.id)"
)

// Delete deletes the rows opts.Filter selects, in one transaction. A selected
// row that others depend on, which were not selected, is kept with its owner:
// the street of a remaining house number or geo object, and the house number
// a remaining geo object is at.
//
// It returns ErrNoSource for the zero filter, and an error wrapping
// ErrNotFound for an unknown collector or ErrRunActive for one that is
// running, whose run would bring the rows back.
func (ts *TransferStore) Delete(ctx context.Context, opts domain.DeleteOptions) (domain.DeleteResult, error) {
	if opts.Filter.IsZero() {
		return domain.DeleteResult{}, domain.ErrNoSource
	}

	result := domain.DeleteResult{DryRun: opts.DryRun}
	q := sourceQueries(opts.Filter)

	// Dependants first, so that rows only they needed can go too.
	steps := []struct {
		table, unused string
		stats         *domain.DeleteEntityStats
	}{
		{tableGeoObjects, "true", &result.GeoObjects},
		{"house_numbers", houseNumberUnused, &result.HouseNumbers},
		{"streets", streetUnused, &result.Streets},
	}

	err := pgx.BeginFunc(ctx, ts.db, func(tx pgx.Tx) error {
		if err := lockIdleCollectors(ctx, tx, opts.Filter.Collectors); err != nil {
			return err
		}

		for _, step := range steps {
			var err error
			if *step.stats, err = deleteSelected(ctx, tx, step.table, step.unused, q); err != nil {
				return fmt.Errorf("delete %s: %w", step.table, err)
			}
		}

		if opts.DryRun {
			return errDryRun
		}

		return nil
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return domain.DeleteResult{}, err
	}

	return result, nil
}

// lockIdleCollectors locks the collectors with the given IDs, which keeps
// runs of them from starting until tx ends. It fails if one is unknown or
// running.
func lockIdleCollectors(ctx context.Context, tx pgx.Tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}

	// Ordered, so two deletions can't deadlock.
	found, err := queryColumn[string](ctx, tx, "SELECT id FROM collectors WHERE id = ANY($1) ORDER BY id FOR UPDATE", ids)
	if err != nil {
		return fmt.Errorf("lock collectors: %w", err)
	}

	for _, id := range ids {
		if !slices.Contains(found, id) {
			return fmt.Errorf("collector %q: %w", id, domain.ErrNotFound)
		}
	}

	running, err := queryColumn[string](ctx, tx,
		"SELECT collector_id FROM collector_runs WHERE collector_id = ANY($1) AND status = $2 ORDER BY collector_id",
		ids, domain.RunRunning)
	if err != nil {
		return fmt.Errorf("look for active runs: %w", err)
	}

	if len(running) > 0 {
		return fmt.Errorf("collector %q: %w", running[0], domain.ErrRunActive)
	}

	return nil
}

// deleteSelected deletes the rows of table that q selects and that meet
// unused, and counts the selected ones it kept.
func deleteSelected(ctx context.Context, tx pgx.Tx, table, unused string, q exportQueries) (domain.DeleteEntityStats, error) {
	var selected int

	// Locked in a statement of its own: once it holds the rows nobody can
	// attach others to them, and the DELETE, which sees what was committed
	// until then, can't cascade to a row added meanwhile.
	err := tx.QueryRow(ctx, "SELECT count(*) FROM (SELECT 1 FROM "+table+q.where(q.cond)+" FOR UPDATE) AS selected",
		q.args).Scan(&selected)
	if err != nil {
		return domain.DeleteEntityStats{}, err
	}

	tag, err := tx.Exec(ctx, "DELETE FROM "+table+q.where(q.cond)+" AND "+unused, q.args)
	if err != nil {
		return domain.DeleteEntityStats{}, err
	}

	deleted := int(tag.RowsAffected())

	return domain.DeleteEntityStats{Deleted: deleted, Kept: selected - deleted}, nil
}
