package postgres_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/internal/domain"
	"nilswitt.dev/tmd-address/internal/domain/contract"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres/postgrestest"
)

// The collectors of openSources.
const (
	sourceA = "a"
	sourceB = "b"
)

// openSources returns a database of its own, since deleting manual rows
// reaches those of every other test, with these rows:
//
//	Manual       manual      1 manual, 2 manual     geo of a at 1, geo of manual at 2
//	Shared       a           1 a, 2 manual
//	Only A       a           1 a                    geo of a at 1
//	Only B       b           1 b
func openSources(t *testing.T) *pgxpool.Pool {
	t.Helper()

	db := postgrestest.OpenIsolated(t)

	for _, sql := range []string{
		`INSERT INTO collectors (id, path, status, discovered_at, updated_at)
			SELECT id, '/' || id, 'ok', now(), now() FROM unnest(ARRAY['a', 'b']) AS id`,
		`INSERT INTO streets (name, district, city, country, latitude, longitude, collector_id)
			SELECT name, 'D', 'C', 'XX', 50, 7, owner
			FROM (VALUES ('Manual', NULL), ('Shared', 'a'), ('Only A', 'a'), ('Only B', 'b')) AS v (name, owner)`,
		`INSERT INTO house_numbers (street_id, number, postcode, latitude, longitude, collector_id)
			SELECT s.id, v.number, '1', 50, 7, v.owner
			FROM (VALUES ('Manual', 1, NULL), ('Manual', 2, NULL), ('Shared', 1, 'a'), ('Shared', 2, NULL),
				('Only A', 1, 'a'), ('Only B', 1, 'b')) AS v (street, number, owner)
			JOIN streets s ON s.name = v.street`,
		`INSERT INTO geo_objects (name, group_name, street_id, house_number_id, latitude, longitude, collector_id)
			SELECT v.name, 'g', h.street_id, h.id, 50, 7, v.owner
			FROM (VALUES ('a on manual', 'Manual', 1, 'a'), ('manual', 'Manual', 2, NULL), ('a', 'Only A', 1, 'a'))
				AS v (name, street, number, owner)
			JOIN streets s ON s.name = v.street
			JOIN house_numbers h ON h.street_id = s.id AND h.number = v.number`,
	} {
		if _, err := db.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}

	return db
}

// remaining lists the rows of db as "street", "street/number" and
// "street/geo object", each followed by its collector, if any.
func remaining(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()

	doc, err := postgres.NewTransferStore(db).Export(t.Context(), domain.SourceFilter{})
	if err != nil {
		t.Fatal(err)
	}

	rows := []string{}
	add := func(name string, owner *string) {
		if owner != nil {
			name += " (" + *owner + ")"
		}

		rows = append(rows, name)
	}

	for _, s := range doc.Streets {
		add(s.Name, s.CollectorID)

		for _, h := range s.HouseNumbers {
			add(s.Name+"/"+strconv.Itoa(h.Number), h.CollectorID)
		}

		for _, g := range s.GeoObjects {
			add(s.Name+"/"+g.Name, g.CollectorID)
		}
	}

	return rows
}

func TestTransferStore_Delete(t *testing.T) {
	t.Parallel()

	type stats = domain.DeleteEntityStats

	tests := []struct {
		name   string
		filter domain.SourceFilter
		want   domain.DeleteResult
		left   []string
	}{
		{
			name:   "manual rows",
			filter: domain.SourceFilter{Manual: true},
			want: domain.DeleteResult{
				Streets: stats{Kept: 1}, HouseNumbers: stats{Deleted: 2, Kept: 1}, GeoObjects: stats{Deleted: 1},
			},
			left: []string{
				"Manual", "Manual/1", "Manual/a on manual (a)", "Only A (a)", "Only A/1 (a)", "Only A/a (a)",
				"Only B (b)", "Only B/1 (b)", "Shared (a)", "Shared/1 (a)",
			},
		},
		{
			name:   "one collector",
			filter: domain.SourceFilter{Collectors: []string{sourceA}},
			want: domain.DeleteResult{
				Streets: stats{Deleted: 1, Kept: 1}, HouseNumbers: stats{Deleted: 2}, GeoObjects: stats{Deleted: 2},
			},
			left: []string{
				"Manual", "Manual/1", "Manual/2", "Manual/manual", "Only B (b)", "Only B/1 (b)", "Shared (a)", "Shared/2",
			},
		},
		{
			name:   "manual rows and a collector",
			filter: domain.SourceFilter{Manual: true, Collectors: []string{sourceA}},
			want: domain.DeleteResult{
				Streets: stats{Deleted: 3}, HouseNumbers: stats{Deleted: 5}, GeoObjects: stats{Deleted: 3},
			},
			left: []string{"Only B (b)", "Only B/1 (b)"},
		},
		{
			name:   "several collectors",
			filter: domain.SourceFilter{Collectors: []string{sourceB, sourceA}},
			want: domain.DeleteResult{
				Streets: stats{Deleted: 2, Kept: 1}, HouseNumbers: stats{Deleted: 3}, GeoObjects: stats{Deleted: 2},
			},
			left: []string{"Manual", "Manual/1", "Manual/2", "Manual/manual", "Shared (a)", "Shared/2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db := openSources(t)
			ts := postgres.NewTransferStore(db)
			before := remaining(t, db)

			dry, err := ts.Delete(t.Context(), domain.DeleteOptions{Filter: tt.filter, DryRun: true})
			if err != nil {
				t.Fatal(err)
			}

			if got := remaining(t, db); !slices.Equal(got, before) {
				t.Fatalf("a dry run left %v, want %v", got, before)
			}

			got, err := ts.Delete(t.Context(), domain.DeleteOptions{Filter: tt.filter})
			if err != nil {
				t.Fatal(err)
			}

			if got != tt.want {
				t.Errorf("Delete = %+v, want %+v", got, tt.want)
			}

			if !dry.DryRun {
				t.Error("the dry run's result doesn't say it was one")
			}

			if dry.DryRun = false; dry != got {
				t.Errorf("dry run = %+v, want what the deletion did: %+v", dry, got)
			}

			if left := remaining(t, db); !slices.Equal(left, tt.left) {
				t.Errorf("rows left = %v, want %v", left, tt.left)
			}
		})
	}
}

func TestTransferStore_Delete_Refuses(t *testing.T) {
	t.Parallel()

	db := openSources(t)
	before := remaining(t, db)

	if _, err := postgres.NewCollectorStore(db).CreateRun(t.Context(), sourceB, "test"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		filter domain.SourceFilter
		want   error
	}{
		{"no source", domain.SourceFilter{}, domain.ErrNoSource},
		{"unknown collector", domain.SourceFilter{Collectors: []string{sourceA, "nope"}}, domain.ErrNotFound},
		{"running collector", domain.SourceFilter{Manual: true, Collectors: []string{sourceA, sourceB}}, domain.ErrRunActive},
	}

	for _, tt := range tests {
		if _, err := postgres.NewTransferStore(db).Delete(t.Context(), domain.DeleteOptions{Filter: tt.filter}); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
	}

	if got := remaining(t, db); !slices.Equal(got, before) {
		t.Errorf("rows left = %v, want %v", got, before)
	}
}

// TestTransferStore_Delete_NextRunRestores checks that a collector still owns
// what was kept, so its next run fills in the rest without conflicts.
func TestTransferStore_Delete_NextRunRestores(t *testing.T) {
	t.Parallel()

	db := openSources(t)

	if _, err := postgres.NewTransferStore(db).Delete(t.Context(), domain.DeleteOptions{
		Filter: domain.SourceFilter{Collectors: []string{sourceA}},
	}); err != nil {
		t.Fatal(err)
	}

	_, issues, err := postgres.NewCollectorStore(db).Sync(t.Context(), sourceA, contract.Output{
		ContractVersion: contract.Version,
		Addresses: []contract.Address{{
			Street: "Shared", District: "D", City: "C", Country: "XX", Number: 1, Postcode: "1",
			Latitude: new(50.0), Longitude: new(7.0),
		}},
	}, domain.SyncOptions{})
	if err != nil || len(issues) > 0 {
		t.Fatalf("Sync: err = %v, issues = %+v", err, issues)
	}

	if got := remaining(t, db); !slices.Contains(got, "Shared/1 (a)") {
		t.Errorf("rows = %v, want the collector's house number back", got)
	}
}
