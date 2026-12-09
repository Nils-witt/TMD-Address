package postgres

import (
	"errors"
	"testing"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func bulkStreet(name string, houseNumbers ...int) domain.BulkStreetInput {
	in := domain.BulkStreetInput{City: "Testcity", District: "Testdistrict", Name: name, Country: "Germany", Latitude: 50, Longitude: 7}
	for _, n := range houseNumbers {
		in.HouseNumbers = append(in.HouseNumbers, domain.BulkHouseNumberInput{Number: n, Postcode: "53111", Latitude: 50, Longitude: 7})
	}

	return in
}

// createBulk creates inputs and deletes them again when t ends.
func createBulk(t *testing.T, db *pgxpool.Pool, inputs []domain.BulkStreetInput) []domain.BulkResult {
	t.Helper()

	results, err := NewBulkStore(db).Create(t.Context(), inputs)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		for _, r := range results {
			execT(t, db, "DELETE FROM streets WHERE id = $1", r.Street.ID)
		}
	})

	return results
}

func TestBulkCreate(t *testing.T) {
	t.Parallel()

	db := openBenchDB(t)
	tag := uuid.NewString()

	inputs := []domain.BulkStreetInput{
		bulkStreet("A "+tag, 1, 2),
		bulkStreet("B " + tag),
		bulkStreet("C "+tag, 3, 4, 5),
	}

	results := createBulk(t, db, inputs)
	if len(results) != len(inputs) {
		t.Fatalf("got %d results, want %d", len(results), len(inputs))
	}

	for i, r := range results {
		checkBulkResult(t, db, inputs[i], r)
	}
}

// checkBulkResult verifies that r is what was stored for in: the street ID
// belongs to the street of that name, and its house numbers point at it.
func checkBulkResult(t *testing.T, db *pgxpool.Pool, in domain.BulkStreetInput, r domain.BulkResult) {
	t.Helper()

	stored, err := NewStreetStore(db).Get(t.Context(), r.Street.ID)
	if err != nil {
		t.Fatalf("%s: stored street: %v", in.Name, err)
	}

	if stored.Name != in.Name {
		t.Errorf("ID %s belongs to street %q, want %q", r.Street.ID, stored.Name, in.Name)
	}

	if len(r.HouseNumbers) != len(in.HouseNumbers) {
		t.Fatalf("%s: got %d house numbers, want %d", in.Name, len(r.HouseNumbers), len(in.HouseNumbers))
	}

	for j, h := range r.HouseNumbers {
		if h.ID == uuid.Nil || h.StreetID != r.Street.ID || h.Number != in.HouseNumbers[j].Number {
			t.Errorf("%s: houseNumbers[%d] = %+v, want number %d on street %s", in.Name, j, h, in.HouseNumbers[j].Number, r.Street.ID)
		}
	}

	count := countT(t, db, "SELECT count(*) FROM house_numbers WHERE street_id = $1", r.Street.ID)
	if count != len(in.HouseNumbers) {
		t.Errorf("%s: %d house numbers stored, want %d", in.Name, count, len(in.HouseNumbers))
	}
}

func TestBulkCreateDuplicate(t *testing.T) {
	t.Parallel()

	db := openBenchDB(t)

	tests := []struct {
		name string
		// inputs builds the batch; tag keeps streets apart between cases.
		inputs  func(t *testing.T, tag string) []domain.BulkStreetInput
		wantErr string
	}{
		{
			name: "already stored",
			inputs: func(t *testing.T, tag string) []domain.BulkStreetInput {
				t.Helper()

				existing := bulkStreet("B " + tag)
				createBulk(t, db, []domain.BulkStreetInput{existing})

				return []domain.BulkStreetInput{bulkStreet("A "+tag, 1), existing}
			},
			wantErr: "streets[1]: " + domain.ErrStreetAlreadyExists.Error(),
		},
		{
			name: "repeated in batch",
			inputs: func(_ *testing.T, tag string) []domain.BulkStreetInput {
				return []domain.BulkStreetInput{bulkStreet("A " + tag), bulkStreet("B " + tag), bulkStreet("A " + tag)}
			},
			wantErr: "streets[2]: " + domain.ErrStreetAlreadyExists.Error(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tag := uuid.NewString()

			_, err := NewBulkStore(db).Create(t.Context(), tt.inputs(t, tag))
			if !errors.Is(err, domain.ErrStreetAlreadyExists) || err.Error() != tt.wantErr {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}

			if count := countT(t, db, "SELECT count(*) FROM streets WHERE name = $1", "A "+tag); count != 0 {
				t.Errorf("failed batch left %d streets behind, want 0", count)
			}
		})
	}
}
