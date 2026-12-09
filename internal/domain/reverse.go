package domain

// NearbyHouseNumber is a house number with its street and its distance from
// a query point.
type NearbyHouseNumber struct {
	HouseNumber HouseNumber `json:"houseNumber"`
	Street      Street      `json:"street"`
	// DistanceMeters is the great-circle distance from the query point.
	DistanceMeters float64 `json:"distanceMeters"`
}

// NearbyGeoObject is a geo object with its street, its house number if it has
// one, and its distance from a query point.
type NearbyGeoObject struct {
	GeoObject   GeoObject    `json:"geoObject"`
	Street      Street       `json:"street"`
	HouseNumber *HouseNumber `json:"houseNumber,omitempty"`
	// DistanceMeters is the great-circle distance from the query point to the
	// geo object's own coordinates.
	DistanceMeters float64 `json:"distanceMeters"`
}
