// Package postgres persists streets, house numbers, geo objects, collectors
// and back-channel logouts in PostgreSQL with pgx, and applies the schema's
// goose migrations. The API tokens' tables belong to tmd-kit tokens.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// argLimit names the row limit in queries that take pgx.NamedArgs.
const argLimit = "limit"

// tableGeoObjects is the table of the geo objects.
const tableGeoObjects = "geo_objects"

// Open connects to the PostgreSQL database at dsn and verifies the
// connection.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}

	// Bounded so a traffic spike can't open unlimited connections.
	cfg.MaxConns = 25
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 30 * time.Minute

	// The queries here are short. PostgreSQL overestimates some of them, such
	// as the suggestions with their visibility check, and would spend about
	// 100 ms compiling what then runs in 5 ms.
	if _, ok := cfg.ConnConfig.RuntimeParams["jit"]; !ok {
		cfg.ConnConfig.RuntimeParams["jit"] = "off"
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return pool, nil
}

// querier is what the pool and a transaction share, so a helper can run
// inside a caller's transaction or on its own.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// queryAll scans every row into a T by column name (the fields' db tags). The
// result is never nil, so an empty list encodes as [] in JSON.
func queryAll[T any](ctx context.Context, q querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}

	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[T])
	if out == nil && err == nil {
		out = []T{}
	}

	return out, err
}

// queryAllLax is queryAll for queries that leave some of T's fields out,
// which keep their zero value.
func queryAllLax[T any](ctx context.Context, q querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}

	out, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[T])
	if out == nil && err == nil {
		out = []T{}
	}

	return out, err
}

// queryOne is queryAll for one row. No row is ErrNotFound.
func queryOne[T any](ctx context.Context, q querier, sql string, args ...any) (T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}

	out, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[T])

	return out, notFound(err)
}

// queryColumn collects a single-column result. Like queryAll it never returns
// a nil slice.
func queryColumn[T any](ctx context.Context, q querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}

	out, err := pgx.CollectRows(rows, pgx.RowTo[T])
	if out == nil && err == nil {
		out = []T{}
	}

	return out, err
}

// execOne runs a write that must change a row: none is ErrNotFound.
func execOne(ctx context.Context, q querier, sql string, args ...any) error {
	tag, err := q.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}

	return nil
}

// notFound maps pgx.ErrNoRows to ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}

	return err
}

// PostgreSQL error codes the store maps to its own errors.
const (
	foreignKeyViolation = "23503"
	uniqueViolation     = "23505"
)

// pgError returns the PostgreSQL error with code in err's chain, or nil.
func pgError(err error, code string) *pgconn.PgError {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == code {
		return pgErr
	}

	return nil
}

func isUniqueViolation(err error) bool { return pgError(err, uniqueViolation) != nil }

func isForeignKeyViolation(err error) bool { return pgError(err, foreignKeyViolation) != nil }

// conds builds a WHERE clause from optional conditions, numbering the
// placeholders of their arguments.
type conds struct {
	list []string
	args []any
}

// arg records v and returns its placeholder.
func (c *conds) arg(v any) string {
	c.args = append(c.args, v)
	return "$" + strconv.Itoa(len(c.args))
}

func (c *conds) add(cond string) {
	c.list = append(c.list, cond)
}

// where returns " WHERE ..." or nothing without conditions.
func (c *conds) where() string {
	if len(c.list) == 0 {
		return ""
	}

	return " WHERE " + strings.Join(c.list, " AND ")
}

// updateColumns sets the columns of changes on the row of table with the
// given ID. The columns are set in sorted order, so equal changes always make
// the same statement.
func updateColumns(ctx context.Context, q querier, table string, id any, changes map[string]any) error {
	if len(changes) == 0 {
		return nil
	}

	var c conds

	cols := make([]string, 0, len(changes))
	for col := range changes {
		cols = append(cols, col)
	}

	slices.Sort(cols)

	sets := make([]string, len(cols))
	for i, col := range cols {
		sets[i] = col + " = " + c.arg(changes[col])
	}

	_, err := q.Exec(ctx, "UPDATE "+table+" SET "+strings.Join(sets, ", ")+" WHERE id = "+c.arg(id), c.args...)

	return err
}

// copyRows inserts rows into table with COPY, by far the cheapest way to
// write many rows. The callers generate the IDs, since COPY returns none.
func copyRows(ctx context.Context, tx pgx.Tx, table string, columns []string, rows [][]any) error {
	if len(rows) == 0 {
		return nil
	}

	_, err := tx.CopyFrom(ctx, pgx.Identifier{table}, columns, pgx.CopyFromRows(rows))

	return err
}

// copyStreets inserts streets, setting their IDs.
func copyStreets(ctx context.Context, tx pgx.Tx, streets []domain.Street) error {
	rows := make([][]any, len(streets))

	for i := range streets {
		st := &streets[i]
		st.ID = uuid.New()
		rows[i] = []any{st.ID, st.City, st.District, st.Name, st.Country, st.Latitude, st.Longitude, st.CollectorID, st.ExternalID}
	}

	return copyRows(ctx, tx, "streets", strings.Split(streetColumns, ", "), rows)
}

// copyHouseNumbers inserts house numbers, setting their IDs.
func copyHouseNumbers(ctx context.Context, tx pgx.Tx, numbers []domain.HouseNumber) error {
	rows := make([][]any, len(numbers))

	for i := range numbers {
		h := &numbers[i]
		h.ID = uuid.New()
		rows[i] = []any{
			h.ID, h.StreetID, h.Number, h.NumberAddition, h.Postcode, h.Latitude, h.Longitude, h.CollectorID, h.ExternalID,
		}
	}

	return copyRows(ctx, tx, "house_numbers", strings.Split(houseNumberColumns, ", "), rows)
}

// copyGeoObjects inserts geo objects, setting their IDs.
func copyGeoObjects(ctx context.Context, tx pgx.Tx, objects []domain.GeoObject) error {
	rows := make([][]any, len(objects))

	for i := range objects {
		g := &objects[i]
		g.ID = uuid.New()
		rows[i] = []any{
			g.ID, g.Name, g.Group, g.StreetID, g.HouseNumberID, g.Latitude, g.Longitude, g.ExternalID, g.CollectorID,
		}
	}

	return copyRows(ctx, tx, "geo_objects", strings.Split(geoObjectColumns, ", "), rows)
}
