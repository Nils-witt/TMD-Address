package postgres

import (
	"context"
	"errors"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Names of the unique indexes on house_numbers.
const (
	houseNumbersStreetNumberKey = "house_numbers_street_number_key"
	houseNumbersExternalIDKey   = "house_numbers_external_id_key"
)

// houseNumberColumns lists the columns of a HouseNumber, for SELECT and
// RETURNING.
const houseNumberColumns = "id, street_id, number, number_addition, postcode, latitude, longitude, collector_id, external_id"

// houseNumberWriteError maps a constraint violation from writing a house
// number to the matching domain error and returns other errors unchanged.
func houseNumberWriteError(err error) error {
	switch {
	case isForeignKeyViolation(err):
		return domain.ErrStreetNotFound
	case isUniqueViolation(err):
		return domain.ErrHouseNumberAlreadyExists
	}

	return err
}

// HouseNumberStore reads and writes house numbers.
type HouseNumberStore struct {
	db *pgxpool.Pool
}

// NewHouseNumberStore returns a HouseNumberStore backed by db.
func NewHouseNumberStore(db *pgxpool.Pool) *HouseNumberStore {
	return &HouseNumberStore{db: db}
}

// Create inserts h as a manual house number and returns it with its
// generated ID. It returns ErrStreetNotFound if StreetID is unknown and
// ErrHouseNumberAlreadyExists if the street already has h's number.
func (st *HouseNumberStore) Create(ctx context.Context, h domain.HouseNumber) (domain.HouseNumber, error) {
	out, err := queryOne[domain.HouseNumber](ctx, st.db, `INSERT INTO house_numbers
		(street_id, number, number_addition, postcode, latitude, longitude)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+houseNumberColumns,
		h.StreetID, h.Number, h.NumberAddition, h.Postcode, h.Latitude, h.Longitude)
	if err != nil {
		return domain.HouseNumber{}, houseNumberWriteError(err)
	}

	return out, nil
}

// hasStreetFields reports whether f filters on columns of the streets table.
func hasStreetFields(f domain.HouseNumberFilter) bool {
	return f.StreetName != "" || f.City != "" || f.District != "" || f.Country != ""
}

// List returns the house numbers matching filter, ordered by ID.
func (st *HouseNumberStore) List(ctx context.Context, filter domain.HouseNumberFilter) ([]domain.HouseNumber, error) {
	var c conds

	if filter.StreetID != nil {
		c.add("h.street_id = " + c.arg(*filter.StreetID))
	}

	if filter.Number != nil {
		c.add("h.number = " + c.arg(*filter.Number))
	}

	if filter.Postcode != "" {
		c.add("h.postcode ILIKE " + c.arg(filter.Postcode+"%"))
	}

	if filter.StreetName != "" {
		c.add("s.name ILIKE " + c.arg("%"+filter.StreetName+"%"))
	}

	if filter.City != "" {
		c.add("s.city ILIKE " + c.arg(filter.City))
	}

	if filter.District != "" {
		c.add("s.district ILIKE " + c.arg(filter.District))
	}

	if filter.Country != "" {
		c.add("s.country ILIKE " + c.arg(filter.Country))
	}

	join := ""
	if hasStreetFields(filter) {
		join = " JOIN streets s ON s.id = h.street_id"
	}

	return queryAll[domain.HouseNumber](ctx, st.db, `SELECT h.id, h.street_id, h.number, h.number_addition, h.postcode,
		h.latitude, h.longitude, h.collector_id, h.external_id
		FROM house_numbers h`+join+c.where()+" ORDER BY h.id", c.args...)
}

// Get returns the house number with the given ID, or ErrNotFound.
func (st *HouseNumberStore) Get(ctx context.Context, id uuid.UUID) (domain.HouseNumber, error) {
	return queryOne[domain.HouseNumber](ctx, st.db, "SELECT "+houseNumberColumns+" FROM house_numbers WHERE id = $1", id)
}

// Update replaces the house number with the given ID, except for its
// collector and external ID. It returns ErrNotFound if it does not exist, an
// error matching ErrOwnedByCollector if a collector owns it, and the same
// errors as Create.
func (st *HouseNumberStore) Update(ctx context.Context, id uuid.UUID, h domain.HouseNumber) (domain.HouseNumber, error) {
	out, err := queryOne[domain.HouseNumber](ctx, st.db, `UPDATE house_numbers
		SET street_id = $2, number = $3, number_addition = $4, postcode = $5, latitude = $6, longitude = $7
		WHERE id = $1 AND `+manualRow+` RETURNING `+houseNumberColumns,
		id, h.StreetID, h.Number, h.NumberAddition, h.Postcode, h.Latitude, h.Longitude)
	if errors.Is(err, domain.ErrNotFound) {
		err = refusal(ctx, st.db, "house number", nil, "house_numbers", "id = $1", id)
	}

	if err != nil {
		return domain.HouseNumber{}, houseNumberWriteError(err)
	}

	return out, nil
}

// Delete removes the house number with the given ID. It returns ErrNotFound
// if it does not exist, and an error matching ErrOwnedByCollector if a
// collector owns it or geo objects of one point to it, which the delete
// would change.
func (st *HouseNumberStore) Delete(ctx context.Context, id uuid.UUID) error {
	err := execOne(ctx, st.db,
		"DELETE FROM house_numbers WHERE id = $1 AND "+manualRow+" AND "+houseNumberWithoutOwnedGeoObjects, id)
	if errors.Is(err, domain.ErrNotFound) {
		return refusal(ctx, st.db, "house number", []dependants{{tableGeoObjects, "house_number_id"}},
			"house_numbers", "id = $1", id)
	}

	return err
}
