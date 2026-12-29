package postgres

import (
	"context"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// joinedStreet holds the street columns of a nearest-neighbour query,
// prefixed with s_ because the joined tables share column names. Row structs
// embed it, so pgx scans its fields like their own.
type joinedStreet struct {
	SID        uuid.UUID
	SCity      string
	SDistrict  string
	SName      string
	SCountry   string
	SLatitude  float64
	SLongitude float64
}

// streetSelect selects joinedStreet from a streets table aliased s.
const streetSelect = `s.id AS s_id, s.city AS s_city, s.district AS s_district, s.name AS s_name,
       s.country AS s_country, s.latitude AS s_latitude, s.longitude AS s_longitude`

func (c joinedStreet) street() domain.Street {
	return domain.Street{
		ID:        c.SID,
		City:      c.SCity,
		District:  c.SDistrict,
		Name:      c.SName,
		Country:   c.SCountry,
		Latitude:  c.SLatitude,
		Longitude: c.SLongitude,
	}
}

// nearbyRow is one row of the HouseNumberStore.Nearest query.
type nearbyRow struct {
	ID             uuid.UUID
	StreetID       uuid.UUID
	Number         int
	NumberAddition *string
	Postcode       string
	Latitude       float64
	Longitude      float64
	joinedStreet
	Distance float64
}

// nearestQuery orders by <->, the straight-line distance between points on
// the earth's surface, which ranks the same as the great-circle distance and
// is served by house_numbers_earth_idx.
var nearestQuery = `
SELECT h.id, h.street_id, h.number, h.number_addition, h.postcode, h.latitude, h.longitude,
       ` + streetSelect + `,
       earth_distance(ll_to_earth(h.latitude, h.longitude), ll_to_earth(@lat, @lon)) AS distance
FROM house_numbers h
JOIN streets s ON s.id = h.street_id
WHERE ` + notHidden("h") + `
ORDER BY ll_to_earth(h.latitude, h.longitude) <-> ll_to_earth(@lat, @lon)
LIMIT @limit`

// Nearest returns the limit house numbers closest to the point at lat and
// lon, nearest first, each with its street, without those of hidden
// collectors.
func (st *HouseNumberStore) Nearest(ctx context.Context, lat, lon float64, limit int) ([]domain.NearbyHouseNumber, error) {
	rows, err := queryAll[nearbyRow](ctx, st.db, nearestQuery, pgx.NamedArgs{"lat": lat, "lon": lon, argLimit: limit})
	if err != nil {
		return nil, err
	}

	nearby := make([]domain.NearbyHouseNumber, 0, len(rows))
	for _, r := range rows {
		nearby = append(nearby, domain.NearbyHouseNumber{
			HouseNumber: domain.HouseNumber{
				ID:             r.ID,
				StreetID:       r.StreetID,
				Number:         r.Number,
				NumberAddition: r.NumberAddition,
				Postcode:       r.Postcode,
				Latitude:       r.Latitude,
				Longitude:      r.Longitude,
			},
			Street:         r.street(),
			DistanceMeters: r.Distance,
		})
	}

	return nearby, nil
}

// nearbyGeoObjectRow is one row of the GeoObjectStore.Nearest query. The
// house number columns are prefixed with h_ and nil when the geo object has
// no house number.
type nearbyGeoObjectRow struct {
	ID              uuid.UUID
	Name            string
	GroupName       string
	StreetID        uuid.UUID
	HouseNumberID   *uuid.UUID
	Latitude        float64
	Longitude       float64
	ExternalID      *string
	HNumber         *int
	HNumberAddition *string
	HPostcode       *string
	HLatitude       *float64
	HLongitude      *float64
	joinedStreet
	Distance float64
}

// houseNumber returns the row's house number, or nil if it has none.
func (r nearbyGeoObjectRow) houseNumber() *domain.HouseNumber {
	if r.HouseNumberID == nil || r.HNumber == nil {
		return nil
	}

	return &domain.HouseNumber{
		ID:             *r.HouseNumberID,
		StreetID:       r.StreetID,
		Number:         *r.HNumber,
		NumberAddition: r.HNumberAddition,
		Postcode:       deref(r.HPostcode),
		Latitude:       deref(r.HLatitude),
		Longitude:      deref(r.HLongitude),
	}
}

// deref returns *p, or the zero value if p is nil.
func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}

	return *p
}

// nearestGeoObjectsQuery ranks like nearestQuery and is served by
// geo_objects_earth_idx. A geo object's house number is on its own street, so
// joining it adds no rows.
var nearestGeoObjectsQuery = `
SELECT g.id, g.name, g.group_name, g.street_id, g.house_number_id, g.latitude, g.longitude, g.external_id,
       h.number AS h_number, h.number_addition AS h_number_addition, h.postcode AS h_postcode,
       h.latitude AS h_latitude, h.longitude AS h_longitude,
       ` + streetSelect + `,
       earth_distance(ll_to_earth(g.latitude, g.longitude), ll_to_earth(@lat, @lon)) AS distance
FROM geo_objects g
JOIN streets s ON s.id = g.street_id
LEFT JOIN house_numbers h ON h.id = g.house_number_id
WHERE ` + notHidden("g") + `
ORDER BY ll_to_earth(g.latitude, g.longitude) <-> ll_to_earth(@lat, @lon)
LIMIT @limit`

// Nearest returns the limit geo objects closest to the point at lat and lon,
// nearest first, each with its street and house number, without those of
// hidden collectors.
func (st *GeoObjectStore) Nearest(ctx context.Context, lat, lon float64, limit int) ([]domain.NearbyGeoObject, error) {
	rows, err := queryAll[nearbyGeoObjectRow](ctx, st.db, nearestGeoObjectsQuery, pgx.NamedArgs{"lat": lat, "lon": lon, argLimit: limit})
	if err != nil {
		return nil, err
	}

	nearby := make([]domain.NearbyGeoObject, 0, len(rows))
	for _, r := range rows {
		nearby = append(nearby, domain.NearbyGeoObject{
			GeoObject: domain.GeoObject{
				ID:            r.ID,
				Name:          r.Name,
				Group:         r.GroupName,
				StreetID:      r.StreetID,
				HouseNumberID: r.HouseNumberID,
				Latitude:      r.Latitude,
				Longitude:     r.Longitude,
				ExternalID:    r.ExternalID,
			},
			Street:         r.street(),
			HouseNumber:    r.houseNumber(),
			DistanceMeters: r.Distance,
		})
	}

	return nearby, nil
}
