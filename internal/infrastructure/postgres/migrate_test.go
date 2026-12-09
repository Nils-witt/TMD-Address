package postgres

import (
	"context"
	_ "embed"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed testdata/schema_gorm.sql
var gormSchema string

// openIsolatedDB returns a pool whose tables live in a fresh, unmigrated
// schema of the test database, dropped when the test ends. Unlike openBenchDB,
// it lets a test break the schema or start from an old one.
func openIsolatedDB(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("ADDRESS_SERV_TEST_DSN")
	if dsn == "" {
		t.Skip("ADDRESS_SERV_TEST_DSN not set")
	}

	// Creates the extensions in public, where the isolated schema's
	// search_path finds them, before any parallel test needs them.
	openBenchDB(t)

	admin, err := Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(admin.Close)

	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}

	// The test's context is cancelled by the time cleanups run.
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}

	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()

	db, err := Open(t.Context(), u.String())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(db.Close)

	return db
}

func TestMigrate_Idempotent(t *testing.T) {
	t.Parallel()

	db := openIsolatedDB(t)

	for range 2 {
		if err := Migrate(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}

	for _, index := range []string{
		houseNumbersStreetNumberKey, houseNumbersExternalIDKey, streetsExternalIDKey, collectorRunsActiveKey,
	} {
		exists := countT(t, db, "SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = $1", index)
		if exists != 1 {
			t.Errorf("index %s missing after Migrate", index)
		}
	}
}

// TestMigrate_Concurrently starts instances together, as replicas do: goose's
// advisory lock must keep them from applying the baseline twice.
func TestMigrate_Concurrently(t *testing.T) {
	t.Parallel()

	db := openIsolatedDB(t)

	const instances = 4

	var wg sync.WaitGroup

	errs := make([]error, instances)

	for i := range instances {
		wg.Go(func() { errs[i] = Migrate(t.Context(), db) })
	}

	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("Migrate %d: %v", i, err)
		}
	}
}

// TestMigrate_KitTokensDown rolls 00002 back and forward again: the old
// token table must come back, and tmd-kit's tables be created afresh.
func TestMigrate_KitTokensDown(t *testing.T) {
	t.Parallel()

	db := openIsolatedDB(t)
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}

	sqlDB := stdlib.OpenDBFromPool(db)

	t.Cleanup(func() { _ = sqlDB.Close() })

	provider, err := newMigrationProvider(sqlDB)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := provider.DownTo(t.Context(), 1); err != nil {
		t.Fatalf("migrate down to the baseline: %v", err)
	}

	hasColumn := func(table, column string) bool {
		return countT(t, db, `SELECT count(*) FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, table, column) == 1
	}

	if !hasColumn("api_tokens", "owner_sub") || hasColumn("api_tokens", "owner") {
		t.Fatal("down did not restore the old api_tokens table")
	}

	if err := Migrate(t.Context(), db); err != nil {
		t.Fatalf("migrate up again: %v", err)
	}

	if !hasColumn("api_tokens", "owner") || !hasColumn("mcp_token_scopes", "scope") {
		t.Fatal("up did not create tmd-kit's token tables")
	}
}

// TestMigrate_AdoptsGormSchema migrates a database the last GORM release
// left behind: the baseline must find everything in place and end with the
// schema a fresh database gets.
func TestMigrate_AdoptsGormSchema(t *testing.T) {
	t.Parallel()

	fresh := openIsolatedDB(t)
	if err := Migrate(t.Context(), fresh); err != nil {
		t.Fatal(err)
	}

	adopted := openIsolatedDB(t)
	if _, err := adopted.Exec(t.Context(), gormSchema); err != nil {
		t.Fatalf("load the GORM schema: %v", err)
	}

	for range 2 {
		if err := Migrate(t.Context(), adopted); err != nil {
			t.Fatal(err)
		}
	}

	if diff := diffLines(describeSchema(t, fresh), describeSchema(t, adopted)); len(diff) > 0 {
		t.Errorf("the adopted schema differs from a fresh one:\n%s", strings.Join(diff, "\n"))
	}
}

// describeSchema lists the columns, indexes and constraints of db's schema,
// without its name, so two schemas compare.
func describeSchema(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()

	queries := []string{
		`SELECT format('column %s.%s %s nullable=%s default=%s', table_name, column_name, data_type, is_nullable,
			coalesce(column_default, '-'))
		FROM information_schema.columns WHERE table_schema = current_schema()`,
		`SELECT format('index %s %s', indexname, replace(indexdef, current_schema() || '.', ''))
		FROM pg_indexes WHERE schemaname = current_schema()`,
		`SELECT format('constraint %s.%s %s', c.conrelid::regclass, c.conname, pg_get_constraintdef(c.oid))
		FROM pg_constraint c WHERE c.connamespace = current_schema()::regnamespace`,
	}

	var lines []string

	for _, q := range queries {
		got, err := queryColumn[string](t.Context(), db, q)
		if err != nil {
			t.Fatalf("describe schema: %v", err)
		}

		lines = append(lines, got...)
	}

	slices.Sort(lines)

	return lines
}

func diffLines(want, got []string) []string {
	var diff []string

	for _, l := range want {
		if !slices.Contains(got, l) {
			diff = append(diff, "missing: "+l)
		}
	}

	for _, l := range got {
		if !slices.Contains(want, l) {
			diff = append(diff, "unexpected: "+l)
		}
	}

	return diff
}

func TestHouseNumberStore_UniquePerStreet(t *testing.T) {
	t.Parallel()

	f := newGeoObjectFixture(t)
	ctx := t.Context()
	existing := f.get(t, f.create(t, domain.GeoObject{Name: "n", Group: "g-" + f.tag, StreetID: f.streetA, HouseNumberID: &f.houseA1, Latitude: 1, Longitude: 1}).ID)

	h, err := f.houseNumbers.Get(ctx, *existing.HouseNumberID)
	if err != nil {
		t.Fatal(err)
	}

	addition := "b"

	tests := []struct {
		name    string
		create  domain.HouseNumber
		wantErr error
	}{
		{name: "same number", create: domain.HouseNumber{StreetID: f.streetA, Number: h.Number, Postcode: "1", Latitude: 1, Longitude: 1}, wantErr: domain.ErrHouseNumberAlreadyExists},
		{name: "same number on another street", create: domain.HouseNumber{StreetID: f.streetB, Number: h.Number + 100, Postcode: "1", Latitude: 1, Longitude: 1}},
		{name: "same number with addition", create: domain.HouseNumber{StreetID: f.streetA, Number: h.Number, NumberAddition: &addition, Postcode: "1", Latitude: 1, Longitude: 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := f.houseNumbers.Create(ctx, tt.create)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Create = %v, want %v", err, tt.wantErr)
			}
		})
	}

	// Renumbering onto a taken number conflicts too.
	other, err := f.houseNumbers.Get(ctx, f.houseA2)
	if err != nil {
		t.Fatal(err)
	}

	other.Number = h.Number
	if _, err := f.houseNumbers.Update(ctx, other.ID, other); !errors.Is(err, domain.ErrHouseNumberAlreadyExists) {
		t.Errorf("Update = %v, want %v", err, domain.ErrHouseNumberAlreadyExists)
	}
}

func TestBulkStreetInput_RejectsRepeatedNumber(t *testing.T) {
	t.Parallel()

	in := bulkStreet("Twice", 3, 3)
	if err := in.Validate(); !errors.Is(err, domain.ErrHouseNumberAlreadyExists) {
		t.Errorf("Validate = %v, want %v", err, domain.ErrHouseNumberAlreadyExists)
	}

	addition := "a"
	in.HouseNumbers[1].NumberAddition = &addition

	if err := in.Validate(); err != nil {
		t.Errorf("Validate with distinct additions = %v", err)
	}
}
