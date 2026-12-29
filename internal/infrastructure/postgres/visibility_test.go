package postgres

import (
	"errors"
	"slices"
	"testing"

	"nilswitt.dev/tmd-address/internal/domain"
	"nilswitt.dev/tmd-address/internal/domain/contract"
)

const (
	// visShared is a street of a hidden collector with a house number of
	// someone else.
	visShared = "Vis Shared"
	// othersObject is a geo object of another collector than the hidden one.
	othersObject = "Vis B"
)

// lookups is what every lookup finds of a syncFixture's city, as sorted
// names and numbers.
type lookups struct {
	streets, cities, districts, numbers, objects []string
	search, nearest, nearestObjects              []string
}

// find runs every lookup for the fixture's city; the house numbers are those
// of the street visShared.
func (f *syncFixture) find(t *testing.T) lookups {
	t.Helper()

	ctx := t.Context()
	suggest, houseNumbers := NewSuggestStore(f.db), NewHouseNumberStore(f.db)

	streets, err1 := suggest.Streets(ctx, domain.SuggestQuery{Name: "Vis", City: f.city})
	cities, err2 := suggest.Cities(ctx, domain.SuggestQuery{Name: f.city})
	districts, err3 := suggest.Districts(ctx, domain.SuggestQuery{City: f.city})
	numbers, err4 := suggest.HouseNumbers(ctx, domain.SuggestQuery{Street: visShared, City: f.city})
	objects, err5 := suggest.GeoObjects(ctx, domain.SuggestQuery{Name: "Vis", City: f.city})
	search, err6 := houseNumbers.SearchAddresses(ctx, domain.AddressQuery{Street: "Vis "}, 1000)
	nearest, err7 := houseNumbers.Nearest(ctx, f.lat, f.lon, 5)
	nearestObjects, err8 := NewGeoObjectStore(f.db).Nearest(ctx, f.lat, f.lon, 5)

	if err := errors.Join(err1, err2, err3, err4, err5, err6, err7, err8); err != nil {
		t.Fatal(err)
	}

	l := lookups{cities: cities}
	for _, s := range streets {
		l.streets = append(l.streets, s.Name)
	}

	for _, d := range districts {
		l.districts = append(l.districts, d.Name)
	}

	for _, n := range numbers {
		l.numbers = append(l.numbers, n.Number)
	}

	for _, g := range objects {
		l.objects = append(l.objects, g.Name)
	}

	for _, m := range search {
		if m.City != f.city {
			continue
		}

		text := m.Street
		if m.HouseNumber != nil {
			text += " " + HouseNumberText(*m.HouseNumber, m.NumberAddition)
		}

		l.search = append(l.search, text)
	}

	// The nearest rows reach into other tests' patches of the globe.
	for _, n := range nearest {
		if n.Street.City == f.city {
			l.nearest = append(l.nearest, n.Street.Name+" "+HouseNumberText(n.HouseNumber.Number, nil))
		}
	}

	for _, n := range nearestObjects {
		if n.Street.City == f.city {
			l.nearestObjects = append(l.nearestObjects, n.GeoObject.Name)
		}
	}

	return l
}

func checkLookups(t *testing.T, when string, got, want lookups) {
	t.Helper()

	for _, c := range []struct {
		name      string
		got, want []string
	}{
		{"streets", got.streets, want.streets},
		{"cities", got.cities, want.cities},
		{"districts", got.districts, want.districts},
		{"house numbers", got.numbers, want.numbers},
		{"geo objects", got.objects, want.objects},
		{"address search", got.search, want.search},
		{"nearest house numbers", got.nearest, want.nearest},
		{"nearest geo objects", got.nearestObjects, want.nearestObjects},
	} {
		if !slices.Equal(slices.Sorted(slices.Values(c.got)), c.want) {
			t.Errorf("%s: %s = %q, want %q", when, c.name, c.got, c.want)
		}
	}
}

func TestCollectorStore_SetHidden(t *testing.T) {
	t.Parallel()

	f := newSyncFixture(t)
	other := f.id + "-other"
	f.addCollector(t, other)

	hide := func(id string, hidden bool) {
		t.Helper()

		c, err := f.cs.SetHidden(t.Context(), id, hidden)
		if err != nil || c.ID != id || c.Hidden != hidden {
			t.Fatalf("SetHidden(%s, %v) = %+v, %v", id, hidden, c, err)
		}
	}

	object := func(name, street string, meters float64) contract.GeoObject {
		g := f.geo("g", name, meters)
		g.Address = f.ref(street, nil)

		return g
	}

	// The collector owns all three streets. Someone else has a house number
	// on one and a geo object on another.
	own := contract.Output{
		Addresses:  []contract.Address{f.addr("Vis Own", 1, 0), f.addr(visShared, 1, 10), f.addr("Vis Place", 1, 15)},
		GeoObjects: []contract.GeoObject{object("Vis A", "Vis Own", 0)},
	}
	f.sync(t, own)
	f.syncAs(t, other, contract.Output{GeoObjects: []contract.GeoObject{object(othersObject, "Vis Place", 20)}})

	_, err := NewHouseNumberStore(f.db).Create(t.Context(), domain.HouseNumber{
		StreetID: f.street(t, visShared).ID, Number: 2, Postcode: "1", Latitude: f.lat, Longitude: f.lon,
	})
	if err != nil {
		t.Fatal(err)
	}

	all := lookups{
		streets: []string{"Vis Own", "Vis Place", visShared}, cities: []string{f.city}, districts: []string{syncDistrict},
		numbers: []string{"1", "2"}, objects: []string{"Vis A", othersObject},
		search:         []string{"Vis Own 1", "Vis Place 1", visShared + " 1", visShared + " 2"},
		nearest:        []string{"Vis Own 1", "Vis Place 1", visShared + " 1", visShared + " 2"},
		nearestObjects: []string{"Vis A", othersObject},
	}
	checkLookups(t, "before", f.find(t), all)

	// Hiding twice is harmless.
	hide(f.id, true)
	hide(f.id, true)

	rest := lookups{
		streets: []string{"Vis Place", visShared}, cities: []string{f.city}, districts: []string{syncDistrict},
		numbers: []string{"2"}, objects: []string{othersObject}, search: []string{"Vis Place", visShared + " 2"},
		nearest: []string{visShared + " 2"}, nearestObjects: []string{othersObject},
	}
	checkLookups(t, "hidden", f.find(t), rest)

	// Runs meanwhile keep the rows, and new ones are hidden too.
	own.Addresses = append(own.Addresses, f.addr("Vis New", 1, 30))
	f.sync(t, own)
	checkLookups(t, "after a run", f.find(t), rest)

	streets, err := NewStreetStore(f.db).List(t.Context(), domain.StreetFilter{City: f.city})
	if err != nil || len(streets) != 4 {
		t.Errorf("the street list = %+v, %v; want all 4 streets", streets, err)
	}

	hide(other, true)

	rest.streets, rest.objects, rest.nearestObjects = []string{visShared}, nil, nil
	rest.search = rest.nearest
	checkLookups(t, "both hidden", f.find(t), rest)

	hide(other, false)
	hide(f.id, false)

	all.streets = append([]string{"Vis New"}, all.streets...)
	all.search = append([]string{"Vis New 1"}, all.search...)
	all.nearest = append([]string{"Vis New 1"}, all.nearest...)
	checkLookups(t, "shown again", f.find(t), all)

	if _, err := f.cs.SetHidden(t.Context(), "nope-"+f.id, true); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown collector: err = %v, want ErrNotFound", err)
	}
}

// TestLookups_ManualRowsStayVisible hides a collector next to manual rows,
// whose collector_id is NULL.
func TestLookups_ManualRowsStayVisible(t *testing.T) {
	t.Parallel()

	f := newSyncFixture(t)

	in := bulkStreet(visShared, 5)
	in.City, in.District = f.city, syncDistrict
	in.HouseNumbers[0].Latitude, in.HouseNumbers[0].Longitude = f.lat, f.lon
	createBulk(t, f.db, []domain.BulkStreetInput{in})

	if _, err := f.cs.SetHidden(t.Context(), f.id, true); err != nil {
		t.Fatal(err)
	}

	checkLookups(t, "hidden", f.find(t), lookups{
		streets: []string{visShared}, cities: []string{f.city}, districts: []string{syncDistrict},
		numbers: []string{"5"}, search: []string{visShared + " 5"}, nearest: []string{visShared + " 5"},
	})
}

func TestOpen_DisablesJIT(t *testing.T) {
	t.Parallel()

	var jit string
	if err := openBenchDB(t).QueryRow(t.Context(), "SHOW jit").Scan(&jit); err != nil || jit != "off" {
		t.Errorf("jit = %q, %v; want off", jit, err)
	}
}
