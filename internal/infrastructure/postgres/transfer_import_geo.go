package postgres

import (
	"fmt"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
)

// storedGeoObjects holds the stored geo objects an import may match.
type storedGeoObjects struct {
	byExternalID map[string]*domain.GeoObject
	byName       map[domain.GeoObjectNameKey]*domain.GeoObject
}

// match returns the stored geo object g is, if any: the one with g's
// external ID, else the one with g's group and name.
func (s storedGeoObjects) match(g domain.ExportGeoObject) *domain.GeoObject {
	if g.ExternalID != nil {
		if row := s.byExternalID[*g.ExternalID]; row != nil {
			return row
		}
	}

	return s.byName[domain.GeoObjectNameKey{Group: g.Group, Name: g.Name}]
}

func (imp *importer) importGeoObjects(in []domain.ExportStreet) error {
	stored, err := imp.storedGeoObjects(in)
	if err != nil {
		return err
	}

	matched := map[uuid.UUID]bool{}

	var created []domain.GeoObject

	for i, s := range in {
		for j, g := range s.GeoObjects {
			row := domain.GeoObject{
				Name: g.Name, Group: g.Group, StreetID: imp.streetIDs[i], Latitude: g.Latitude, Longitude: g.Longitude,
				ExternalID: g.ExternalID,
			}
			if g.HouseNumber != nil {
				id := imp.houseNumberIDs[row.StreetID][g.HouseNumber.Key()]
				row.HouseNumberID = &id
			}

			old := stored.match(g)
			if old == nil {
				created = append(created, row)
				continue
			}

			if matched[old.ID] {
				return fmt.Errorf("streets[%d].geoObjects[%d]: %w", i, j, domain.ErrGeoObjectMatchedTwice)
			}

			matched[old.ID] = true

			if err := imp.apply(&imp.result.GeoObjects, "geo_objects", old.ID, old.CollectorID, geoObjectChanges(*old, row)); err != nil {
				return err
			}
		}
	}

	if len(created) == 0 {
		return nil
	}

	if err := copyGeoObjects(imp.ctx, imp.tx, created); err != nil {
		return err
	}

	imp.result.GeoObjects.Created = len(created)

	return nil
}

// geoObjectChanges returns the columns to set to turn old into g. A nil
// external ID keeps the stored one, as GeoObjectStore.Update does.
func geoObjectChanges(old, g domain.GeoObject) map[string]any {
	changes := coordinateChanges(old.Latitude, old.Longitude, g.Latitude, g.Longitude)

	if old.Name != g.Name {
		changes["name"] = g.Name
	}

	if old.Group != g.Group {
		changes["group_name"] = g.Group
	}

	if old.StreetID != g.StreetID {
		changes["street_id"] = g.StreetID
	}

	if !equalPtr(old.HouseNumberID, g.HouseNumberID) {
		changes["house_number_id"] = nil
		if g.HouseNumberID != nil {
			changes["house_number_id"] = *g.HouseNumberID
		}
	}

	if g.ExternalID != nil && !equalPtr(old.ExternalID, g.ExternalID) {
		changes["external_id"] = *g.ExternalID
	}

	return changes
}

// equalPtr reports whether a and b are both nil or point to equal values.
func equalPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// storedGeoObjects looks up the stored geo objects with the external IDs and
// the group and name pairs of the imported ones.
func (imp *importer) storedGeoObjects(in []domain.ExportStreet) (storedGeoObjects, error) {
	externalIDs, groups, names := []string{}, []string{}, []string{}

	for _, s := range in {
		for _, g := range s.GeoObjects {
			if g.ExternalID != nil {
				externalIDs = append(externalIDs, *g.ExternalID)
			}

			groups, names = append(groups, g.Group), append(names, g.Name)
		}
	}

	stored := storedGeoObjects{byExternalID: map[string]*domain.GeoObject{}, byName: map[domain.GeoObjectNameKey]*domain.GeoObject{}}
	byID := map[uuid.UUID]*domain.GeoObject{}

	add := func(rows []domain.GeoObject) {
		for _, r := range rows {
			row := byID[r.ID]
			if row == nil {
				row = &r
				byID[r.ID] = row
			}

			if row.ExternalID != nil {
				stored.byExternalID[*row.ExternalID] = row
			}

			stored.byName[domain.GeoObjectNameKey{Group: row.Group, Name: row.Name}] = row
		}
	}

	rows, err := queryAll[domain.GeoObject](imp.ctx, imp.tx, "SELECT "+geoObjectColumns+` FROM geo_objects
		WHERE external_id = ANY($1) OR (group_name, name) IN (SELECT * FROM unnest($2::text[], $3::text[]))
		ORDER BY id FOR UPDATE`, externalIDs, groups, names)
	if err != nil {
		return stored, err
	}

	add(rows)

	return stored, nil
}
