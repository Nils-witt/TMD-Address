package store

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HouseNumber is an addressable number on a street.
type HouseNumber struct {
	ID             uuid.UUID `json:"id"`
	StreetID       uuid.UUID `json:"streetId"`
	Number         int       `json:"number"`
	NumberAddition *string   `json:"numberAddition,omitempty"`
	Postcode       string    `json:"postcode"`
	Latitude       float64   `json:"latitude"`
	Longitude      float64   `json:"longitude"`
	// CollectorID, when set, names the collector that owns the house number;
	// only that collector's runs may change it.
	CollectorID *string `json:"collectorId,omitempty"`
	// ExternalID, when set, is the house number's stable ID in its
	// collector's source. Only collectors set it.
	ExternalID *string `json:"externalId,omitempty"`
}

// Validate reports whether h has all required fields and valid coordinates.
func (h HouseNumber) Validate() error {
	if h.StreetID == uuid.Nil {
		return errors.New("streetId is required")
	}

	if h.Number <= 0 {
		return errors.New("number must be positive")
	}

	if h.Postcode == "" {
		return errors.New("postcode is required")
	}

	if h.Latitude < -90 || h.Latitude > 90 {
		return errors.New("latitude must be between -90 and 90")
	}

	if h.Longitude < -180 || h.Longitude > 180 {
		return errors.New("longitude must be between -180 and 180")
	}

	return nil
}

var (
	// ErrStreetNotFound is returned when a house number references a street
	// that does not exist.
	ErrStreetNotFound = errors.New("referenced street does not exist")

	// ErrHouseNumberAlreadyExists is returned when the street already has a
	// house number with the same number and addition.
	ErrHouseNumberAlreadyExists = errors.New("the street already has a house number with this number and addition")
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
		return ErrStreetNotFound
	case isUniqueViolation(err):
		return ErrHouseNumberAlreadyExists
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
func (st *HouseNumberStore) Create(ctx context.Context, h HouseNumber) (HouseNumber, error) {
	out, err := queryOne[HouseNumber](ctx, st.db, `INSERT INTO house_numbers
		(street_id, number, number_addition, postcode, latitude, longitude)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+houseNumberColumns,
		h.StreetID, h.Number, h.NumberAddition, h.Postcode, h.Latitude, h.Longitude)
	if err != nil {
		return HouseNumber{}, houseNumberWriteError(err)
	}

	return out, nil
}

// HouseNumberFilter narrows List results. Nil and empty fields are ignored.
// Postcode matches as a prefix and StreetName as a substring; City, District
// and Country match in full. All string fields match case-insensitively, and
// those other than Postcode filter by the house number's street.
type HouseNumberFilter struct {
	StreetID   *uuid.UUID
	Number     *int
	Postcode   string
	StreetName string
	City       string
	District   string
	Country    string
}

// hasStreetFields reports whether f filters on columns of the streets table.
func (f HouseNumberFilter) hasStreetFields() bool {
	return f.StreetName != "" || f.City != "" || f.District != "" || f.Country != ""
}

// List returns the house numbers matching filter, ordered by ID.
func (st *HouseNumberStore) List(ctx context.Context, filter HouseNumberFilter) ([]HouseNumber, error) {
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
	if filter.hasStreetFields() {
		join = " JOIN streets s ON s.id = h.street_id"
	}

	return queryAll[HouseNumber](ctx, st.db, `SELECT h.id, h.street_id, h.number, h.number_addition, h.postcode,
		h.latitude, h.longitude, h.collector_id, h.external_id
		FROM house_numbers h`+join+c.where()+" ORDER BY h.id", c.args...)
}

// Get returns the house number with the given ID, or ErrNotFound.
func (st *HouseNumberStore) Get(ctx context.Context, id uuid.UUID) (HouseNumber, error) {
	return queryOne[HouseNumber](ctx, st.db, "SELECT "+houseNumberColumns+" FROM house_numbers WHERE id = $1", id)
}

// Update replaces the house number with the given ID, except for its
// collector and external ID. It returns ErrNotFound if it does not exist, an
// error matching ErrOwnedByCollector if a collector owns it, and the same
// errors as Create.
func (st *HouseNumberStore) Update(ctx context.Context, id uuid.UUID, h HouseNumber) (HouseNumber, error) {
	out, err := queryOne[HouseNumber](ctx, st.db, `UPDATE house_numbers
		SET street_id = $2, number = $3, number_addition = $4, postcode = $5, latitude = $6, longitude = $7
		WHERE id = $1 AND `+manualRow+` RETURNING `+houseNumberColumns,
		id, h.StreetID, h.Number, h.NumberAddition, h.Postcode, h.Latitude, h.Longitude)
	if errors.Is(err, ErrNotFound) {
		err = refusal(ctx, st.db, "house number", nil, "house_numbers", "id = $1", id)
	}

	if err != nil {
		return HouseNumber{}, houseNumberWriteError(err)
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
	if errors.Is(err, ErrNotFound) {
		return refusal(ctx, st.db, "house number", []dependants{{"geo_objects", "house_number_id"}},
			"house_numbers", "id = $1", id)
	}

	return err
}
