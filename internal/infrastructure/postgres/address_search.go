package postgres

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/jackc/pgx/v5"
)

// ParseAddressQuery splits q into a street name and an optional trailing
// house number, so "Hauptstraße 12a" searches street "Hauptstraße" for house
// numbers starting with 12. A query that is only a number is a street name.
func ParseAddressQuery(q string) domain.AddressQuery {
	q = strings.TrimSpace(q)

	idx := strings.LastIndexFunc(q, unicode.IsSpace)
	if idx < 0 {
		return domain.AddressQuery{Street: q}
	}

	last := q[idx+1:]
	digits := strings.TrimRightFunc(last, unicode.IsLetter)

	n, err := strconv.Atoi(digits)
	if err != nil || n < 0 {
		return domain.AddressQuery{Street: q}
	}

	return domain.AddressQuery{Street: strings.TrimSpace(q[:idx]), Number: &n}
}

// addressSearchQuery lists streets matching @street with their house
// numbers, filtered to numbers starting with @number when it is not NULL.
var addressSearchQuery = `
SELECT s.id AS street_id, h.id AS house_number_id, s.name AS street, h.number AS house_number,
       h.number_addition, h.postcode, s.city, s.district, s.country,
       COALESCE(h.latitude, s.latitude) AS latitude, COALESCE(h.longitude, s.longitude) AS longitude
FROM streets s
LEFT JOIN house_numbers h ON h.street_id = s.id AND ` + notHidden("h") + `
WHERE s.name ILIKE @street ESCAPE '\'
  AND ` + streetNotHidden("s") + `
  AND (CAST(@number AS text) IS NULL OR CAST(h.number AS text) LIKE CAST(@number AS text) || '%')
ORDER BY s.name, s.city, s.district, h.number NULLS FIRST, h.number_addition NULLS FIRST
LIMIT @limit`

// SearchAddresses returns up to limit addresses matching q, ordered by
// street name, city, district and house number, without those of hidden
// collectors.
func (st *HouseNumberStore) SearchAddresses(ctx context.Context, q domain.AddressQuery, limit int) ([]domain.AddressMatch, error) {
	var number any
	if q.Number != nil {
		number = strconv.Itoa(*q.Number)
	}

	return queryAll[domain.AddressMatch](ctx, st.db, addressSearchQuery, pgx.NamedArgs{
		"street": "%" + escapeLike(q.Street) + "%",
		"number": number,
		argLimit: limit,
	})
}
