package postgres

import (
	"errors"
	"testing"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"
)

// isDue returns whether DueScheduledRuns reports the collector due at now,
// and the collector as it returned it.
func isDue(t *testing.T, cs *CollectorStore, id string, now time.Time) (domain.Collector, bool) {
	t.Helper()

	due, err := cs.DueScheduledRuns(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range due {
		if c.ID == id {
			return c, true
		}
	}

	return domain.Collector{}, false
}

func TestCollectorStore_UpdateSchedule(t *testing.T) {
	t.Parallel()

	f := newSyncFixture(t)
	ctx := t.Context()

	if _, err := f.cs.UpdateSchedule(ctx, f.id, "nope"); !errors.Is(err, domain.ErrInvalidSchedule) {
		t.Errorf("invalid schedule: err = %v, want ErrInvalidSchedule", err)
	}

	if _, err := f.cs.UpdateSchedule(ctx, "nope-"+f.id, "@hourly"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown collector: err = %v, want ErrNotFound", err)
	}

	c, err := f.cs.UpdateSchedule(ctx, f.id, "  @every 1h ")
	if err != nil || c.Schedule != "@every 1h" || c.ScheduledUntil == nil {
		t.Fatalf("UpdateSchedule = %+v, %v", c, err)
	}

	set := *c.ScheduledUntil

	if _, due := isDue(t, f.cs, f.id, set.Add(59*time.Minute)); due {
		t.Error("due before its time")
	}

	if _, due := isDue(t, f.cs, f.id, set.Add(time.Hour)); !due {
		t.Error("not due at its time")
	}

	c, err = f.cs.UpdateSchedule(ctx, f.id, "")
	if err != nil || c.Schedule != "" {
		t.Fatalf("remove schedule = %+v, %v", c, err)
	}

	if _, due := isDue(t, f.cs, f.id, set.Add(48*time.Hour)); due {
		t.Error("due without a schedule")
	}
}

func TestCollectorStore_ClaimScheduledRun(t *testing.T) {
	t.Parallel()

	f := newSyncFixture(t)
	ctx := t.Context()

	c, err := f.cs.UpdateSchedule(ctx, f.id, "@every 1h")
	if err != nil {
		t.Fatal(err)
	}

	// Missed runs collapse into one claim, which only one caller wins.
	later := c.ScheduledUntil.Add(5 * time.Hour)
	c, _ = isDue(t, f.cs, f.id, later)

	for i, want := range []bool{true, false} {
		claimed, err := f.cs.ClaimScheduledRun(ctx, c, later)
		if err != nil || claimed != want {
			t.Errorf("claim %d = %v, %v; want %v", i, claimed, err, want)
		}
	}

	if _, due := isDue(t, f.cs, f.id, later.Add(59*time.Minute)); due {
		t.Error("due again before the next time")
	}

	// A claim of a schedule that changed since it was read fails.
	stale, _ := isDue(t, f.cs, f.id, later.Add(time.Hour))

	if _, err := f.cs.UpdateSchedule(ctx, f.id, "@daily"); err != nil {
		t.Fatal(err)
	}

	if claimed, err := f.cs.ClaimScheduledRun(ctx, stale, later.Add(time.Hour)); err != nil || claimed {
		t.Errorf("stale claim = %v, %v; want false", claimed, err)
	}
}
