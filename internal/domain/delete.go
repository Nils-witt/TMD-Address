package domain

import "errors"

// ErrNoSource is returned for a deletion whose filter names no source: the
// zero SourceFilter selects every row, which a forgotten parameter must not
// delete.
var ErrNoSource = errors.New("select manual rows, a collector, or both")

// DeleteOptions control a deletion by source.
type DeleteOptions struct {
	// Filter selects the rows to delete by who owns them. It must not be
	// zero.
	Filter SourceFilter
	// DryRun computes the result without keeping any change.
	DryRun bool
}

// DeleteEntityStats counts what a deletion did to one kind of row.
type DeleteEntityStats struct {
	Deleted int `json:"deleted"`
	// Kept counts selected rows left as they are, because rows that were not
	// selected depend on them.
	Kept int `json:"kept"`
}

// DeleteResult is what a deletion by source did.
type DeleteResult struct {
	DryRun       bool              `json:"dryRun"`
	Streets      DeleteEntityStats `json:"streets"`
	HouseNumbers DeleteEntityStats `json:"houseNumbers"`
	GeoObjects   DeleteEntityStats `json:"geoObjects"`
}
