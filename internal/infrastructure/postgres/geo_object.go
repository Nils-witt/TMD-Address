package postgres

import (
	"context"
	"errors"
	"strings"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Names of the unique indexes on geo_objects.
const (
	geoObjectsExternalIDKey = "geo_objects_external_id_key"
	geoObjectsGroupNameKey  = "geo_objects_group_name_name_key"
)

// geoObjectWriteError maps a constraint violation from writing a geo object
// to the matching domain error and returns other errors unchanged.
func geoObjectWriteError(err error) error {
	switch {
	case isForeignKeyViolation(err):
		return domain.ErrStreetNotFound
	case isUniqueViolation(err):
		if pgError(err, uniqueViolation).ConstraintName == geoObjectsGroupNameKey {
			return domain.ErrNameTaken
		}

		return domain.ErrExternalIDTaken
	}

	return err
}

// geoObjectColumns lists the columns of a GeoObject, for SELECT and
// RETURNING.
const geoObjectColumns = "id, name, group_name, street_id, house_number_id, latitude, longitude, external_id, collector_id"

// GeoObjectStore reads and writes geo objects.
type GeoObjectStore struct {
	db *pgxpool.Pool
}

// NewGeoObjectStore returns a GeoObjectStore backed by db.
func NewGeoObjectStore(db *pgxpool.Pool) *GeoObjectStore {
	return &GeoObjectStore{db: db}
}

// insertGeoObject inserts g as a manual geo object and returns it as stored.
func insertGeoObject(ctx context.Context, q querier, g domain.GeoObject) (domain.GeoObject, error) {
	out, err := queryOne[domain.GeoObject](ctx, q, `INSERT INTO geo_objects
		(name, group_name, street_id, house_number_id, latitude, longitude, external_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+geoObjectColumns,
		g.Name, g.Group, g.StreetID, g.HouseNumberID, g.Latitude, g.Longitude, g.ExternalID)

	return out, geoObjectWriteError(err)
}

// Create inserts g and returns it with its generated ID. It returns
// ErrStreetNotFound, ErrHouseNumberNotFound or ErrHouseNumberNotOnStreet if
// the references are invalid, and ErrNameTaken or ErrExternalIDTaken if
// another geo object already has g's name in its group or g's external ID.
func (st *GeoObjectStore) Create(ctx context.Context, g domain.GeoObject) (domain.GeoObject, error) {
	var out domain.GeoObject

	err := pgx.BeginFunc(ctx, st.db, func(tx pgx.Tx) error {
		if err := checkHouseNumberOnStreet(ctx, tx, g); err != nil {
			return err
		}

		var err error

		out, err = insertGeoObject(ctx, tx, g)

		return err
	})
	if err != nil {
		return domain.GeoObject{}, err
	}

	return out, nil
}

// escapeLike escapes the LIKE wildcards in s, using backslash as the escape
// character.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// List returns the geo objects matching filter, ordered by ID.
func (st *GeoObjectStore) List(ctx context.Context, filter domain.GeoObjectFilter) ([]domain.GeoObject, error) {
	var c conds

	if filter.Name != "" {
		c.add("name ILIKE " + c.arg("%"+filter.Name+"%"))
	}

	if filter.Group != "" {
		c.add("group_name ILIKE " + c.arg(filter.Group))
	}

	if filter.StreetID != nil {
		c.add("street_id = " + c.arg(*filter.StreetID))
	}

	if filter.HouseNumberID != nil {
		c.add("house_number_id = " + c.arg(*filter.HouseNumberID))
	}

	if filter.ExternalID != "" {
		c.add("external_id = " + c.arg(filter.ExternalID))
	}

	if filter.ExternalIDPrefix != "" {
		c.add("external_id LIKE " + c.arg(escapeLike(filter.ExternalIDPrefix)+"%") + ` ESCAPE '\'`)
	}

	return queryAll[domain.GeoObject](ctx, st.db, "SELECT "+geoObjectColumns+" FROM geo_objects"+c.where()+" ORDER BY id", c.args...)
}

// Get returns the geo object with the given ID, or ErrNotFound.
func (st *GeoObjectStore) Get(ctx context.Context, id uuid.UUID) (domain.GeoObject, error) {
	return queryOne[domain.GeoObject](ctx, st.db, "SELECT "+geoObjectColumns+" FROM geo_objects WHERE id = $1", id)
}

// Update replaces the geo object with the given ID. A nil ExternalID keeps
// the stored one. It returns ErrNotFound if it does not exist, and the same
// reference and conflict errors as Create.
func (st *GeoObjectStore) Update(ctx context.Context, id uuid.UUID, g domain.GeoObject) (domain.GeoObject, error) {
	var out domain.GeoObject

	err := pgx.BeginFunc(ctx, st.db, func(tx pgx.Tx) error {
		if err := checkHouseNumberOnStreet(ctx, tx, g); err != nil {
			return err
		}

		var err error

		out, err = queryOne[domain.GeoObject](ctx, tx, `UPDATE geo_objects
			SET name = $2, group_name = $3, street_id = $4, house_number_id = $5, latitude = $6, longitude = $7,
				external_id = COALESCE($8, external_id)
			WHERE id = $1 AND `+manualRow+` RETURNING `+geoObjectColumns,
			id, g.Name, g.Group, g.StreetID, g.HouseNumberID, g.Latitude, g.Longitude, g.ExternalID)
		if errors.Is(err, domain.ErrNotFound) {
			return refusal(ctx, tx, "geo object", nil, "geo_objects", "id = $1", id)
		}

		return geoObjectWriteError(err)
	})
	if err != nil {
		return domain.GeoObject{}, err
	}

	return out, nil
}

// GetByExternalID returns the geo object with the given external ID, or
// ErrNotFound.
func (st *GeoObjectStore) GetByExternalID(ctx context.Context, externalID string) (domain.GeoObject, error) {
	return queryOne[domain.GeoObject](ctx, st.db, "SELECT "+geoObjectColumns+" FROM geo_objects WHERE external_id = $1", externalID)
}

// UpsertByExternalID creates the geo object with the given external ID, or
// replaces it if it exists, keeping its ID. It reports whether the object was
// created and returns the same reference errors as Create, and ErrNameTaken
// if another geo object already has g's name in its group.
func (st *GeoObjectStore) UpsertByExternalID(
	ctx context.Context,
	externalID string,
	g domain.GeoObject,
) (domain.GeoObject, bool, error) {
	g.ExternalID = &externalID

	var (
		out     domain.GeoObject
		created bool
	)

	err := pgx.BeginFunc(ctx, st.db, func(tx pgx.Tx) error {
		if err := checkHouseNumberOnStreet(ctx, tx, g); err != nil {
			return err
		}

		var (
			id          uuid.UUID
			collectorID *string
		)

		err := tx.QueryRow(ctx, "SELECT id, collector_id FROM geo_objects WHERE external_id = $1 FOR UPDATE",
			externalID).Scan(&id, &collectorID)

		switch {
		case err == nil && collectorID != nil:
			return domain.NewOwnedByCollectorError([]string{*collectorID}, "the geo object belongs to %s; only its runs can change it")
		case errors.Is(err, pgx.ErrNoRows):
			created = true
			out, err = insertGeoObject(ctx, tx, g)

			return err
		case err != nil:
			return err
		}

		out, err = queryOne[domain.GeoObject](ctx, tx, `UPDATE geo_objects
			SET name = $2, group_name = $3, street_id = $4, house_number_id = $5, latitude = $6, longitude = $7
			WHERE id = $1 RETURNING `+geoObjectColumns,
			id, g.Name, g.Group, g.StreetID, g.HouseNumberID, g.Latitude, g.Longitude)

		return geoObjectWriteError(err)
	})
	if err != nil {
		return domain.GeoObject{}, false, err
	}

	return out, created, nil
}

// DeleteByExternalID removes the geo object with the given external ID. It
// returns ErrNotFound if there is none, and an error matching
// ErrOwnedByCollector if a collector owns it.
func (st *GeoObjectStore) DeleteByExternalID(ctx context.Context, externalID string) error {
	return st.deleteOne(ctx, "external_id = $1", externalID)
}

// Delete removes the geo object with the given ID. It returns ErrNotFound if
// there is none, and an error matching ErrOwnedByCollector if a collector
// owns it.
func (st *GeoObjectStore) Delete(ctx context.Context, id uuid.UUID) error {
	return st.deleteOne(ctx, "id = $1", id)
}

// deleteOne deletes the manual geo object matching cond, which takes arg as
// $1.
func (st *GeoObjectStore) deleteOne(ctx context.Context, cond string, arg any) error {
	err := execOne(ctx, st.db, "DELETE FROM geo_objects WHERE "+cond+" AND "+manualRow, arg)
	if errors.Is(err, domain.ErrNotFound) {
		return refusal(ctx, st.db, "geo object", nil, "geo_objects", cond, arg)
	}

	return err
}

// DeleteMany removes every geo object named by refs and returns how many it
// removed. Refs that match no geo object are skipped, so a repeated call is
// harmless. If a collector owns any of them, none is removed and the error
// matches ErrOwnedByCollector.
func (st *GeoObjectStore) DeleteMany(ctx context.Context, refs domain.GeoObjectRefs) (int64, error) {
	var deleted int64

	ids, externalIDs := refs.IDs, refs.ExternalIDs
	if ids == nil {
		ids = []uuid.UUID{}
	}

	if externalIDs == nil {
		externalIDs = []string{}
	}

	const named = "(id = ANY($1) OR external_id = ANY($2))"

	err := pgx.BeginFunc(ctx, st.db, func(tx pgx.Tx) error {
		owners, err := queryColumn[string](ctx, tx, "SELECT DISTINCT collector_id FROM geo_objects WHERE "+named+
			" AND collector_id IS NOT NULL ORDER BY collector_id", ids, externalIDs)
		if err != nil {
			return err
		}

		if len(owners) > 0 {
			return domain.NewOwnedByCollectorError(owners, "some of the geo objects belong to %s; only its runs can change them")
		}

		tag, err := tx.Exec(ctx, "DELETE FROM geo_objects WHERE "+named, ids, externalIDs)
		deleted = tag.RowsAffected()

		return err
	})

	return deleted, err
}

// checkHouseNumberOnStreet verifies that g's house number, if any, exists and
// lies on g's street. It must run inside tx: the row is locked FOR SHARE until
// tx ends, so the house number cannot move to another street before g is
// written.
func checkHouseNumberOnStreet(ctx context.Context, tx pgx.Tx, g domain.GeoObject) error {
	if g.HouseNumberID == nil {
		return nil
	}

	var streetID uuid.UUID

	err := tx.QueryRow(ctx, "SELECT street_id FROM house_numbers WHERE id = $1 FOR SHARE", *g.HouseNumberID).Scan(&streetID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrHouseNumberNotFound
	}

	if err != nil {
		return err
	}

	if streetID != g.StreetID {
		return domain.ErrHouseNumberNotOnStreet
	}

	return nil
}
