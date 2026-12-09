package postgres

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The benchmarks and store tests run against a real PostgreSQL database,
// seeded with roughly the size of the Bonn import (5,000 streets, 75,000 house
// numbers). They are skipped unless ADDRESS_SERV_TEST_DSN is set. They migrate
// the database and write to and delete from its tables, so never point it at
// one holding data you want to keep:
//
//	ADDRESS_SERV_TEST_DSN=postgres://bench:bench@localhost:55432/bench \
//	  go test -run '^$' -bench . -benchmem ./internal/infrastructure/postgres
const (
	benchStreets             = 5000
	benchHouseNumbersPerStrt = 15
	benchDistricts           = 20
)

var (
	benchOnce    sync.Once
	benchDB      *pgxpool.Pool
	errBenchSeed error
	benchStreet  domain.Street
	benchSeq     atomic.Int64
)

func openBenchDB(tb testing.TB) *pgxpool.Pool {
	tb.Helper()

	dsn := os.Getenv("ADDRESS_SERV_TEST_DSN")
	if dsn == "" {
		tb.Skip("ADDRESS_SERV_TEST_DSN not set")
	}

	benchOnce.Do(func() { benchDB, errBenchSeed = seedBenchDB(dsn) })

	if errBenchSeed != nil {
		tb.Fatal(errBenchSeed)
	}

	return benchDB
}

func seedBenchDB(dsn string) (*pgxpool.Pool, error) {
	ctx := context.Background()

	db, err := Open(ctx, dsn)
	if err != nil {
		return nil, err
	}

	if err := Migrate(ctx, db); err != nil {
		return nil, err
	}

	// The seed of an earlier run; every other test removes what it creates.
	if _, err := db.Exec(ctx, "DELETE FROM streets WHERE city = 'Bonn' AND name LIKE '% seed-%'"); err != nil {
		return nil, err
	}

	inputs := benchInputs("seed", benchStreets, benchHouseNumbersPerStrt)
	for start := 0; start < len(inputs); start += 200 {
		if _, err := NewBulkStore(db).Create(ctx, inputs[start:min(start+200, len(inputs))]); err != nil {
			return nil, err
		}
	}

	if _, err := db.Exec(ctx, "ANALYZE"); err != nil {
		return nil, err
	}

	benchStreet, err = queryOne[domain.Street](ctx, db, "SELECT "+streetColumns+" FROM streets LIMIT 1")

	return db, err
}

var (
	benchStems    = []string{"Haupt", "Berg", "Kirch", "Linden", "Garten", "Wald", "Schul", "Bach", "Markt", "Rosen", "Ahorn", "Birken", "Eichen", "Mühlen", "Rhein", "Sieg", "Burg", "Kloster", "Wiesen", "Feld"}
	benchSuffixes = []string{"straße", "weg", "allee", "platz", "gasse", "ring", "pfad", "ufer"}
)

// benchInputs returns n distinct streets, each with perStreet house numbers.
// tag keeps names from different calls apart.
func benchInputs(tag string, n, perStreet int) []domain.BulkStreetInput {
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // deterministic test data

	inputs := make([]domain.BulkStreetInput, n)
	for i := range inputs {
		hns := make([]domain.BulkHouseNumberInput, perStreet)
		for j := range hns {
			hns[j] = domain.BulkHouseNumberInput{Number: j + 1, Postcode: "531" + strconv.Itoa(10+i%20), Latitude: 50.7, Longitude: 7.1}
		}

		inputs[i] = domain.BulkStreetInput{
			City:         "Bonn",
			District:     fmt.Sprintf("District %02d", i%benchDistricts),
			Name:         fmt.Sprintf("%s%s %s-%d", benchStems[rng.IntN(len(benchStems))], benchSuffixes[rng.IntN(len(benchSuffixes))], tag, i),
			Country:      "Germany",
			Latitude:     50.7,
			Longitude:    7.1,
			HouseNumbers: hns,
		}
	}

	return inputs
}

func BenchmarkStreetList(b *testing.B) {
	st := NewStreetStore(openBenchDB(b))

	cases := []struct {
		name   string
		filter domain.StreetFilter
	}{
		{"all", domain.StreetFilter{}},
		{"name", domain.StreetFilter{Name: "lindenweg"}},
		{"district", domain.StreetFilter{District: "district 07"}},
		{"name+city", domain.StreetFilter{Name: "mühlenring", City: "bonn"}},
	}

	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := st.List(b.Context(), c.filter); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkListCities(b *testing.B) {
	st := NewStreetStore(openBenchDB(b))

	for b.Loop() {
		if _, err := st.ListCities(b.Context(), "bon"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkListDistricts(b *testing.B) {
	st := NewStreetStore(openBenchDB(b))

	for b.Loop() {
		if _, err := st.ListDistricts(b.Context(), domain.DistrictFilter{Name: "rict 1", City: "bonn"}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHouseNumberListByStreet(b *testing.B) {
	hs := NewHouseNumberStore(openBenchDB(b))
	id := benchStreet.ID

	for b.Loop() {
		if _, err := hs.List(b.Context(), domain.HouseNumberFilter{StreetID: &id}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStreetUpdate(b *testing.B) {
	st := NewStreetStore(openBenchDB(b))
	s := benchStreet

	for b.Loop() {
		if _, err := st.Update(b.Context(), s.ID, s); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHouseNumberCreate(b *testing.B) {
	db := openBenchDB(b)
	hs := NewHouseNumberStore(db)
	h := domain.HouseNumber{StreetID: benchStreet.ID, Number: 999, Postcode: "53111", Latitude: 50.7, Longitude: 7.1}

	b.Cleanup(func() { execT(b, db, "DELETE FROM house_numbers WHERE number = 999") })

	for b.Loop() {
		if _, err := hs.Create(b.Context(), h); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkBulkCreate mirrors one request of import/bonn.py: 200 streets with
// their house numbers.
func BenchmarkBulkCreate(b *testing.B) {
	db := openBenchDB(b)
	bs := NewBulkStore(db)

	for b.Loop() {
		b.StopTimer()

		inputs := benchInputs(fmt.Sprintf("bulk%d", benchSeq.Add(1)), 200, benchHouseNumbersPerStrt)

		b.StartTimer()

		results, err := bs.Create(b.Context(), inputs)
		if err != nil {
			b.Fatal(err)
		}

		b.StopTimer()

		ids := make([]uuid.UUID, len(results))
		for i, r := range results {
			ids[i] = r.Street.ID
		}

		execT(b, db, "DELETE FROM streets WHERE id = ANY($1)", ids)

		b.StartTimer()
	}
}

// execT runs sql on db, failing tb on an error. It runs in cleanups too,
// when tb's context is already cancelled.
func execT(tb testing.TB, db *pgxpool.Pool, sql string, args ...any) {
	tb.Helper()

	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		tb.Error(err)
	}
}

// countT returns the count(*) that sql, a SELECT count(*), reads.
func countT(tb testing.TB, db *pgxpool.Pool, sql string, args ...any) int {
	tb.Helper()

	var n int
	if err := db.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		tb.Fatal(err)
	}

	return n
}

// insertCollectorT stores a collector as discovery would have found it.
func insertCollectorT(tb testing.TB, db *pgxpool.Pool, id, path string) {
	tb.Helper()

	_, err := db.Exec(tb.Context(), `INSERT INTO collectors (id, path, status, discovered_at, updated_at)
		VALUES ($1, $2, $3, now(), now())`, id, path, domain.CollectorOK)
	if err != nil {
		tb.Fatal(err)
	}
}
