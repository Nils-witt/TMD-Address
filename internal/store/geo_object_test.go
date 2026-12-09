package store

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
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

// geoObjectFixture holds two streets, created for one test, and the IDs of
// their house numbers.
type geoObjectFixture struct {
	db           *pgxpool.Pool
	tag          string
	streetA      uuid.UUID
	streetB      uuid.UUID
	houseA1      uuid.UUID
	houseA2      uuid.UUID
	houseB1      uuid.UUID
	geoObjects   *GeoObjectStore
	houseNumbers *HouseNumberStore
}

func newGeoObjectFixture(t *testing.T) geoObjectFixture {
	t.Helper()

	db := openBenchDB(t)
	tag := uuid.NewString()
	results := createBulk(t, db, []BulkStreetInput{
		bulkStreet("Geo A "+tag, 1, 2),
		bulkStreet("Geo B "+tag, 1),
	})

	return geoObjectFixture{
		db:           db,
		tag:          tag,
		streetA:      results[0].Street.ID,
		streetB:      results[1].Street.ID,
		houseA1:      results[0].HouseNumbers[0].ID,
		houseA2:      results[0].HouseNumbers[1].ID,
		houseB1:      results[1].HouseNumbers[0].ID,
		geoObjects:   NewGeoObjectStore(db),
		houseNumbers: NewHouseNumberStore(db),
	}
}

// create stores g and fails the test on error.
func (f geoObjectFixture) create(t *testing.T, g GeoObject) GeoObject {
	t.Helper()

	created, err := f.geoObjects.Create(t.Context(), g)
	if err != nil {
		t.Fatalf("Create(%+v): %v", g, err)
	}

	return created
}

// get returns the stored geo object with the given ID and fails the test on
// error.
func (f geoObjectFixture) get(t *testing.T, id uuid.UUID) GeoObject {
	t.Helper()

	g, err := f.geoObjects.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get(%s): %v", id, err)
	}

	return g
}

func TestGeoObjectStore_CreateAndUpdate(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)

	created := f.create(t, GeoObject{Name: "Hydrant", Group: "hydrants-" + f.tag, StreetID: f.streetA, HouseNumberID: &f.houseA1, Latitude: 50.1, Longitude: 7.1})
	if created.ID == uuid.Nil {
		t.Fatal("Create did not set an ID")
	}

	got := f.get(t, created.ID)
	if got.Name != "Hydrant" || got.HouseNumberID == nil || *got.HouseNumberID != f.houseA1 || got.Latitude != 50.1 {
		t.Errorf("Get = %+v, want %+v", got, created)
	}

	// Moving to another street without a house number clears the reference.
	update := GeoObject{Name: "Hydrant moved", Group: created.Group, StreetID: f.streetB, Latitude: 51, Longitude: 8}
	if _, err := f.geoObjects.Update(t.Context(), created.ID, update); err != nil {
		t.Fatal(err)
	}

	got = f.get(t, created.ID)
	if got.Name != update.Name || got.StreetID != f.streetB || got.HouseNumberID != nil || got.Latitude != 51 {
		t.Errorf("after Update, Get = %+v, want %+v", got, update)
	}
}

func TestGeoObjectStore_Delete(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	ctx := t.Context()
	created := f.create(t, GeoObject{Name: "Bench", Group: "benches-" + f.tag, StreetID: f.streetA})

	if err := f.geoObjects.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.geoObjects.Get(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Delete: error = %v, want ErrNotFound", err)
	}

	if err := f.geoObjects.Delete(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Delete: error = %v, want ErrNotFound", err)
	}

	if _, err := f.geoObjects.Update(ctx, created.ID, created); !errors.Is(err, ErrNotFound) {
		t.Errorf("Update after Delete: error = %v, want ErrNotFound", err)
	}
}

func TestGeoObjectStore_InvalidReferences(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	unknown := uuid.New()
	existing := f.create(t, GeoObject{Name: "Existing", Group: "g-" + f.tag, StreetID: f.streetA, Latitude: 50, Longitude: 7})

	tests := []struct {
		name     string
		input    GeoObject
		expected error
	}{
		{
			name:     "unknown street",
			input:    GeoObject{Name: "x", Group: "g", StreetID: unknown},
			expected: ErrStreetNotFound,
		},
		{
			name:     "unknown house number",
			input:    GeoObject{Name: "x", Group: "g", StreetID: f.streetA, HouseNumberID: &unknown},
			expected: ErrHouseNumberNotFound,
		},
		{
			name:     "house number on another street",
			input:    GeoObject{Name: "x", Group: "g", StreetID: f.streetA, HouseNumberID: &f.houseB1},
			expected: ErrHouseNumberNotOnStreet,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := f.geoObjects.Create(t.Context(), tt.input); !errors.Is(err, tt.expected) {
				t.Errorf("Create: error = %v, want %v", err, tt.expected)
			}

			if _, err := f.geoObjects.Update(t.Context(), existing.ID, tt.input); !errors.Is(err, tt.expected) {
				t.Errorf("Update: error = %v, want %v", err, tt.expected)
			}
		})
	}
}

func TestGeoObjectStore_NameUniquePerGroup(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	ctx := t.Context()
	group := "unique-" + f.tag
	first := f.create(t, GeoObject{Name: "Hydrant 1", Group: group, StreetID: f.streetA})
	second := f.create(t, GeoObject{Name: "Bench", Group: group, StreetID: f.streetA})

	// The same name in another group is allowed.
	f.create(t, GeoObject{Name: first.Name, Group: "other-" + f.tag, StreetID: f.streetA})

	taken := GeoObject{Name: first.Name, Group: group, StreetID: f.streetB}

	if _, err := f.geoObjects.Create(ctx, taken); !errors.Is(err, ErrNameTaken) {
		t.Errorf("Create with taken name = %v, want ErrNameTaken", err)
	}

	if _, err := f.geoObjects.Update(ctx, second.ID, taken); !errors.Is(err, ErrNameTaken) {
		t.Errorf("Update to taken name = %v, want ErrNameTaken", err)
	}

	if _, _, err := f.geoObjects.UpsertByExternalID(ctx, "unique:"+f.tag, taken); !errors.Is(err, ErrNameTaken) {
		t.Errorf("UpsertByExternalID with taken name = %v, want ErrNameTaken", err)
	}

	// Keeping its own name is no conflict.
	if _, err := f.geoObjects.Update(ctx, first.ID, taken); err != nil {
		t.Errorf("Update keeping own name: %v", err)
	}
}

func TestGeoObjectStore_List(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	hydrants := "Hydrants " + f.tag
	benches := "Benches " + f.tag

	// Names of the geo objects created below, without the tag suffix.
	const (
		bench        = "Bench"
		hydrantNorth = "Hydrant North"
		hydrantSouth = "Hydrant South"
	)

	f.create(t, GeoObject{Name: hydrantNorth + " " + f.tag, Group: hydrants, StreetID: f.streetA, HouseNumberID: &f.houseA1})
	f.create(t, GeoObject{Name: hydrantSouth + " " + f.tag, Group: hydrants, StreetID: f.streetB})
	f.create(t, GeoObject{Name: bench + " " + f.tag, Group: benches, StreetID: f.streetA, HouseNumberID: &f.houseA2})

	tests := []struct {
		name     string
		filter   GeoObjectFilter
		expected []string // name prefixes before the tag
	}{
		{
			name:     "name substring",
			filter:   GeoObjectFilter{Name: f.tag},
			expected: []string{bench, hydrantNorth, hydrantSouth},
		},
		{
			name:     "group is case-insensitive",
			filter:   GeoObjectFilter{Group: strings.ToUpper(hydrants)},
			expected: []string{hydrantNorth, hydrantSouth},
		},
		{
			name:     "group does not match a substring",
			filter:   GeoObjectFilter{Group: f.tag},
			expected: nil,
		},
		{
			name:     "street",
			filter:   GeoObjectFilter{StreetID: &f.streetA},
			expected: []string{bench, hydrantNorth},
		},
		{
			name:     "house number",
			filter:   GeoObjectFilter{HouseNumberID: &f.houseA1},
			expected: []string{hydrantNorth},
		},
		{
			name:     "group and street combine",
			filter:   GeoObjectFilter{Group: hydrants, StreetID: &f.streetB},
			expected: []string{hydrantSouth},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			list, err := f.geoObjects.List(t.Context(), tt.filter)
			if err != nil {
				t.Fatal(err)
			}

			got := []string{}
			for _, g := range list {
				got = append(got, strings.TrimSuffix(g.Name, " "+f.tag))
			}

			slices.Sort(got)

			if !slices.Equal(got, tt.expected) {
				t.Errorf("List(%+v) = %v, want %v", tt.filter, got, tt.expected)
			}
		})
	}
}

func TestGeoObjectStore_ReferenceDeletion(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	ctx := t.Context()

	onHouse := f.create(t, GeoObject{Name: "On house", Group: "g-" + f.tag, StreetID: f.streetA, HouseNumberID: &f.houseA1})
	onStreetB := f.create(t, GeoObject{Name: "On street B", Group: "g-" + f.tag, StreetID: f.streetB})

	// Deleting a house number keeps the geo object on its street.
	if err := f.houseNumbers.Delete(ctx, f.houseA1); err != nil {
		t.Fatal(err)
	}

	got, err := f.geoObjects.Get(ctx, onHouse.ID)
	if err != nil {
		t.Fatalf("Get after house number delete: %v", err)
	}

	if got.HouseNumberID != nil || got.StreetID != f.streetA {
		t.Errorf("after house number delete, Get = %+v, want street %s and no house number", got, f.streetA)
	}

	// Deleting a street deletes its geo objects.
	if err := NewStreetStore(f.db).Delete(ctx, f.streetB); err != nil {
		t.Fatal(err)
	}

	if _, err := f.geoObjects.Get(ctx, onStreetB.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after street delete: error = %v, want ErrNotFound", err)
	}
}

func TestGeoObjectStore_UpsertByExternalID(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	externalID := "test:" + f.tag + ":1"
	g := GeoObject{Name: "Synced", Group: "sync-" + f.tag, StreetID: f.streetA, Latitude: 50, Longitude: 7}

	created, isNew, err := f.geoObjects.UpsertByExternalID(t.Context(), externalID, g)
	if err != nil || !isNew {
		t.Fatalf("first UpsertByExternalID = (%v, %v), want created", isNew, err)
	}

	g.Name = "Synced renamed"

	updated, isNew, err := f.geoObjects.UpsertByExternalID(t.Context(), externalID, g)
	if err != nil || isNew || updated.ID != created.ID || updated.Name != g.Name {
		t.Fatalf("second UpsertByExternalID = (%+v, %v, %v), want update of %s", updated, isNew, err, created.ID)
	}

	// Updating by ID without an external ID keeps the stored one.
	g.Name = "Edited by hand"
	if _, err := f.geoObjects.Update(t.Context(), created.ID, g); err != nil {
		t.Fatal(err)
	}

	if got := f.get(t, created.ID); got.ExternalID == nil || *got.ExternalID != externalID {
		t.Errorf("after Update, ExternalID = %v, want %q", got.ExternalID, externalID)
	}
}

func TestGeoObjectStore_ExternalIDListAndDelete(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	prefix := "test:" + f.tag + ":"
	externalID := prefix + "1"

	synced := f.create(t, GeoObject{Name: "Synced", Group: "sync-" + f.tag, StreetID: f.streetA, ExternalID: &externalID})
	f.create(t, GeoObject{Name: "Other", Group: "sync-" + f.tag, StreetID: f.streetA})

	listed, err := f.geoObjects.List(t.Context(), GeoObjectFilter{ExternalIDPrefix: prefix})
	if err != nil || len(listed) != 1 || listed[0].ID != synced.ID {
		t.Fatalf("List by prefix = (%+v, %v), want only %s", listed, err, synced.ID)
	}

	duplicate := GeoObject{Name: "Dup", Group: "sync-" + f.tag, StreetID: f.streetA, ExternalID: &externalID}
	if _, err := f.geoObjects.Create(t.Context(), duplicate); !errors.Is(err, ErrExternalIDTaken) {
		t.Errorf("Create with taken external ID = %v, want ErrExternalIDTaken", err)
	}

	if err := f.geoObjects.DeleteByExternalID(t.Context(), externalID); err != nil {
		t.Fatal(err)
	}

	if err := f.geoObjects.DeleteByExternalID(t.Context(), externalID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second DeleteByExternalID = %v, want ErrNotFound", err)
	}
}

func TestGeoObjectStore_DeleteMany(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	ctx := t.Context()
	group := "bulk-" + f.tag
	externalID := "test:" + f.tag + ":bulk"

	byID := f.create(t, GeoObject{Name: "By ID", Group: group, StreetID: f.streetA})
	byExternalID := f.create(t, GeoObject{Name: "By external ID", Group: group, StreetID: f.streetA, ExternalID: &externalID})
	both := f.create(t, GeoObject{Name: "Both", Group: group, StreetID: f.streetB})
	kept := f.create(t, GeoObject{Name: "Kept", Group: group, StreetID: f.streetB})

	refs := GeoObjectRefs{
		// both is named twice and uuid.New() matches nothing; neither may
		// inflate the count.
		IDs:         []uuid.UUID{byID.ID, both.ID, both.ID, uuid.New()},
		ExternalIDs: []string{externalID, "test:" + f.tag + ":missing"},
	}

	deleted, err := f.geoObjects.DeleteMany(ctx, refs)
	if err != nil || deleted != 3 {
		t.Fatalf("DeleteMany = (%d, %v), want (3, nil)", deleted, err)
	}

	for _, g := range []GeoObject{byID, byExternalID, both} {
		if _, err := f.geoObjects.Get(ctx, g.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%s) after DeleteMany: error = %v, want ErrNotFound", g.Name, err)
		}
	}

	f.get(t, kept.ID)

	if deleted, err := f.geoObjects.DeleteMany(ctx, refs); err != nil || deleted != 0 {
		t.Errorf("repeated DeleteMany = (%d, %v), want (0, nil)", deleted, err)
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
