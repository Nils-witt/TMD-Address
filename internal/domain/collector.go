package domain

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-address/internal/domain/contract"
)

// CollectorStatus says whether a collector can be run.
type CollectorStatus string

// The states of a discovered collector.
const (
	// CollectorOK is a collector whose executable was found and described
	// itself validly.
	CollectorOK CollectorStatus = "ok"
	// CollectorInvalid is a collector whose executable was found but whose
	// ID or describe output was rejected; see Collector.Error.
	CollectorInvalid CollectorStatus = "invalid"
	// CollectorMissing is a collector whose executable is gone. Its settings
	// and owned rows are kept until it is deleted.
	CollectorMissing CollectorStatus = "missing"
)

// Collector is an executable in the collectors folder that returns addresses
// and geo objects to sync. Its ID is derived from its filename.
type Collector struct {
	ID          string                 `json:"id"`
	Path        string                 `json:"path"`
	Status      CollectorStatus        `json:"status"`
	Error       *string                `json:"error,omitempty"`
	Name        string                 `json:"name"`
	Version     string                 `json:"version"`
	Description contract.LocalizedText `json:"description,omitempty"`
	// SettingsSchema is the settings list of the collector's last valid
	// describe output.
	SettingsSchema []contract.SettingSpec `json:"settingsSchema"`
	// Settings holds the configured values by setting key, secrets included,
	// so it is never serialized as is; the API renders it with secrets masked.
	Settings map[string]json.RawMessage `json:"-"`
	// Schedule is the cron expression that starts runs, empty for none; see
	// ParseSchedule.
	Schedule string `json:"schedule"`
	// ScheduledUntil is when the schedule was last set or last started a run:
	// the next run is due at the schedule's first time after it.
	ScheduledUntil *time.Time `json:"-"`
	// Hidden leaves the collector's rows out of searches, suggestions and
	// reverse geocoding. They stay stored, and runs keep them current.
	Hidden       bool      `json:"hidden"`
	DiscoveredAt time.Time `json:"discoveredAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// RunStatus is the state of a collector run.
type RunStatus string

// The states of a collector run. Only RunRunning is not final.
const (
	RunRunning   RunStatus = "running"
	RunSucceeded RunStatus = "succeeded"
	RunFailed    RunStatus = "failed"
	RunCancelled RunStatus = "cancelled"
)

// RunPhase is the part of a running collector run that is in progress.
type RunPhase string

// The phases of a collector run.
const (
	// PhaseCollecting is while the collector process runs.
	PhaseCollecting RunPhase = "collecting"
	// PhaseApplying is while its output is synced into the database.
	PhaseApplying RunPhase = "applying"
)

// CollectorRun is one execution of a collector and its outcome.
type CollectorRun struct {
	ID          uuid.UUID  `json:"id"`
	CollectorID string     `json:"collectorId"`
	Status      RunStatus  `json:"status"`
	Phase       *RunPhase  `json:"phase,omitempty"`
	TriggeredBy string     `json:"triggeredBy"`
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
	ExitCode    *int       `json:"exitCode,omitempty"`
	Error       *string    `json:"error,omitempty"`
	Stats       *SyncStats `json:"stats,omitempty"`
	// Issues lists the first MaxRunIssues entries of each kind; Stats holds
	// the full counts.
	Issues []SyncIssue `json:"issues,omitempty"`
	// Log is the tail of the collector's stderr.
	Log string `json:"log,omitempty"`
}

// EntityStats counts what a sync did to one kind of row.
type EntityStats struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Adopted   int `json:"adopted"`
	Deleted   int `json:"deleted"`
	Released  int `json:"released"`
	Skipped   int `json:"skipped"`
	Conflicts int `json:"conflicts"`
}

// SyncStats counts what a sync did, per kind of row.
type SyncStats struct {
	Streets      EntityStats `json:"streets"`
	HouseNumbers EntityStats `json:"houseNumbers"`
	GeoObjects   EntityStats `json:"geoObjects"`
}

// IssueKind classifies a SyncIssue.
type IssueKind string

// The kinds of SyncIssue.
const (
	// IssueSkipped is an output entry that was not applied: it was invalid,
	// a duplicate, or its geo object could not be placed.
	IssueSkipped IssueKind = "skipped"
	// IssueConflict is an output entry that matches a row owned by someone
	// else, which was left untouched.
	IssueConflict IssueKind = "conflict"
	// IssueAdopted is a manual house number the collector took over.
	IssueAdopted IssueKind = "adopted"
	// IssueReleased is an owned row the collector no longer returns but that
	// could not be deleted because foreign rows depend on it; it became a
	// manual row.
	IssueReleased IssueKind = "released"
)

// IssueEntity names what a SyncIssue is about.
type IssueEntity string

// The entities a SyncIssue can be about.
const (
	EntityAddress     IssueEntity = "address"
	EntityGeoObject   IssueEntity = "geoObject"
	EntityStreet      IssueEntity = "street"
	EntityHouseNumber IssueEntity = "houseNumber"
)

// SyncIssue is one noteworthy thing that happened during a sync.
type SyncIssue struct {
	Kind   IssueKind   `json:"kind"`
	Entity IssueEntity `json:"entity"`
	// Index is the entry's position in the collector output's addresses or
	// geoObjects, when the issue is about an output entry.
	Index *int `json:"index,omitempty"`
	// Key describes the entry or row in human-readable form.
	Key    string     `json:"key"`
	Reason string     `json:"reason"`
	RowID  *uuid.UUID `json:"rowId,omitempty"`
}

var (
	// ErrCollectorAvailable is returned when deleting a collector whose
	// executable is still present and valid.
	ErrCollectorAvailable = errors.New("only missing or invalid collectors can be deleted")

	// ErrRunActive is returned when a collector already has a running run.
	ErrRunActive = errors.New("the collector already has a running run")

	// ErrInvalidSettings is wrapped by the errors of settings that don't fit
	// the collector's schema.
	ErrInvalidSettings = errors.New("invalid settings")
)

// Discovered is a collector found in the collectors folder. Description is
// nil when the collector is invalid, in which case Error says why.
type Discovered struct {
	ID          string
	Path        string
	Description *contract.Description
	Error       string
}

// SettingsInput replaces a collector's settings. Absent keys are unset,
// except secrets, which are kept so that clients never need to know their
// value; a JSON null unsets a secret too.
type SettingsInput map[string]json.RawMessage

// MissingRequiredSettings returns the keys of required settings that have
// neither a value nor a default.
func (c Collector) MissingRequiredSettings() []string {
	var missing []string

	for _, s := range c.SettingsSchema {
		if s.Required && c.Settings[s.Key] == nil && s.Default == nil {
			missing = append(missing, s.Key)
		}
	}

	return missing
}

// RunOutcome is how a run ended.
type RunOutcome struct {
	Status   RunStatus
	ExitCode *int
	Error    *string
	Stats    *SyncStats
	Issues   []SyncIssue
	Log      string
}

// SyncOptions tunes a sync.
type SyncOptions struct {
	// GeoMaxDistanceMeters bounds the fallback that attaches a geo object
	// without a usable address to the nearest house number. 0 disables it.
	GeoMaxDistanceMeters float64
}

// TriggeredBySchedule is the CollectorRun.TriggeredBy of runs the schedule
// started.
const TriggeredBySchedule = "schedule"
