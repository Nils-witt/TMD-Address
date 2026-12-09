package domain

import (
	"errors"

	"github.com/google/uuid"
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

// StreetFilter narrows List results. Empty fields are ignored; Name matches
// substrings, the others match case-insensitively in full.
type StreetFilter struct {
	City     string
	District string
	Name     string
	Country  string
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
