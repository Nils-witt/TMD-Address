package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// BulkHouseNumberInput is a house number to create under a BulkStreetInput.
type BulkHouseNumberInput struct {
	Number         int     `json:"number"`
	NumberAddition *string `json:"numberAddition,omitempty"`
	Postcode       string  `json:"postcode"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
}

// Validate reports whether h has all required fields and valid coordinates.
func (h BulkHouseNumberInput) Validate() error {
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

// BulkStreetInput is a street to create together with its house numbers.
type BulkStreetInput struct {
	City         string                 `json:"city"`
	District     string                 `json:"district"`
	Name         string                 `json:"name"`
	Country      string                 `json:"country"`
	Latitude     float64                `json:"latitude"`
	Longitude    float64                `json:"longitude"`
	HouseNumbers []BulkHouseNumberInput `json:"houseNumbers"`
}

// Validate reports whether s and all of its house numbers are valid.
func (s BulkStreetInput) Validate() error {
	street := Street{City: s.City, District: s.District, Name: s.Name, Country: s.Country, Latitude: s.Latitude, Longitude: s.Longitude}
	if err := street.Validate(); err != nil {
		return err
	}

	type numberKey struct {
		number   int
		addition string
	}

	seen := make(map[numberKey]struct{}, len(s.HouseNumbers))

	for i, h := range s.HouseNumbers {
		if err := h.Validate(); err != nil {
			return fmt.Errorf("houseNumbers[%d]: %w", i, err)
		}

		// The streets of a batch are all new, so a repeated number within a
		// street is the only way to violate the house-number key.
		key := numberKey{number: h.Number}
		if h.NumberAddition != nil {
			key.addition = *h.NumberAddition
		}

		if _, dup := seen[key]; dup {
			return fmt.Errorf("houseNumbers[%d]: %w", i, ErrHouseNumberAlreadyExists)
		}

		seen[key] = struct{}{}
	}

	return nil
}

// BulkResult is a created street and its created house numbers.
type BulkResult struct {
	Street       Street        `json:"street"`
	HouseNumbers []HouseNumber `json:"houseNumbers"`
}

// BulkStore creates streets and house numbers in batches.
type BulkStore struct {
	db *pgxpool.Pool
}

// NewBulkStore returns a BulkStore backed by db.
func NewBulkStore(db *pgxpool.Pool) *BulkStore {
	return &BulkStore{db: db}
}

// errDuplicateStreet marks a batch that failed on the streets' unique key,
// which duplicateStreetError then explains.
var errDuplicateStreet = errors.New("duplicate street")

// Create inserts every street and its house numbers in a single transaction:
// either the whole batch is committed, or none of it is.
//
// Rows go in with COPY rather than one INSERT per street, so a request of 200
// streets costs a handful of round trips instead of ~400.
func (bs *BulkStore) Create(ctx context.Context, inputs []BulkStreetInput) ([]BulkResult, error) {
	streets := make([]Street, len(inputs))
	total := 0

	for i, input := range inputs {
		streets[i] = Street{
			City: input.City, District: input.District, Name: input.Name, Country: input.Country,
			Latitude: input.Latitude, Longitude: input.Longitude,
		}
		total += len(input.HouseNumbers)
	}

	houseNumbers := make([]HouseNumber, 0, total)

	err := pgx.BeginFunc(ctx, bs.db, func(tx pgx.Tx) error {
		// copyStreets fills in streets[i].ID for each input.
		if err := copyStreets(ctx, tx, streets); err != nil {
			if isUniqueViolation(err) {
				return errDuplicateStreet
			}

			return err
		}

		for i, input := range inputs {
			for _, h := range input.HouseNumbers {
				houseNumbers = append(houseNumbers, HouseNumber{
					StreetID: streets[i].ID, Number: h.Number, NumberAddition: h.NumberAddition, Postcode: h.Postcode,
					Latitude: h.Latitude, Longitude: h.Longitude,
				})
			}
		}

		if err := copyHouseNumbers(ctx, tx, houseNumbers); err != nil {
			return fmt.Errorf("houseNumbers: %w", houseNumberWriteError(err))
		}

		return nil
	})
	if errors.Is(err, errDuplicateStreet) {
		return nil, bs.duplicateStreetError(ctx, streets)
	}

	if err != nil {
		return nil, err
	}

	results := make([]BulkResult, len(inputs))
	offset := 0

	for i, input := range inputs {
		end := offset + len(input.HouseNumbers)
		results[i] = BulkResult{Street: streets[i], HouseNumbers: houseNumbers[offset:end:end]}
		offset = end
	}

	return results, nil
}

type streetKey struct {
	name, district, city, country string
}

// duplicateStreetError names the first of streets that violated the unique
// key, either because it is already stored or because it repeats an earlier
// street of the batch. It runs only after a batch failed, so the happy path
// pays no extra round trip for it.
func (bs *BulkStore) duplicateStreetError(ctx context.Context, streets []Street) error {
	var names, districts, cities, countries []string

	for _, s := range streets {
		names, districts, cities = append(names, s.Name), append(districts, s.District), append(cities, s.City)
		countries = append(countries, s.Country)
	}

	stored, err := queryAll[struct{ Name, District, City, Country string }](ctx, bs.db,
		`SELECT name, district, city, country FROM streets WHERE (name, district, city, country) IN
			(SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::text[]))`,
		names, districts, cities, countries)
	if err != nil {
		return ErrStreetAlreadyExists
	}

	seen := make(map[streetKey]struct{}, len(stored)+len(streets))
	for _, s := range stored {
		seen[streetKey{s.Name, s.District, s.City, s.Country}] = struct{}{}
	}

	for i, s := range streets {
		key := streetKey{s.Name, s.District, s.City, s.Country}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("streets[%d]: %w", i, ErrStreetAlreadyExists)
		}

		seen[key] = struct{}{}
	}

	// The conflicting street was inserted concurrently and has since gone.
	return ErrStreetAlreadyExists
}
