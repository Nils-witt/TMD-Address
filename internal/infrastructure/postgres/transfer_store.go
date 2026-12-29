package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TransferStore exports streets, house numbers and geo objects into an
// Export document, imports them back, into this or another instance, and
// deletes them by source.
type TransferStore struct {
	db *pgxpool.Pool
}

// NewTransferStore returns a TransferStore backed by db.
func NewTransferStore(db *pgxpool.Pool) *TransferStore {
	return &TransferStore{db: db}
}

// Export returns the rows filter selects, as Export.Filter does, ordered by
// country, city, district and name, and within a street by number and by
// group and name.
//
// It reads in one REPEATABLE READ transaction, so a collector run applying
// meanwhile can't leave a geo object pointing at a street the export lacks.
func (ts *TransferStore) Export(ctx context.Context, filter domain.SourceFilter) (domain.Export, error) {
	var (
		streets      []domain.Street
		houseNumbers []domain.HouseNumber
		geoObjects   []domain.GeoObject
	)

	q := sourceQueries(filter)
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

	err := pgx.BeginTxFunc(ctx, ts.db, opts, func(tx pgx.Tx) error {
		var err error

		streets, err = queryAll[domain.Street](ctx, tx, "SELECT "+streetColumns+" FROM streets"+q.where(q.streetsCond())+
			" ORDER BY country, city, district, name", q.args)
		if err != nil {
			return err
		}

		houseNumbers, err = queryAll[domain.HouseNumber](ctx, tx, "SELECT "+houseNumberColumns+" FROM house_numbers"+
			q.where(q.houseNumberCond())+" ORDER BY number, coalesce(number_addition, '')", q.args)
		if err != nil {
			return err
		}

		geoObjects, err = queryAll[domain.GeoObject](ctx, tx, "SELECT "+geoObjectColumns+" FROM geo_objects"+
			q.where(q.cond)+" ORDER BY group_name, name", q.args)

		return err
	})
	if err != nil {
		return domain.Export{}, fmt.Errorf("read rows: %w", err)
	}

	return buildExport(streets, houseNumbers, geoObjects).Filter(filter), nil
}

// exportQueries narrow the rows Export reads to those a SourceFilter selects
// or that selected rows need, and those Delete deletes to the selected ones. Export.Filter still has the final say; for an export these
// only spare reading all rows for a filtered export.
type exportQueries struct {
	// cond selects the rows the filter selects by their collector_id; it is
	// empty for the zero filter.
	cond string
	args pgx.NamedArgs
}

func sourceQueries(f domain.SourceFilter) exportQueries {
	var (
		conds []string
		q     = exportQueries{args: pgx.NamedArgs{}}
	)

	if f.Manual {
		conds = append(conds, "collector_id IS NULL")
	}

	if len(f.Collectors) > 0 {
		conds = append(conds, "collector_id = ANY(@collectors)")
		q.args["collectors"] = f.Collectors
	}

	if len(conds) > 0 {
		q.cond = "(" + strings.Join(conds, " OR ") + ")"
	}

	return q
}

// where returns " WHERE cond" for a filtered export, or nothing.
func (q exportQueries) where(cond string) string {
	if q.cond == "" {
		return ""
	}

	return " WHERE " + cond
}

// houseNumberCond selects the house numbers the filter selects and those its
// geo objects are at.
func (q exportQueries) houseNumberCond() string {
	return q.cond + " OR id IN (SELECT house_number_id FROM geo_objects WHERE " + q.cond + ")"
}

// streetsCond selects the streets the filter selects and those of its house
// numbers and geo objects.
func (q exportQueries) streetsCond() string {
	return q.cond +
		" OR id IN (SELECT street_id FROM house_numbers WHERE " + q.houseNumberCond() + ")" +
		" OR id IN (SELECT street_id FROM geo_objects WHERE " + q.cond + ")"
}

// buildExport nests houseNumbers and geoObjects under their streets, keeping
// their order.
func buildExport(streets []domain.Street, houseNumbers []domain.HouseNumber, geoObjects []domain.GeoObject) domain.Export {
	out := domain.Export{FormatVersion: domain.ExportFormatVersion, ExportedAt: time.Now().UTC(), Streets: make([]domain.ExportStreet, len(streets))}
	byID := make(map[uuid.UUID]*domain.ExportStreet, len(streets))

	for i, s := range streets {
		out.Streets[i] = domain.ExportStreet{
			Name: s.Name, District: s.District, City: s.City, Country: s.Country,
			Latitude: s.Latitude, Longitude: s.Longitude, CollectorID: s.CollectorID,
			HouseNumbers: []domain.ExportHouseNumber{}, GeoObjects: []domain.ExportGeoObject{},
		}
		byID[s.ID] = &out.Streets[i]
	}

	refs := make(map[uuid.UUID]domain.ExportHouseNumberRef, len(houseNumbers))

	for _, h := range houseNumbers {
		refs[h.ID] = domain.ExportHouseNumberRef{Number: h.Number, NumberAddition: h.NumberAddition}

		if s := byID[h.StreetID]; s != nil {
			s.HouseNumbers = append(s.HouseNumbers, domain.ExportHouseNumber{
				Number: h.Number, NumberAddition: h.NumberAddition, Postcode: h.Postcode,
				Latitude: h.Latitude, Longitude: h.Longitude, CollectorID: h.CollectorID,
			})
		}
	}

	for _, g := range geoObjects {
		s := byID[g.StreetID]
		if s == nil {
			continue
		}

		e := domain.ExportGeoObject{
			Name: g.Name, Group: g.Group, Latitude: g.Latitude, Longitude: g.Longitude,
			ExternalID: g.ExternalID, CollectorID: g.CollectorID,
		}

		if g.HouseNumberID != nil {
			if ref, ok := refs[*g.HouseNumberID]; ok {
				e.HouseNumber = &ref
			}
		}

		s.GeoObjects = append(s.GeoObjects, e)
	}

	return out
}

// errDryRun rolls back the transaction of a dry run.
var errDryRun = errors.New("dry run")

// Import writes the rows of doc that opts.Filter selects, in one transaction:
// either all of them are written, or none is. Rows are matched to stored ones
// by their keys (see Export); new rows are created as manual rows, whoever
// owned them in doc. A geo object's external ID is imported; those of streets
// and house numbers belong to their collectors and are not part of doc.
//
// doc must be valid (see Export.Validate). Import returns ErrNameTaken or
// ErrExternalIDTaken if an imported geo object collides with a stored one it
// wasn't matched to.
func (ts *TransferStore) Import(ctx context.Context, doc domain.Export, opts domain.ImportOptions) (domain.ImportResult, error) {
	if opts.Mode == "" {
		opts.Mode = domain.ImportSkip
	}

	doc = doc.Filter(opts.Filter)

	var result domain.ImportResult

	err := pgx.BeginFunc(ctx, ts.db, func(tx pgx.Tx) error {
		imp := &importer{ctx: ctx, tx: tx, mode: opts.Mode}
		if err := imp.run(doc); err != nil {
			return err
		}

		result = imp.result

		if opts.DryRun {
			return errDryRun
		}

		return nil
	})
	if errors.Is(err, errDryRun) {
		err = nil
	}

	if err != nil {
		return domain.ImportResult{}, err
	}

	result.DryRun = opts.DryRun

	return result, nil
}
