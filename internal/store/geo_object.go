package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// GeoObject is a named, grouped point at a street and optionally one of its
// house numbers. Its coordinates are its own and need not match those of the
// street or house number. Its name is unique within its group.
type GeoObject struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Group is stored as group_name because GROUP is an SQL keyword.
	Group    string    `json:"group" db:"group_name"`
	StreetID uuid.UUID `json:"streetId"`
	// HouseNumberID, when set, must reference a house number on StreetID.
	HouseNumberID *uuid.UUID `json:"houseNumberId,omitempty"`
	Latitude      float64    `json:"latitude"`
	Longitude     float64    `json:"longitude"`
	// ExternalID, when set, identifies the object in another system that
	// keeps it in sync, such as a tileserve-go instance. It is unique.
	ExternalID *string `json:"externalId,omitempty"`
	// CollectorID, when set, names the collector that owns the geo object;
	// only that collector's runs may change it.
	CollectorID *string `json:"collectorId,omitempty"`
}

// maxExternalIDLength bounds GeoObject.ExternalID.
const maxExternalIDLength = 255

// Validate reports whether g has all required fields and valid coordinates.
// Whether the referenced street and house number exist is checked on write.
func (g GeoObject) Validate() error {
	if g.Name == "" || g.Group == "" {
		return errors.New("name and group are required")
	}

	if g.StreetID == uuid.Nil {
		return errors.New("streetId is required")
	}

	if g.HouseNumberID != nil && *g.HouseNumberID == uuid.Nil {
		return errors.New("houseNumberId must be omitted or a valid id")
	}

	if g.Latitude < -90 || g.Latitude > 90 {
		return errors.New("latitude must be between -90 and 90")
	}

	if g.Longitude < -180 || g.Longitude > 180 {
		return errors.New("longitude must be between -180 and 180")
	}

	return g.ValidateExternalID()
}

// ValidateExternalID reports whether g's ExternalID is nil or 1 to 255 bytes
// long.
func (g GeoObject) ValidateExternalID() error {
	if g.ExternalID != nil && (*g.ExternalID == "" || len(*g.ExternalID) > maxExternalIDLength) {
		return errors.New("externalId must be omitted or 1 to 255 characters long")
	}

	return nil
}

var (
	// ErrHouseNumberNotFound is returned when a geo object references a house
	// number that does not exist.
	ErrHouseNumberNotFound = errors.New("referenced house number does not exist")

	// ErrHouseNumberNotOnStreet is returned when a geo object references a
	// house number that belongs to a different street than its streetId.
	ErrHouseNumberNotOnStreet = errors.New("referenced house number is not on the referenced street")

	// ErrExternalIDTaken is returned when a geo object's external ID is
	// already used by another geo object.
	ErrExternalIDTaken = errors.New("externalId is already used by another geo object")

	// ErrNameTaken is returned when another geo object in the same group
	// already has the geo object's name.
	ErrNameTaken = errors.New("name is already used by another geo object in this group")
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
		return ErrStreetNotFound
	case isUniqueViolation(err):
		if pgError(err, uniqueViolation).ConstraintName == geoObjectsGroupNameKey {
			return ErrNameTaken
		}

		return ErrExternalIDTaken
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
func insertGeoObject(ctx context.Context, q querier, g GeoObject) (GeoObject, error) {
	out, err := queryOne[GeoObject](ctx, q, `INSERT INTO geo_objects
		(name, group_name, street_id, house_number_id, latitude, longitude, external_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+geoObjectColumns,
		g.Name, g.Group, g.StreetID, g.HouseNumberID, g.Latitude, g.Longitude, g.ExternalID)

	return out, geoObjectWriteError(err)
}

// Create inserts g and returns it with its generated ID. It returns
// ErrStreetNotFound, ErrHouseNumberNotFound or ErrHouseNumberNotOnStreet if
// the references are invalid, and ErrNameTaken or ErrExternalIDTaken if
// another geo object already has g's name in its group or g's external ID.
func (st *GeoObjectStore) Create(ctx context.Context, g GeoObject) (GeoObject, error) {
	var out GeoObject

	err := pgx.BeginFunc(ctx, st.db, func(tx pgx.Tx) error {
		if err := checkHouseNumberOnStreet(ctx, tx, g); err != nil {
			return err
		}

		var err error

		out, err = insertGeoObject(ctx, tx, g)

		return err
	})
	if err != nil {
		return GeoObject{}, err
	}

	return out, nil
}

// escapeLike escapes the LIKE wildcards in s, using backslash as the escape
// character.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// GeoObjectFilter narrows List results. Nil and empty fields are ignored.
// Name matches as a substring and Group in full, both case-insensitively.
// ExternalID matches in full and ExternalIDPrefix as a prefix, both
// case-sensitively.
type GeoObjectFilter struct {
	Name             string
	Group            string
	StreetID         *uuid.UUID
	HouseNumberID    *uuid.UUID
	ExternalID       string
	ExternalIDPrefix string
}

// List returns the geo objects matching filter, ordered by ID.
func (st *GeoObjectStore) List(ctx context.Context, filter GeoObjectFilter) ([]GeoObject, error) {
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

	return queryAll[GeoObject](ctx, st.db, "SELECT "+geoObjectColumns+" FROM geo_objects"+c.where()+" ORDER BY id", c.args...)
}

// Get returns the geo object with the given ID, or ErrNotFound.
func (st *GeoObjectStore) Get(ctx context.Context, id uuid.UUID) (GeoObject, error) {
	return queryOne[GeoObject](ctx, st.db, "SELECT "+geoObjectColumns+" FROM geo_objects WHERE id = $1", id)
}

// Update replaces the geo object with the given ID. A nil ExternalID keeps
// the stored one. It returns ErrNotFound if it does not exist, and the same
// reference and conflict errors as Create.
func (st *GeoObjectStore) Update(ctx context.Context, id uuid.UUID, g GeoObject) (GeoObject, error) {
	var out GeoObject

	err := pgx.BeginFunc(ctx, st.db, func(tx pgx.Tx) error {
		if err := checkHouseNumberOnStreet(ctx, tx, g); err != nil {
			return err
		}

		var err error

		out, err = queryOne[GeoObject](ctx, tx, `UPDATE geo_objects
			SET name = $2, group_name = $3, street_id = $4, house_number_id = $5, latitude = $6, longitude = $7,
				external_id = COALESCE($8, external_id)
			WHERE id = $1 AND `+manualRow+` RETURNING `+geoObjectColumns,
			id, g.Name, g.Group, g.StreetID, g.HouseNumberID, g.Latitude, g.Longitude, g.ExternalID)
		if errors.Is(err, ErrNotFound) {
			return refusal(ctx, tx, "geo object", nil, "geo_objects", "id = $1", id)
		}

		return geoObjectWriteError(err)
	})
	if err != nil {
		return GeoObject{}, err
	}

	return out, nil
}

// GetByExternalID returns the geo object with the given external ID, or
// ErrNotFound.
func (st *GeoObjectStore) GetByExternalID(ctx context.Context, externalID string) (GeoObject, error) {
	return queryOne[GeoObject](ctx, st.db, "SELECT "+geoObjectColumns+" FROM geo_objects WHERE external_id = $1", externalID)
}

// UpsertByExternalID creates the geo object with the given external ID, or
// replaces it if it exists, keeping its ID. It reports whether the object was
// created and returns the same reference errors as Create, and ErrNameTaken
// if another geo object already has g's name in its group.
func (st *GeoObjectStore) UpsertByExternalID(
	ctx context.Context,
	externalID string,
	g GeoObject,
) (GeoObject, bool, error) {
	g.ExternalID = &externalID

	var (
		out     GeoObject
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
			return ownedBy([]string{*collectorID}, "the geo object belongs to %s; only its runs can change it")
		case errors.Is(err, pgx.ErrNoRows):
			created = true
			out, err = insertGeoObject(ctx, tx, g)

			return err
		case err != nil:
			return err
		}

		out, err = queryOne[GeoObject](ctx, tx, `UPDATE geo_objects
			SET name = $2, group_name = $3, street_id = $4, house_number_id = $5, latitude = $6, longitude = $7
			WHERE id = $1 RETURNING `+geoObjectColumns,
			id, g.Name, g.Group, g.StreetID, g.HouseNumberID, g.Latitude, g.Longitude)

		return geoObjectWriteError(err)
	})
	if err != nil {
		return GeoObject{}, false, err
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
	if errors.Is(err, ErrNotFound) {
		return refusal(ctx, st.db, "geo object", nil, "geo_objects", cond, arg)
	}

	return err
}

// MaxBulkDeleteGeoObjects caps the IDs plus external IDs of one
// GeoObjectRefs, keeping the DELETE well below PostgreSQL's limit of 65535
// bind parameters.
const MaxBulkDeleteGeoObjects = 10000

// GeoObjectRefs names geo objects by ID, by external ID, or both.
type GeoObjectRefs struct {
	IDs         []uuid.UUID `json:"ids"`
	ExternalIDs []string    `json:"externalIds"`
}

// Validate reports whether r names between 1 and MaxBulkDeleteGeoObjects geo
// objects with valid IDs and external IDs.
func (r GeoObjectRefs) Validate() error {
	total := len(r.IDs) + len(r.ExternalIDs)
	if total == 0 {
		return errors.New("at least one id or externalId is required")
	}

	if total > MaxBulkDeleteGeoObjects {
		return fmt.Errorf("at most %d ids and externalIds are allowed", MaxBulkDeleteGeoObjects)
	}

	for i, id := range r.IDs {
		if id == uuid.Nil {
			return fmt.Errorf("ids[%d] must be a valid id", i)
		}
	}

	for i, externalID := range r.ExternalIDs {
		if err := (GeoObject{ExternalID: &externalID}).ValidateExternalID(); err != nil {
			return fmt.Errorf("externalIds[%d]: %w", i, err)
		}
	}

	return nil
}

// DeleteMany removes every geo object named by refs and returns how many it
// removed. Refs that match no geo object are skipped, so a repeated call is
// harmless. If a collector owns any of them, none is removed and the error
// matches ErrOwnedByCollector.
func (st *GeoObjectStore) DeleteMany(ctx context.Context, refs GeoObjectRefs) (int64, error) {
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
			return ownedBy(owners, "some of the geo objects belong to %s; only its runs can change them")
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
func checkHouseNumberOnStreet(ctx context.Context, tx pgx.Tx, g GeoObject) error {
	if g.HouseNumberID == nil {
		return nil
	}

	var streetID uuid.UUID

	err := tx.QueryRow(ctx, "SELECT street_id FROM house_numbers WHERE id = $1 FOR SHARE", *g.HouseNumberID).Scan(&streetID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrHouseNumberNotFound
	}

	if err != nil {
		return err
	}

	if streetID != g.StreetID {
		return ErrHouseNumberNotOnStreet
	}

	return nil
}
