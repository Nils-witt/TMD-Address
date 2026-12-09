package domain

import "github.com/google/uuid"

// AddressMatch is one result of HouseNumberStore.SearchAddresses: a street,
// and one of its house numbers if the street has any. Its coordinates are the
// house number's, or the street's when there is none.
type AddressMatch struct {
	StreetID       uuid.UUID  `json:"streetId"`
	HouseNumberID  *uuid.UUID `json:"houseNumberId,omitempty"`
	Street         string     `json:"street"`
	HouseNumber    *int       `json:"houseNumber,omitempty"`
	NumberAddition *string    `json:"numberAddition,omitempty"`
	Postcode       *string    `json:"postcode,omitempty"`
	City           string     `json:"city"`
	District       string     `json:"district"`
	Country        string     `json:"country"`
	Latitude       float64    `json:"latitude"`
	Longitude      float64    `json:"longitude"`
}

// AddressQuery is a free-text address search split into its parts.
type AddressQuery struct {
	// Street matches street names as a case-insensitive substring.
	Street string
	// Number, when set, restricts results to house numbers starting with it.
	Number *int
}
