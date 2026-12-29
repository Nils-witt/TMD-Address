package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"nilswitt.dev/tmd-address/internal/domain"
)

// notHidden is the condition that the row aliased alias belongs to no hidden
// collector. The subquery does not depend on the row, so PostgreSQL runs it
// once per query, and an ordered index scan stays usable, which the
// nearest-neighbour queries need; an anti-join could cost them their index.
func notHidden(alias string) string {
	return "(" + alias + ".collector_id IS NULL OR " +
		alias + ".collector_id <> ALL (ARRAY(SELECT collector_id FROM hidden_collectors)))"
}

// streetNotHidden is the condition that lookups may show the street aliased
// alias. A hidden collector's street stays while it has a house number or geo
// object of someone else, which could not be found without it.
func streetNotHidden(alias string) string {
	return "(" + notHidden(alias) +
		" OR EXISTS (SELECT 1 FROM house_numbers vh WHERE vh.street_id = " + alias + ".id AND " + notHidden("vh") + ")" +
		" OR EXISTS (SELECT 1 FROM geo_objects vg WHERE vg.street_id = " + alias + ".id AND " + notHidden("vg") + "))"
}

// SetHidden hides the rows of the collector from lookups, or shows them again,
// and returns the updated collector. The rows themselves don't change, and
// runs keep them current meanwhile. It returns ErrNotFound for an unknown
// collector.
func (cs *CollectorStore) SetHidden(ctx context.Context, id string, hidden bool) (domain.Collector, error) {
	var c domain.Collector

	err := pgx.BeginFunc(ctx, cs.db, func(tx pgx.Tx) error {
		if _, err := getCollector(ctx, tx, id, "FOR UPDATE"); err != nil {
			return err
		}

		query := "DELETE FROM hidden_collectors WHERE collector_id = $1"
		if hidden {
			query = "INSERT INTO hidden_collectors (collector_id) VALUES ($1) ON CONFLICT DO NOTHING"
		}

		if _, err := tx.Exec(ctx, query, id); err != nil {
			return fmt.Errorf("set visibility of collector %s: %w", id, err)
		}

		var err error

		c, err = queryOne[domain.Collector](ctx, tx,
			"UPDATE collectors SET updated_at = $1 WHERE id = $2 RETURNING "+collectorColumns, time.Now(), id)

		return err
	})
	if err != nil {
		return domain.Collector{}, err
	}

	return c, nil
}
