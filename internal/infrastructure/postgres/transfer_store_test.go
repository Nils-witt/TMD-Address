package postgres

import (
	"slices"
	"testing"

	"nilswitt.dev/tmd-address/internal/domain"
)

// inCity returns the part of e in city.
func inCity(e domain.Export, city string) domain.Export {
	out := e
	out.Streets = slices.DeleteFunc(slices.Clone(e.Streets), func(s domain.ExportStreet) bool { return s.City != city })

	return out
}

func TestTransferExport_FiltersBySource(t *testing.T) {
	t.Parallel()

	f := newOwnershipFixture(t)
	all := slices.Concat(summary(manualStreet, "1", "on manual"), summary(ownedStreet, "1", ownedGeoName))

	tests := []struct {
		name   string
		filter domain.SourceFilter
		want   []string
	}{
		{"everything", domain.SourceFilter{}, all},
		{"manual rows", domain.SourceFilter{Manual: true}, summary(manualStreet, "1")},
		// The collector's geo object on the manual street brings that street
		// and its house number along.
		{"collector", domain.SourceFilter{Collectors: []string{f.id}}, all},
		{"other collector", domain.SourceFilter{Collectors: []string{"none-" + f.id}}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			doc, err := NewTransferStore(f.db).Export(t.Context(), tt.filter)
			if err != nil {
				t.Fatal(err)
			}

			if got := summarize(inCity(doc, f.city)); !slices.Equal(got, tt.want) {
				t.Errorf("Export = %v, want %v", got, tt.want)
			}

			if err := doc.Validate(); err != nil {
				t.Errorf("exported document is invalid: %v", err)
			}
		})
	}
}

// exportCopy exports f's rows (all of them, as the collector's geo object
// is on the manual street) and moves them to a city of their own, with
// geo objects of their own, so importing them creates new rows. It removes
// those rows when t ends.
func exportCopy(t *testing.T, f ownershipFixture) domain.Export {
	t.Helper()

	doc, err := NewTransferStore(f.db).Export(t.Context(), domain.SourceFilter{Collectors: []string{f.id}})
	if err != nil {
		t.Fatal(err)
	}

	doc = inCity(doc, f.city)
	city := "Copy " + f.city

	for i := range doc.Streets {
		s := &doc.Streets[i]
		s.City = city

		for j := range s.GeoObjects {
			s.GeoObjects[j].Group = "copy " + s.GeoObjects[j].Group
			s.GeoObjects[j].ExternalID = nil
		}
	}

	t.Cleanup(func() { execT(t, f.db, "DELETE FROM streets WHERE city = $1", city) })

	return doc
}

func wantImportStats(t *testing.T, what string, got, want domain.ImportEntityStats) {
	t.Helper()

	if got != want {
		t.Errorf("%s = %+v, want %+v", what, got, want)
	}
}

func TestTransferImport_CreatesThenMatches(t *testing.T) {
	t.Parallel()

	f := newOwnershipFixture(t)
	ts := NewTransferStore(f.db)
	doc := exportCopy(t, f)
	city := doc.Streets[0].City

	dry, err := ts.Import(t.Context(), doc, domain.ImportOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}

	wantImportStats(t, "dry run streets", dry.Streets, domain.ImportEntityStats{Created: 2})
	wantImportStats(t, "dry run house numbers", dry.HouseNumbers, domain.ImportEntityStats{Created: 2})
	wantImportStats(t, "dry run geo objects", dry.GeoObjects, domain.ImportEntityStats{Created: 2})

	if count := countT(t, f.db, "SELECT count(*) FROM streets WHERE city = $1", city); count != 0 {
		t.Fatalf("a dry run left %d streets", count)
	}

	created, err := ts.Import(t.Context(), doc, domain.ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if dry.DryRun = false; created != dry {
		t.Errorf("import = %+v, want what the dry run said: %+v", created, dry)
	}

	// Imported rows are manual, whoever owned them before.
	if owned := countT(t, f.db, "SELECT count(*) FROM streets WHERE city = $1 AND collector_id IS NOT NULL", city); owned != 0 {
		t.Errorf("%d imported streets have a collector", owned)
	}

	again, err := ts.Import(t.Context(), doc, domain.ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}

	wantImportStats(t, "streets again", again.Streets, domain.ImportEntityStats{Unchanged: 2})
	wantImportStats(t, "house numbers again", again.HouseNumbers, domain.ImportEntityStats{Unchanged: 2})
	wantImportStats(t, "geo objects again", again.GeoObjects, domain.ImportEntityStats{Unchanged: 2})

	doc.Streets[0].HouseNumbers[0].Postcode = "99999"
	doc.Streets[0].GeoObjects[0].Longitude++

	skipped, err := ts.Import(t.Context(), doc, domain.ImportOptions{Mode: domain.ImportSkip})
	if err != nil {
		t.Fatal(err)
	}

	wantImportStats(t, "skipped house numbers", skipped.HouseNumbers, domain.ImportEntityStats{Unchanged: 1, Skipped: 1})
	wantImportStats(t, "skipped geo objects", skipped.GeoObjects, domain.ImportEntityStats{Unchanged: 1, Skipped: 1})

	updated, err := ts.Import(t.Context(), doc, domain.ImportOptions{Mode: domain.ImportUpdate})
	if err != nil {
		t.Fatal(err)
	}

	wantImportStats(t, "updated house numbers", updated.HouseNumbers, domain.ImportEntityStats{Unchanged: 1, Updated: 1})
	wantImportStats(t, "updated geo objects", updated.GeoObjects, domain.ImportEntityStats{Unchanged: 1, Updated: 1})

	h, err := queryOne[domain.HouseNumber](t.Context(), f.db, "SELECT "+houseNumberColumns+` FROM house_numbers
		WHERE street_id IN (SELECT id FROM streets WHERE city = $1 AND name = $2) LIMIT 1`, city, doc.Streets[0].Name)
	if err != nil || h.Postcode != "99999" {
		t.Errorf("updated house number = %+v (err %v), want postcode 99999", h, err)
	}
}

func TestTransferImport_LeavesCollectorRowsAlone(t *testing.T) {
	t.Parallel()

	f := newOwnershipFixture(t)
	ts := NewTransferStore(f.db)

	doc, err := ts.Export(t.Context(), domain.SourceFilter{Collectors: []string{f.id}})
	if err != nil {
		t.Fatal(err)
	}

	doc = inCity(doc, f.city)
	for i := range doc.Streets {
		doc.Streets[i].Latitude++
	}

	result, err := ts.Import(t.Context(), doc, domain.ImportOptions{Mode: domain.ImportUpdate, Filter: domain.SourceFilter{Collectors: []string{f.id}}})
	if err != nil {
		t.Fatal(err)
	}

	// The manual street comes along for the collector's geo object on it,
	// and so is updated; the collector's street is not.
	wantImportStats(t, "streets", result.Streets, domain.ImportEntityStats{Updated: 1, Skipped: 1})
	wantImportStats(t, "geo objects", result.GeoObjects, domain.ImportEntityStats{Unchanged: 2})

	if got := f.street(t, ownedStreet); got.Latitude != f.owned.Latitude {
		t.Errorf("collector's street moved to %v, want %v", got.Latitude, f.owned.Latitude)
	}
}
