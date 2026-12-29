package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
)

const (
	// maxImportBytes bounds an import document, which Import holds in memory
	// as a whole.
	maxImportBytes = 128 << 20
	// transferTimeout replaces the server's read and write timeouts for an
	// export, import or deletion, which take longer than other requests with a lot of
	// data.
	transferTimeout = 5 * time.Minute
)

func registerTransferRoutes(rg gin.IRouter, transfer *postgres.TransferStore, adminGroup string) {
	get(rg, "/api/export", handleExport(transfer))
	rg.POST("/api/import", handleImport(transfer))
	rg.DELETE("/api/data", handleDeleteData(transfer, adminGroup))
}

// sourceFilterFromQuery reads the manual and collector parameters shared by
// export, import and deletion.
func sourceFilterFromQuery(query url.Values) (domain.SourceFilter, error) {
	var filter domain.SourceFilter

	if v := query.Get("manual"); v != "" {
		manual, err := strconv.ParseBool(v)
		if err != nil {
			return filter, errors.New("manual must be true or false")
		}

		filter.Manual = manual
	}

	for _, id := range query["collector"] {
		if id == "" {
			return filter, errors.New("collector must not be empty")
		}

		filter.Collectors = append(filter.Collectors, id)
	}

	return filter, nil
}

// extendDeadlines gives a transfer longer than the server's timeouts. The
// error is ignored: a writer that can't change them keeps the server's.
func extendDeadlines(c *gin.Context) {
	rc := http.NewResponseController(c.Writer)
	deadline := time.Now().Add(transferTimeout)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
}

func handleExport(transfer *postgres.TransferStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		filter, err := sourceFilterFromQuery(c.Request.URL.Query())
		if err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}

		extendDeadlines(c)

		doc, err := transfer.Export(c.Request.Context(), filter)
		if err != nil {
			writeError(c, http.StatusInternalServerError, err.Error())
			return
		}

		name := "address-serv-export-" + doc.ExportedAt.Format("20060102-150405") + ".json"
		c.Writer.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		writeJSON(c, http.StatusOK, doc)
	}
}

// importOptionsFromQuery reads the import's filter, mode and dryRun
// parameters.
func importOptionsFromQuery(query url.Values) (domain.ImportOptions, error) {
	filter, err := sourceFilterFromQuery(query)
	if err != nil {
		return domain.ImportOptions{}, err
	}

	opts := domain.ImportOptions{Filter: filter, Mode: domain.ImportSkip}

	switch mode := domain.ImportMode(query.Get("mode")); mode {
	case "", domain.ImportSkip:
	case domain.ImportUpdate:
		opts.Mode = mode
	default:
		return opts, errors.New("mode must be skip or update")
	}

	if v := query.Get("dryRun"); v != "" {
		if opts.DryRun, err = strconv.ParseBool(v); err != nil {
			return opts, errors.New("dryRun must be true or false")
		}
	}

	return opts, nil
}

func handleImport(transfer *postgres.TransferStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		opts, err := importOptionsFromQuery(c.Request.URL.Query())
		if err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}

		extendDeadlines(c)

		var doc domain.Export

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxImportBytes)
		if err := json.NewDecoder(c.Request.Body).Decode(&doc); err != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				writeError(c, http.StatusRequestEntityTooLarge, fmt.Sprintf("the document must be at most %d bytes", maxImportBytes))
				return
			}

			writeError(c, http.StatusBadRequest, "invalid JSON body")

			return
		}

		if err := doc.Validate(); err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}

		result, err := transfer.Import(c.Request.Context(), doc, opts)
		if err != nil {
			writeImportError(c, err)
			return
		}

		writeJSON(c, http.StatusOK, result)
	}
}

// writeImportError writes the response for an error returned by Import: the
// document conflicts with stored rows, or the import failed.
func writeImportError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrNameTaken), errors.Is(err, domain.ErrExternalIDTaken),
		errors.Is(err, domain.ErrStreetAlreadyExists), errors.Is(err, domain.ErrHouseNumberAlreadyExists),
		errors.Is(err, domain.ErrGeoObjectMatchedTwice):
		writeError(c, http.StatusConflict, err.Error())
	default:
		writeError(c, http.StatusInternalServerError, err.Error())
	}
}

// handleDeleteData deletes the rows of the sources the query names. Like
// everything else that changes collectors, deleting a collector's rows takes
// a member of adminGroup.
func handleDeleteData(transfer *postgres.TransferStore, adminGroup string) gin.HandlerFunc {
	requireAdmin := requireAdminGroup(adminGroup)

	return func(c *gin.Context) {
		filter, err := sourceFilterFromQuery(c.Request.URL.Query())
		if err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}

		dryRun, err := optionalBool(c, "dryRun")
		if err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}

		if len(filter.Collectors) > 0 {
			if requireAdmin(c); c.IsAborted() {
				return
			}
		}

		// Before the store is reached, which refuses it as well.
		if filter.IsZero() {
			writeError(c, http.StatusBadRequest, domain.ErrNoSource.Error())
			return
		}

		extendDeadlines(c)

		result, err := transfer.Delete(c.Request.Context(), domain.DeleteOptions{Filter: filter, DryRun: dryRun})

		switch {
		case errors.Is(err, domain.ErrNotFound):
			writeError(c, http.StatusNotFound, err.Error())
		case errors.Is(err, domain.ErrRunActive):
			writeError(c, http.StatusConflict, err.Error())
		case err != nil:
			writeError(c, http.StatusInternalServerError, err.Error())
		default:
			writeJSON(c, http.StatusOK, result)
		}
	}
}
