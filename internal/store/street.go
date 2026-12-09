package store

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Street is a named street within a district, city and country.
type Street struct {
	ID        uuid.UUID `json:"id"`
	City      string    `json:"city"`
	District  string    `json:"district"`
	Name      string    `json:"name"`
	Country   string    `json:"country"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	// CollectorID, when set, names the collector that owns the street; only
	// that collector's runs may change it.
	CollectorID *string `json:"collectorId,omitempty"`
	// ExternalID, when set, is the street's stable ID in its collector's
	// source. Only collectors set it.
	ExternalID *string `json:"externalId,omitempty"`
}

// Validate reports whether s has all required fields and valid coordinates.
func (s Street) Validate() error {
	if s.City == "" || s.District == "" || s.Name == "" || s.Country == "" {
		return errors.New("city, district, name and country are required")
	}

	if s.Latitude < -90 || s.Latitude > 90 {
		return errors.New("latitude must be between -90 and 90")
	}

	if s.Longitude < -180 || s.Longitude > 180 {
		return errors.New("longitude must be between -180 and 180")
	}

	return nil
}

// ErrStreetAlreadyExists is returned when a street with the same name,
// district, city and country is already stored.
var ErrStreetAlreadyExists = errors.New("a street with this name, district, city and country already exists")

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
func (st *StreetStore) Create(ctx context.Context, s Street) (Street, error) {
	out, err := queryOne[Street](ctx, st.db, `INSERT INTO streets (city, district, name, country, latitude, longitude)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+streetColumns,
		s.City, s.District, s.Name, s.Country, s.Latitude, s.Longitude)
	if isUniqueViolation(err) {
		return Street{}, ErrStreetAlreadyExists
	}

	return out, err
}

// StreetFilter narrows List results. Empty fields are ignored; Name matches
// substrings, the others match case-insensitively in full.
type StreetFilter struct {
	City     string
	District string
	Name     string
	Country  string
}

// List returns the streets matching filter, ordered by ID.
func (st *StreetStore) List(ctx context.Context, filter StreetFilter) ([]Street, error) {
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

	return queryAll[Street](ctx, st.db, "SELECT "+streetColumns+" FROM streets"+c.where()+" ORDER BY id", c.args...)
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

// DistrictFilter narrows ListDistricts results. Empty fields are ignored.
type DistrictFilter struct {
	Name string
	City string
}

// District is a district together with the city it belongs to.
type District struct {
	Name string `json:"name"`
	City string `json:"city"`
}

// ListDistricts returns the distinct districts matching filter.
func (st *StreetStore) ListDistricts(ctx context.Context, filter DistrictFilter) ([]District, error) {
	var c conds

	if filter.Name != "" {
		c.add("district ILIKE " + c.arg("%"+filter.Name+"%"))
	}

	if filter.City != "" {
		c.add("city ILIKE " + c.arg(filter.City))
	}

	return queryAll[District](ctx, st.db,
		"SELECT DISTINCT district AS name, city FROM streets"+c.where()+" ORDER BY name, city", c.args...)
}

// Get returns the street with the given ID, or ErrNotFound.
func (st *StreetStore) Get(ctx context.Context, id uuid.UUID) (Street, error) {
	return queryOne[Street](ctx, st.db, "SELECT "+streetColumns+" FROM streets WHERE id = $1", id)
}

// Update replaces the street with the given ID, except for its collector and
// external ID. It returns ErrNotFound if it does not exist, an error matching
// ErrOwnedByCollector if a collector owns it, or ErrStreetAlreadyExists on a
// uniqueness conflict.
func (st *StreetStore) Update(ctx context.Context, id uuid.UUID, s Street) (Street, error) {
	out, err := queryOne[Street](ctx, st.db, `UPDATE streets
		SET city = $2, district = $3, name = $4, country = $5, latitude = $6, longitude = $7
		WHERE id = $1 AND `+manualRow+` RETURNING `+streetColumns,
		id, s.City, s.District, s.Name, s.Country, s.Latitude, s.Longitude)

	switch {
	case isUniqueViolation(err):
		return Street{}, ErrStreetAlreadyExists
	case errors.Is(err, ErrNotFound):
		return Street{}, refusal(ctx, st.db, "street", nil, "streets", "id = $1", id)
	case err != nil:
		return Street{}, err
	}

	return out, nil
}

// streetDependants are the rows deleting a street cascades to.
var streetDependants = []dependants{{"house_numbers", "street_id"}, {"geo_objects", "street_id"}}

// Delete removes the street with the given ID and, via cascade, its house
// numbers and geo objects. It returns ErrNotFound if no such street exists,
// and an error matching ErrOwnedByCollector if a collector owns it or any of
// those rows.
func (st *StreetStore) Delete(ctx context.Context, id uuid.UUID) error {
	err := execOne(ctx, st.db, "DELETE FROM streets WHERE id = $1 AND "+manualRow+" AND "+streetWithoutOwnedRows, id)
	if errors.Is(err, ErrNotFound) {
		return refusal(ctx, st.db, "street", streetDependants, "streets", "id = $1", id)
	}

	return err
}
