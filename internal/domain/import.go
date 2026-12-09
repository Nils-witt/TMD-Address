package domain

import "errors"

// ImportMode says what Import does with a row whose key is already stored.
type ImportMode string

// The import modes.
const (
	// ImportSkip leaves stored rows as they are.
	ImportSkip ImportMode = "skip"
	// ImportUpdate overwrites stored manual rows with the imported values.
	// Rows a collector owns are left as they are either way.
	ImportUpdate ImportMode = "update"
)

// ImportOptions control Import.
type ImportOptions struct {
	// Filter selects the rows of the document to import, as Export.Filter
	// does.
	Filter SourceFilter
	// Mode is ImportSkip if empty.
	Mode ImportMode
	// DryRun computes the result without keeping any change.
	DryRun bool
}

// ImportEntityStats counts what an import did to one kind of row.
type ImportEntityStats struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	// Skipped counts rows that were already stored with other values and
	// were left as they are: in ImportSkip mode, or because a collector owns
	// them.
	Skipped int `json:"skipped"`
}

// ImportResult is what Import did.
type ImportResult struct {
	DryRun       bool              `json:"dryRun"`
	Streets      ImportEntityStats `json:"streets"`
	HouseNumbers ImportEntityStats `json:"houseNumbers"`
	GeoObjects   ImportEntityStats `json:"geoObjects"`
}

// ErrGeoObjectMatchedTwice is returned when two geo objects of an import
// match the same stored one, one by external ID and the other by name.
var ErrGeoObjectMatchedTwice = errors.New("matches a stored geo object another geo object of the import matches too")
