package domain

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestGeoObject_Validate(t *testing.T) {
	t.Parallel()

	valid := GeoObject{Name: "Hydrant 1", Group: "hydrants", StreetID: uuid.New(), Latitude: 50, Longitude: 7}
	houseNumberID := uuid.New()

	tests := []struct {
		name      string
		modify    func(g *GeoObject)
		expectErr bool
	}{
		{name: "valid without house number", modify: func(*GeoObject) {}},
		{name: "valid with house number", modify: func(g *GeoObject) { g.HouseNumberID = &houseNumberID }},
		{name: "missing name", modify: func(g *GeoObject) { g.Name = "" }, expectErr: true},
		{name: "missing group", modify: func(g *GeoObject) { g.Group = "" }, expectErr: true},
		{name: "missing street id", modify: func(g *GeoObject) { g.StreetID = uuid.Nil }, expectErr: true},
		{name: "nil uuid house number id", modify: func(g *GeoObject) { g.HouseNumberID = &uuid.Nil }, expectErr: true},
		{name: "latitude too large", modify: func(g *GeoObject) { g.Latitude = 90.1 }, expectErr: true},
		{name: "latitude too small", modify: func(g *GeoObject) { g.Latitude = -90.1 }, expectErr: true},
		{name: "longitude too large", modify: func(g *GeoObject) { g.Longitude = 180.1 }, expectErr: true},
		{name: "longitude too small", modify: func(g *GeoObject) { g.Longitude = -180.1 }, expectErr: true},
		{name: "boundary coordinates", modify: func(g *GeoObject) { g.Latitude, g.Longitude = -90, 180 }},
		{name: "valid external id", modify: func(g *GeoObject) { g.ExternalID = new("tileserve:a:b") }},
		{name: "empty external id", modify: func(g *GeoObject) { g.ExternalID = new("") }, expectErr: true},
		{name: "too long external id", modify: func(g *GeoObject) { g.ExternalID = new(strings.Repeat("x", 256)) }, expectErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			g := valid
			tt.modify(&g)

			err := g.Validate()
			if (err != nil) != tt.expectErr {
				t.Errorf("Validate() error = %v, expectErr %v", err, tt.expectErr)
			}
		})
	}
}

func TestGeoObjectRefs_Validate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		refs      GeoObjectRefs
		expectErr bool
	}{
		{name: "ids only", refs: GeoObjectRefs{IDs: []uuid.UUID{uuid.New()}}},
		{name: "external ids only", refs: GeoObjectRefs{ExternalIDs: []string{"a"}}},
		{name: "empty", refs: GeoObjectRefs{}, expectErr: true},
		{name: "nil id", refs: GeoObjectRefs{IDs: []uuid.UUID{uuid.Nil}}, expectErr: true},
		{name: "empty external id", refs: GeoObjectRefs{ExternalIDs: []string{""}}, expectErr: true},
		{name: "too many", refs: GeoObjectRefs{IDs: make([]uuid.UUID, MaxBulkDeleteGeoObjects), ExternalIDs: []string{"a"}}, expectErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := tt.refs.Validate(); (err != nil) != tt.expectErr {
				t.Errorf("Validate() error = %v, expectErr %v", err, tt.expectErr)
			}
		})
	}
}
