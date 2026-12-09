package domain

import (
	"errors"
	"fmt"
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

// StreetKey is what makes a street unique: its name, district, city and
// country.
type StreetKey struct {
	Name, District, City, Country string
}
