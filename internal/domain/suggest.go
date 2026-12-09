package domain

// SuggestQuery is what an address form holds while one of its fields is
// typed into. Name is the text of that field; Street, City and District are
// what is filled in already. Empty fields do not filter.
type SuggestQuery struct {
	Name     string
	Street   string
	City     string
	District string
}

// StreetSuggestion is a street offered for a street field.
type StreetSuggestion struct {
	Name      string  `json:"name"`
	District  string  `json:"district"`
	City      string  `json:"city"`
	Country   string  `json:"country"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// HouseNumberSuggestion is a house number offered for a street.
type HouseNumberSuggestion struct {
	// Number is the number with its addition, e.g. "12a".
	Number    string  `json:"number"`
	Postcode  string  `json:"postcode"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// GeoObjectSuggestion is a geo object with its address. Latitude and
// Longitude are the object's own position.
type GeoObjectSuggestion struct {
	Name   string `json:"name"`
	Group  string `json:"group"`
	Street string `json:"street"`
	// HouseNumber is the number with its addition, empty if the object has
	// none.
	HouseNumber string  `json:"house_number"`
	Postcode    string  `json:"postcode"`
	District    string  `json:"district"`
	City        string  `json:"city"`
	Country     string  `json:"country"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
}
