package postgres

import (
	"context"
	"fmt"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// importer is the state of one Import, inside its transaction.
type importer struct {
	// ctx is the context of the Import, which runs as one call: the importer
	// never outlives it.
	ctx    context.Context //nolint:containedctx // see above
	tx     pgx.Tx
	mode   domain.ImportMode
	result domain.ImportResult

	// streetIDs holds the stored ID of each street of the document, by index.
	streetIDs []uuid.UUID
	// houseNumberIDs holds the stored ID of each house number of the
	// document, by street ID and key.
	houseNumberIDs map[uuid.UUID]map[domain.HouseNumberKey]uuid.UUID
}

// run imports streets first, then house numbers, then geo objects, so each
// kind of row can refer to the stored IDs of the ones before.
func (imp *importer) run(doc domain.Export) error {
	if err := imp.importStreets(doc.Streets); err != nil {
		if isUniqueViolation(err) {
			// A street of the import was created concurrently.
			err = domain.ErrStreetAlreadyExists
		}

		return fmt.Errorf("streets: %w", err)
	}

	if err := imp.importHouseNumbers(doc.Streets); err != nil {
		return fmt.Errorf("houseNumbers: %w", houseNumberWriteError(err))
	}

	if err := imp.importGeoObjects(doc.Streets); err != nil {
		return fmt.Errorf("geoObjects: %w", geoObjectWriteError(err))
	}

	return nil
}

// apply counts a matched row and, if it differs and may be changed, writes
// changes to it.
func (imp *importer) apply(stats *domain.ImportEntityStats, table string, id uuid.UUID, owner *string, changes map[string]any) error {
	switch {
	case len(changes) == 0:
		stats.Unchanged++
		return nil
	case owner != nil || imp.mode != domain.ImportUpdate:
		stats.Skipped++
		return nil
	}

	stats.Updated++

	return updateColumns(imp.ctx, imp.tx, table, id, changes)
}

// The stored rows an import matches are read FOR UPDATE, locked until the
// import ends, so a collector run can't take or change them meanwhile.

func (imp *importer) importStreets(in []domain.ExportStreet) error {
	stored, err := imp.storedStreets(in)
	if err != nil {
		return err
	}

	imp.streetIDs = make([]uuid.UUID, len(in))

	var (
		created    []domain.Street
		createdIdx []int
	)

	for i, s := range in {
		row, ok := stored[domain.StreetKey{Name: s.Name, District: s.District, City: s.City, Country: s.Country}]
		if !ok {
			created = append(created, domain.Street{
				Name: s.Name, District: s.District, City: s.City, Country: s.Country, Latitude: s.Latitude, Longitude: s.Longitude,
			})
			createdIdx = append(createdIdx, i)

			continue
		}

		imp.streetIDs[i] = row.ID

		changes := coordinateChanges(row.Latitude, row.Longitude, s.Latitude, s.Longitude)
		if err := imp.apply(&imp.result.Streets, "streets", row.ID, row.CollectorID, changes); err != nil {
			return err
		}
	}

	if len(created) == 0 {
		return nil
	}

	if err := copyStreets(imp.ctx, imp.tx, created); err != nil {
		return err
	}

	for j, i := range createdIdx {
		imp.streetIDs[i] = created[j].ID
	}

	imp.result.Streets.Created = len(created)

	return nil
}

func (imp *importer) storedStreets(in []domain.ExportStreet) (map[domain.StreetKey]domain.Street, error) {
	stored := make(map[domain.StreetKey]domain.Street, len(in))

	names, districts, cities, countries := make([]string, len(in)), make([]string, len(in)),
		make([]string, len(in)), make([]string, len(in))
	for i, s := range in {
		names[i], districts[i], cities[i], countries[i] = s.Name, s.District, s.City, s.Country
	}

	rows, err := queryAll[domain.Street](imp.ctx, imp.tx, "SELECT "+streetColumns+` FROM streets
		WHERE (name, district, city, country) IN (SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::text[]))
		FOR UPDATE`, names, districts, cities, countries)
	if err != nil {
		return nil, err
	}

	for _, r := range rows {
		stored[domain.StreetKey{Name: r.Name, District: r.District, City: r.City, Country: r.Country}] = r
	}

	return stored, nil
}

func (imp *importer) importHouseNumbers(in []domain.ExportStreet) error {
	stored, err := imp.storedHouseNumbers()
	if err != nil {
		return err
	}

	imp.houseNumberIDs = make(map[uuid.UUID]map[domain.HouseNumberKey]uuid.UUID, len(in))

	var created []domain.HouseNumber

	for i, s := range in {
		streetID := imp.streetIDs[i]

		for _, h := range s.HouseNumbers {
			row, ok := stored[streetID][h.Key()]
			if !ok {
				created = append(created, domain.HouseNumber{
					StreetID: streetID, Number: h.Number, NumberAddition: h.NumberAddition, Postcode: h.Postcode,
					Latitude: h.Latitude, Longitude: h.Longitude,
				})

				continue
			}

			imp.houseNumberID(streetID, h.Key(), row.ID)

			changes := coordinateChanges(row.Latitude, row.Longitude, h.Latitude, h.Longitude)
			if row.Postcode != h.Postcode {
				changes["postcode"] = h.Postcode
			}

			if err := imp.apply(&imp.result.HouseNumbers, "house_numbers", row.ID, row.CollectorID, changes); err != nil {
				return err
			}
		}
	}

	if len(created) == 0 {
		return nil
	}

	if err := copyHouseNumbers(imp.ctx, imp.tx, created); err != nil {
		return err
	}

	for _, h := range created {
		imp.houseNumberID(h.StreetID, domain.NewHouseNumberKey(h.Number, h.NumberAddition), h.ID)
	}

	imp.result.HouseNumbers.Created = len(created)

	return nil
}

// storedHouseNumbers returns the stored house numbers of the imported
// streets, by street ID and key.
func (imp *importer) storedHouseNumbers() (map[uuid.UUID]map[domain.HouseNumberKey]domain.HouseNumber, error) {
	stored := make(map[uuid.UUID]map[domain.HouseNumberKey]domain.HouseNumber, len(imp.streetIDs))

	rows, err := queryAll[domain.HouseNumber](imp.ctx, imp.tx, "SELECT "+houseNumberColumns+
		" FROM house_numbers WHERE street_id = ANY($1) FOR UPDATE", imp.streetIDs)
	if err != nil {
		return nil, err
	}

	for _, r := range rows {
		byKey := stored[r.StreetID]
		if byKey == nil {
			byKey = map[domain.HouseNumberKey]domain.HouseNumber{}
			stored[r.StreetID] = byKey
		}

		byKey[domain.NewHouseNumberKey(r.Number, r.NumberAddition)] = r
	}

	return stored, nil
}

func (imp *importer) houseNumberID(streetID uuid.UUID, key domain.HouseNumberKey, id uuid.UUID) {
	ids := imp.houseNumberIDs[streetID]
	if ids == nil {
		ids = map[domain.HouseNumberKey]uuid.UUID{}
		imp.houseNumberIDs[streetID] = ids
	}

	ids[key] = id
}

// coordinateChanges returns the columns to set to move a row from
// (lat, lon) to (newLat, newLon).
func coordinateChanges(lat, lon, newLat, newLon float64) map[string]any {
	changes := map[string]any{}

	if lat != newLat {
		changes["latitude"] = newLat
	}

	if lon != newLon {
		changes["longitude"] = newLon
	}

	return changes
}
