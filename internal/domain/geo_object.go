package domain

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// GeoObject is a named, grouped point at a street and optionally one of its
// house numbers. Its coordinates are its own and need not match those of the
// street or house number. Its name is unique within its group.
type GeoObject struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Group is stored as group_name because GROUP is an SQL keyword.
	Group    string    `json:"group" db:"group_name"`
	StreetID uuid.UUID `json:"streetId"`
	// HouseNumberID, when set, must reference a house number on StreetID.
	HouseNumberID *uuid.UUID `json:"houseNumberId,omitempty"`
	Latitude      float64    `json:"latitude"`
	Longitude     float64    `json:"longitude"`
	// ExternalID, when set, identifies the object in another system that
	// keeps it in sync, such as a tileserve-go instance. It is unique.
	ExternalID *string `json:"externalId,omitempty"`
	// CollectorID, when set, names the collector that owns the geo object;
	// only that collector's runs may change it.
	CollectorID *string `json:"collectorId,omitempty"`
}

// maxExternalIDLength bounds GeoObject.ExternalID.
const maxExternalIDLength = 255

// Validate reports whether g has all required fields and valid coordinates.
// Whether the referenced street and house number exist is checked on write.
func (g GeoObject) Validate() error {
	if g.Name == "" || g.Group == "" {
		return errors.New("name and group are required")
	}

	if g.StreetID == uuid.Nil {
		return errors.New("streetId is required")
	}

	if g.HouseNumberID != nil && *g.HouseNumberID == uuid.Nil {
		return errors.New("houseNumberId must be omitted or a valid id")
	}

	if g.Latitude < -90 || g.Latitude > 90 {
		return errors.New("latitude must be between -90 and 90")
	}

	if g.Longitude < -180 || g.Longitude > 180 {
		return errors.New("longitude must be between -180 and 180")
	}

	return g.ValidateExternalID()
}

// ValidateExternalID reports whether g's ExternalID is nil or 1 to 255 bytes
// long.
func (g GeoObject) ValidateExternalID() error {
	if g.ExternalID != nil && (*g.ExternalID == "" || len(*g.ExternalID) > maxExternalIDLength) {
		return errors.New("externalId must be omitted or 1 to 255 characters long")
	}

	return nil
}

var (
	// ErrHouseNumberNotFound is returned when a geo object references a house
	// number that does not exist.
	ErrHouseNumberNotFound = errors.New("referenced house number does not exist")

	// ErrHouseNumberNotOnStreet is returned when a geo object references a
	// house number that belongs to a different street than its streetId.
	ErrHouseNumberNotOnStreet = errors.New("referenced house number is not on the referenced street")

	// ErrExternalIDTaken is returned when a geo object's external ID is
	// already used by another geo object.
	ErrExternalIDTaken = errors.New("externalId is already used by another geo object")

	// ErrNameTaken is returned when another geo object in the same group
	// already has the geo object's name.
	ErrNameTaken = errors.New("name is already used by another geo object in this group")
)

// GeoObjectFilter narrows List results. Nil and empty fields are ignored.
// Name matches as a substring and Group in full, both case-insensitively.
// ExternalID matches in full and ExternalIDPrefix as a prefix, both
// case-sensitively.
type GeoObjectFilter struct {
	Name             string
	Group            string
	StreetID         *uuid.UUID
	HouseNumberID    *uuid.UUID
	ExternalID       string
	ExternalIDPrefix string
}

// MaxBulkDeleteGeoObjects caps the IDs plus external IDs of one
// GeoObjectRefs, keeping the DELETE well below PostgreSQL's limit of 65535
// bind parameters.
const MaxBulkDeleteGeoObjects = 10000

// GeoObjectRefs names geo objects by ID, by external ID, or both.
type GeoObjectRefs struct {
	IDs         []uuid.UUID `json:"ids"`
	ExternalIDs []string    `json:"externalIds"`
}

// Validate reports whether r names between 1 and MaxBulkDeleteGeoObjects geo
// objects with valid IDs and external IDs.
func (r GeoObjectRefs) Validate() error {
	total := len(r.IDs) + len(r.ExternalIDs)
	if total == 0 {
		return errors.New("at least one id or externalId is required")
	}

	if total > MaxBulkDeleteGeoObjects {
		return fmt.Errorf("at most %d ids and externalIds are allowed", MaxBulkDeleteGeoObjects)
	}

	for i, id := range r.IDs {
		if id == uuid.Nil {
			return fmt.Errorf("ids[%d] must be a valid id", i)
		}
	}

	for i, externalID := range r.ExternalIDs {
		if err := (GeoObject{ExternalID: &externalID}).ValidateExternalID(); err != nil {
			return fmt.Errorf("externalIds[%d]: %w", i, err)
		}
	}

	return nil
}
