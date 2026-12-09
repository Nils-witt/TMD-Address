package domain

import (
	"errors"
	"fmt"
	"time"

	"github.com/robfig/cron/v3"
)

// minScheduleInterval is the shortest "@every" interval a schedule may use.
// The scheduler checks for due runs a few times a minute, so anything
// shorter would not run as often as it says.
const minScheduleInterval = time.Minute

// ErrInvalidSchedule is wrapped by the errors of schedules that can't be
// parsed.
var ErrInvalidSchedule = errors.New("invalid schedule")

// scheduleParser accepts the five standard cron fields (minute, hour,
// day-of-month, month, day-of-week), descriptors such as "@daily" and "@every 6h",
// and a "CRON_TZ=Europe/Berlin " prefix.
var scheduleParser = cron.NewParser(
	cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor,
)

// ParseSchedule parses a cron expression; see Collector.Schedule. Errors
// wrap ErrInvalidSchedule.
func ParseSchedule(expr string) (cron.Schedule, error) {
	s, err := scheduleParser.Parse(expr)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSchedule, err)
	}

	if every, ok := s.(cron.ConstantDelaySchedule); ok && every.Delay < minScheduleInterval {
		return nil, fmt.Errorf("%w: @every must be at least %s", ErrInvalidSchedule, minScheduleInterval)
	}

	return s, nil
}

// NextScheduledRun returns when the schedule next starts a run, which is in
// the past while a due run waits for the scheduler to pick it up. It is
// false for a collector without a valid schedule.
func (c Collector) NextScheduledRun() (time.Time, bool) {
	if c.Schedule == "" {
		return time.Time{}, false
	}

	s, err := ParseSchedule(c.Schedule)
	if err != nil {
		return time.Time{}, false
	}

	return s.Next(c.scheduleBase()), true
}

// scheduleBase is the time after which the schedule's next run is due.
func (c Collector) scheduleBase() time.Time {
	if c.ScheduledUntil != nil {
		return *c.ScheduledUntil
	}

	return c.UpdatedAt
}
