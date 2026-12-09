package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestGeoObjectHandlers_RejectBadRequests checks the 400 responses served
// before the store is reached, so no database is needed.
func TestGeoObjectHandlers_RejectBadRequests(t *testing.T) {
	t.Parallel()

	const (
		validStreet  = `"streetId":"db94a625-aa11-4c37-b9ff-9706e792e7dd"`
		collection   = "/api/geo-objects"
		byExternalID = collection + "/by-external-id/ext-1"
		bulkDelete   = collection + "/bulk-delete"
	)

	tests := []struct {
		name    string
		handler gin.HandlerFunc
		method  string
		target  string
		body    string
	}{
		{name: "create with invalid json", handler: handleCreateGeoObject(nil), method: http.MethodPost, target: collection, body: "{"},
		{name: "create without name", handler: handleCreateGeoObject(nil), method: http.MethodPost, target: collection, body: `{"group":"g",` + validStreet + `}`},
		{name: "create without street", handler: handleCreateGeoObject(nil), method: http.MethodPost, target: collection, body: `{"name":"n","group":"g"}`},
		{name: "create with invalid house number id", handler: handleCreateGeoObject(nil), method: http.MethodPost, target: collection, body: `{"name":"n","group":"g",` + validStreet + `,"houseNumberId":"nope"}`},
		{name: "create with latitude out of range", handler: handleCreateGeoObject(nil), method: http.MethodPost, target: collection, body: `{"name":"n","group":"g",` + validStreet + `,"latitude":91}`},
		{name: "list with invalid street id", handler: handleListGeoObjects(nil), method: http.MethodGet, target: collection + "?streetId=nope"},
		{name: "list with invalid house number id", handler: handleListGeoObjects(nil), method: http.MethodGet, target: collection + "?houseNumberId=nope"},
		{name: "upsert with invalid json", handler: withPathValue("externalId", "ext-1", handleUpsertGeoObjectByExternalID(nil)), method: http.MethodPut, target: byExternalID, body: "{"},
		{name: "upsert without street", handler: withPathValue("externalId", "ext-1", handleUpsertGeoObjectByExternalID(nil)), method: http.MethodPut, target: byExternalID, body: `{"name":"n","group":"g"}`},
		{name: "upsert with too long external id", handler: withPathValue("externalId", strings.Repeat("x", 256), handleUpsertGeoObjectByExternalID(nil)), method: http.MethodPut, target: byExternalID, body: `{"name":"n","group":"g",` + validStreet + `}`},
		{name: "bulk delete with invalid json", handler: handleBulkDeleteGeoObjects(nil), method: http.MethodPost, target: bulkDelete, body: "{"},
		{name: "bulk delete with nothing named", handler: handleBulkDeleteGeoObjects(nil), method: http.MethodPost, target: bulkDelete, body: `{"ids":[],"externalIds":[]}`},
		{name: "bulk delete with invalid id", handler: handleBulkDeleteGeoObjects(nil), method: http.MethodPost, target: bulkDelete, body: `{"ids":["nope"]}`},
		{name: "bulk delete with nil id", handler: handleBulkDeleteGeoObjects(nil), method: http.MethodPost, target: bulkDelete, body: `{"ids":["00000000-0000-0000-0000-000000000000"]}`},
		{name: "bulk delete with empty external id", handler: handleBulkDeleteGeoObjects(nil), method: http.MethodPost, target: bulkDelete, body: `{"externalIds":[""]}`},
		{name: "delete with empty external id", handler: withPathValue("externalId", "", handleDeleteGeoObjectByExternalID(nil)), method: http.MethodDelete, target: byExternalID},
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

// withPathValue returns h with the path parameter key set to value, as the
// router would for a matching route.
func withPathValue(key, value string, h gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Params = append(c.Params, gin.Param{Key: key, Value: value})
		h(c)
	}
}
