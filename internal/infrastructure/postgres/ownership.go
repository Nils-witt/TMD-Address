package postgres

import (
	"context"
	"slices"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
)

// Conditions that keep API writes off collectors' rows. Writes add them to
// their WHERE clause, so the common case stays a single statement; only a
// write that matched nothing looks up why (see refusal).
const (
	manualRow = "collector_id IS NULL"

	streetWithoutOwnedRows = "NOT EXISTS (SELECT 1 FROM house_numbers h WHERE h.street_id = streets.id AND h.collector_id IS NOT NULL)" +
		" AND NOT EXISTS (SELECT 1 FROM geo_objects g WHERE g.street_id = streets.id AND g.collector_id IS NOT NULL)"

	houseNumberWithoutOwnedGeoObjects = "NOT EXISTS (SELECT 1 FROM geo_objects g " +
		"WHERE g.house_number_id = house_numbers.id AND g.collector_id IS NOT NULL)"
)

// dependants names rows that would change if a row went away.
type dependants struct {
	table, column string
}

// refusal explains why a guarded write of the row of table matching cond
// changed nothing: ErrNotFound if there is no such row, an
// OwnedByCollectorError if a collector owns it or, for a delete, rows in
// deps that it would change. If none of these hold anymore, the row went
// away or changed meanwhile, which also counts as not found. cond takes arg
// as $1.
func refusal(ctx context.Context, q querier, what string, deps []dependants, table, cond string, arg any) error {
	var (
		id          uuid.UUID
		collectorID *string
	)

	err := q.QueryRow(ctx, "SELECT id, collector_id FROM "+table+" WHERE "+cond+" LIMIT 1", arg).Scan(&id, &collectorID)
	if err != nil {
		return notFound(err)
	}

	if collectorID != nil {
		return domain.NewOwnedByCollectorError([]string{*collectorID}, "the "+what+" belongs to %s; only its runs can change it")
	}

	var owners []string

	for _, d := range deps {
		found, err := queryColumn[string](ctx, q, "SELECT DISTINCT collector_id FROM "+d.table+
			" WHERE "+d.column+" = $1 AND collector_id IS NOT NULL ORDER BY collector_id", id)
		if err != nil {
			return err
		}

		for _, id := range found {
			if !slices.Contains(owners, id) {
				owners = append(owners, id)
			}
		}
	}

	if len(owners) > 0 {
		return domain.NewOwnedByCollectorError(owners, "rows of %s depend on the "+what+"; deleting it would change them")
	}

	return domain.ErrNotFound
}
