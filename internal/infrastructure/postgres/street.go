package postgres

import (
	"context"
	"errors"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// streetsExternalIDKey is the unique index on Street.ExternalID.
const streetsExternalIDKey = "streets_external_id_key"

// streetColumns lists the columns of a Street, for SELECT and RETURNING.
const streetColumns = "id, city, district, name, country, latitude, longitude, collector_id, external_id"

// StreetStore reads and writes streets.
type StreetStore struct {
	db *pgxpool.Pool
}

// NewStreetStore returns a StreetStore backed by db.
func NewStreetStore(db *pgxpool.Pool) *StreetStore {
	return &StreetStore{db: db}
}

// Create inserts s as a manual street and returns it with its generated ID.
func (st *StreetStore) Create(ctx context.Context, s domain.Street) (domain.Street, error) {
	out, err := queryOne[domain.Street](ctx, st.db, `INSERT INTO streets (city, district, name, country, latitude, longitude)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+streetColumns,
		s.City, s.District, s.Name, s.Country, s.Latitude, s.Longitude)
	if isUniqueViolation(err) {
		return domain.Street{}, domain.ErrStreetAlreadyExists
	}

	return out, err
}

// List returns the streets matching filter, ordered by ID.
func (st *StreetStore) List(ctx context.Context, filter domain.StreetFilter) ([]domain.Street, error) {
	var c conds

	if filter.City != "" {
		c.add("city ILIKE " + c.arg(filter.City))
	}

	if filter.District != "" {
		c.add("district ILIKE " + c.arg(filter.District))
	}

	if filter.Country != "" {
		c.add("country ILIKE " + c.arg(filter.Country))
	}

	if filter.Name != "" {
		c.add("name ILIKE " + c.arg("%"+filter.Name+"%"))
	}

	return queryAll[domain.Street](ctx, st.db, "SELECT "+streetColumns+" FROM streets"+c.where()+" ORDER BY id", c.args...)
}

// ListCities returns the distinct city names containing name, or all cities
// if name is empty.
func (st *StreetStore) ListCities(ctx context.Context, name string) ([]string, error) {
	var c conds
	if name != "" {
		c.add("city ILIKE " + c.arg("%"+name+"%"))
	}

	return queryColumn[string](ctx, st.db, "SELECT DISTINCT city FROM streets"+c.where()+" ORDER BY city", c.args...)
}

// ListDistricts returns the distinct districts matching filter.
func (st *StreetStore) ListDistricts(ctx context.Context, filter domain.DistrictFilter) ([]domain.District, error) {
	var c conds

	if filter.Name != "" {
		c.add("district ILIKE " + c.arg("%"+filter.Name+"%"))
	}

	if filter.City != "" {
		c.add("city ILIKE " + c.arg(filter.City))
	}

	return queryAll[domain.District](ctx, st.db,
		"SELECT DISTINCT district AS name, city FROM streets"+c.where()+" ORDER BY name, city", c.args...)
}

// Get returns the street with the given ID, or ErrNotFound.
func (st *StreetStore) Get(ctx context.Context, id uuid.UUID) (domain.Street, error) {
	return queryOne[domain.Street](ctx, st.db, "SELECT "+streetColumns+" FROM streets WHERE id = $1", id)
}

// Update replaces the street with the given ID, except for its collector and
// external ID. It returns ErrNotFound if it does not exist, an error matching
// ErrOwnedByCollector if a collector owns it, or ErrStreetAlreadyExists on a
// uniqueness conflict.
func (st *StreetStore) Update(ctx context.Context, id uuid.UUID, s domain.Street) (domain.Street, error) {
	out, err := queryOne[domain.Street](ctx, st.db, `UPDATE streets
		SET city = $2, district = $3, name = $4, country = $5, latitude = $6, longitude = $7
		WHERE id = $1 AND `+manualRow+` RETURNING `+streetColumns,
		id, s.City, s.District, s.Name, s.Country, s.Latitude, s.Longitude)

	switch {
	case isUniqueViolation(err):
		return domain.Street{}, domain.ErrStreetAlreadyExists
	case errors.Is(err, domain.ErrNotFound):
		return domain.Street{}, refusal(ctx, st.db, "street", nil, "streets", "id = $1", id)
	case err != nil:
		return domain.Street{}, err
	}

	return out, nil
}

// streetDependants are the rows deleting a street cascades to.
var streetDependants = []dependants{{"house_numbers", "street_id"}, {tableGeoObjects, "street_id"}}

// Delete removes the street with the given ID and, via cascade, its house
// numbers and geo objects. It returns ErrNotFound if no such street exists,
// and an error matching ErrOwnedByCollector if a collector owns it or any of
// those rows.
func (st *StreetStore) Delete(ctx context.Context, id uuid.UUID) error {
	err := execOne(ctx, st.db, "DELETE FROM streets WHERE id = $1 AND "+manualRow+" AND "+streetWithoutOwnedRows, id)
	if errors.Is(err, domain.ErrNotFound) {
		return refusal(ctx, st.db, "street", streetDependants, "streets", "id = $1", id)
	}

	return err
}
