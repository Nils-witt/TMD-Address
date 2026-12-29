package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres/postgrestest"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/tokens"
)

// TestTransferHandlers_RejectBadRequests checks the 400 responses served
// before the store is reached, so no database is needed.
func TestTransferHandlers_RejectBadRequests(t *testing.T) {
	t.Parallel()

	const validDoc = `{"formatVersion":1,"streets":[]}`

	tests := []struct {
		name    string
		handler gin.HandlerFunc
		method  string
		target  string
		body    string
	}{
		{"export with invalid manual", handleExport(nil), http.MethodGet, "/api/export?manual=maybe", ""},
		{"export with empty collector", handleExport(nil), http.MethodGet, "/api/export?collector=", ""},
		{"import with invalid mode", handleImport(nil), http.MethodPost, "/api/import?mode=replace", validDoc},
		{"import with invalid dry run", handleImport(nil), http.MethodPost, "/api/import?dryRun=maybe", validDoc},
		{"import with empty collector", handleImport(nil), http.MethodPost, "/api/import?collector=", validDoc},
		{"import with invalid json", handleImport(nil), http.MethodPost, "/api/import", "{"},
		{"import of another format version", handleImport(nil), http.MethodPost, "/api/import", `{"formatVersion":2,"streets":[]}`},
		{"import of an invalid street", handleImport(nil), http.MethodPost, "/api/import", `{"formatVersion":1,"streets":[{"name":"A"}]}`},
		{"deletion without a source", handleDeleteData(nil, ""), http.MethodDelete, "/api/data", ""},
		{"deletion of neither source", handleDeleteData(nil, ""), http.MethodDelete, "/api/data?manual=false", ""},
		{"deletion with empty collector", handleDeleteData(nil, ""), http.MethodDelete, "/api/data?collector=", ""},
		{"deletion with invalid dry run", handleDeleteData(nil, ""), http.MethodDelete, "/api/data?manual=true&dryRun=maybe", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.target, strings.NewReader(tt.body))
			rec := httptest.NewRecorder()

			serveGin(tt.handler).ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d (body %q)", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}
}

// TestTransfer_ExportImportsIntoAnotherDatabase exports the manual rows of
// one database and imports them into another through the handlers.
func TestTransfer_ExportImportsIntoAnotherDatabase(t *testing.T) {
	t.Parallel()

	from, to := postgrestest.OpenIsolated(t), postgrestest.OpenIsolated(t)
	ctx := t.Context()

	s, err := postgres.NewStreetStore(from).Create(ctx, domain.Street{Name: "A", District: "D", City: "C", Country: "XX", Latitude: 50, Longitude: 7})
	if err != nil {
		t.Fatal(err)
	}

	h, err := postgres.NewHouseNumberStore(from).Create(ctx, domain.HouseNumber{StreetID: s.ID, Number: 1, Postcode: "11111", Latitude: 50, Longitude: 7})
	if err != nil {
		t.Fatal(err)
	}

	_, err = postgres.NewGeoObjectStore(from).Create(ctx, domain.GeoObject{
		Name: "h1", Group: "hydrant", StreetID: s.ID, HouseNumberID: &h.ID, Latitude: 50, Longitude: 7, ExternalID: new("ext-1"),
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/export?manual=true", nil)
	rec := httptest.NewRecorder()
	serveGin(handleExport(postgres.NewTransferStore(from))).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("export status = %d (body %q)", rec.Code, rec.Body.String())
	}

	if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment; ") {
		t.Errorf("Content-Disposition = %q, want an attachment", got)
	}

	req = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/import", rec.Body)
	rec = httptest.NewRecorder()
	serveGin(handleImport(postgres.NewTransferStore(to))).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("import status = %d (body %q)", rec.Code, rec.Body.String())
	}

	var result domain.ImportResult
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	want := domain.ImportEntityStats{Created: 1}
	if result.Streets != want || result.HouseNumbers != want || result.GeoObjects != want {
		t.Errorf("import = %+v, want one of each created", result)
	}

	g, err := postgres.NewGeoObjectStore(to).GetByExternalID(ctx, "ext-1")
	if err != nil {
		t.Fatal(err)
	}

	if g.HouseNumberID == nil {
		t.Error("imported geo object lost its house number")
	}
}

func TestDeleteData_CollectorsNeedAnAdmin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		p    principal
	}{
		{"not a member", principal{OIDC: &oidcauth.Principal{Groups: []string{"users"}}}},
		{"API token", principal{APIToken: &tokens.Token{ID: "t1"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.WithValue(t.Context(), principalContextKey, tt.p)
			req := httptest.NewRequestWithContext(ctx, http.MethodDelete, "/api/data?manual=true&collector=c&dryRun=true", nil)
			rec := httptest.NewRecorder()
			serveGin(handleDeleteData(nil, adminGroup)).ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Errorf("status = %d, want %d (body %q)", rec.Code, http.StatusForbidden, rec.Body.String())
			}
		})
	}
}

func TestDeleteData(t *testing.T) {
	t.Parallel()

	db := postgrestest.OpenIsolated(t)
	ctx := t.Context()

	for _, sql := range []string{
		`INSERT INTO collectors (id, path, status, discovered_at, updated_at)
			SELECT id, '/' || id, 'ok', now(), now() FROM unnest(ARRAY['idle', 'busy']) AS id`,
		`INSERT INTO collector_runs (collector_id, status, triggered_by, started_at) VALUES ('busy', 'running', 'test', now())`,
		`INSERT INTO streets (name, district, city, country, latitude, longitude, collector_id)
			VALUES ('A', 'D', 'C', 'XX', 50, 7, NULL), ('B', 'D', 'C', 'XX', 50, 7, 'idle')`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}

	user := principal{OIDC: &oidcauth.Principal{Groups: []string{"users"}}}
	admin := principal{OIDC: &oidcauth.Principal{Groups: []string{adminGroup}}}

	// In order: each request sees what the ones before it left.
	steps := []struct {
		name        string
		p           principal
		query       string
		wantCode    int
		wantDeleted int
	}{
		{"unknown collector", admin, "collector=nope", http.StatusNotFound, 0},
		{"running collector", admin, "collector=busy", http.StatusConflict, 0},
		{"dry run", user, "manual=true&dryRun=true", http.StatusOK, 1},
		{"manual rows", user, "manual=true", http.StatusOK, 1},
		{"manual rows again", user, "manual=true", http.StatusOK, 0},
		{"collector", admin, "collector=idle", http.StatusOK, 1},
	}

	h := serveGin(handleDeleteData(postgres.NewTransferStore(db), adminGroup))

	for _, step := range steps {
		req := httptest.NewRequestWithContext(context.WithValue(ctx, principalContextKey, step.p), http.MethodDelete, "/api/data?"+step.query, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != step.wantCode {
			t.Fatalf("%s: status = %d, want %d (body %q)", step.name, rec.Code, step.wantCode, rec.Body.String())
		}

		var result domain.DeleteResult
		if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}

		if result.Streets.Deleted != step.wantDeleted {
			t.Errorf("%s: deleted %d streets, want %d", step.name, result.Streets.Deleted, step.wantDeleted)
		}
	}
}
