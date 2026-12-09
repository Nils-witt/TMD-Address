package domain

import (
	"errors"

	"github.com/google/uuid"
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
