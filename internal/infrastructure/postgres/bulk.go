package postgres

import (
	"context"
	"errors"
	"fmt"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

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
func (bs *BulkStore) Create(ctx context.Context, inputs []domain.BulkStreetInput) ([]domain.BulkResult, error) {
	streets := make([]domain.Street, len(inputs))
	total := 0

	for i, input := range inputs {
		streets[i] = domain.Street{
			City: input.City, District: input.District, Name: input.Name, Country: input.Country,
			Latitude: input.Latitude, Longitude: input.Longitude,
		}
		total += len(input.HouseNumbers)
	}

	houseNumbers := make([]domain.HouseNumber, 0, total)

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
				houseNumbers = append(houseNumbers, domain.HouseNumber{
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

	results := make([]domain.BulkResult, len(inputs))
	offset := 0

	for i, input := range inputs {
		end := offset + len(input.HouseNumbers)
		results[i] = domain.BulkResult{Street: streets[i], HouseNumbers: houseNumbers[offset:end:end]}
		offset = end
	}

	return results, nil
}

// duplicateStreetError names the first of streets that violated the unique
// key, either because it is already stored or because it repeats an earlier
// street of the batch. It runs only after a batch failed, so the happy path
// pays no extra round trip for it.
func (bs *BulkStore) duplicateStreetError(ctx context.Context, streets []domain.Street) error {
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
		return domain.ErrStreetAlreadyExists
	}

	seen := make(map[domain.StreetKey]struct{}, len(stored)+len(streets))
	for _, s := range stored {
		seen[domain.StreetKey{Name: s.Name, District: s.District, City: s.City, Country: s.Country}] = struct{}{}
	}

	for i, s := range streets {
		key := domain.StreetKey{Name: s.Name, District: s.District, City: s.City, Country: s.Country}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("streets[%d]: %w", i, domain.ErrStreetAlreadyExists)
		}

		seen[key] = struct{}{}
	}

	// The conflicting street was inserted concurrently and has since gone.
	return domain.ErrStreetAlreadyExists
}
