package domain

import (
	"errors"
	"testing"
	"time"
)

func TestParseSchedule(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 11, 21, 10, 30, 0, 0, time.UTC)

	tests := []struct {
		expr     string
		wantNext time.Time // zero: invalid
	}{
		{expr: "0 3 * * *", wantNext: time.Date(2026, 11, 22, 3, 0, 0, 0, time.UTC)},
		{expr: "*/15 * * * *", wantNext: time.Date(2026, 11, 21, 10, 45, 0, 0, time.UTC)},
		{expr: "@hourly", wantNext: time.Date(2026, 11, 21, 11, 0, 0, 0, time.UTC)},
		{expr: "@every 6h", wantNext: base.Add(6 * time.Hour)},
		{expr: "CRON_TZ=Europe/Berlin 0 3 * * *", wantNext: time.Date(2026, 11, 22, 2, 0, 0, 0, time.UTC)},
		{expr: "@every 30s"},
		{expr: "0 0 3 * * *"}, // seconds field
		{expr: "61 * * * *"},
		{expr: "CRON_TZ=Nowhere/Nope 0 3 * * *"},
		{expr: "daily"},
	}

	for _, tt := range tests {
		t.Run(tt.expr, func(t *testing.T) {
			t.Parallel()

			s, err := ParseSchedule(tt.expr)
			if tt.wantNext.IsZero() {
				if !errors.Is(err, ErrInvalidSchedule) {
					t.Fatalf("err = %v, want ErrInvalidSchedule", err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got := s.Next(base); !got.Equal(tt.wantNext) {
				t.Errorf("Next = %s, want %s", got, tt.wantNext)
			}
		})
	}
}

func TestCollector_NextScheduledRun(t *testing.T) {
	t.Parallel()

	updated := time.Date(2026, 11, 21, 10, 30, 0, 0, time.UTC)
	claimed := time.Date(2026, 11, 22, 3, 0, 5, 0, time.UTC)

	tests := []struct {
		name   string
		c      Collector
		want   time.Time
		wantOK bool
	}{
		{name: "no schedule", c: Collector{UpdatedAt: updated}},
		{name: "invalid schedule", c: Collector{Schedule: "nope", UpdatedAt: updated}},
		{
			name: "after it was set", c: Collector{Schedule: "0 3 * * *", UpdatedAt: updated},
			want: time.Date(2026, 11, 22, 3, 0, 0, 0, time.UTC), wantOK: true,
		},
		{
			name: "after its last claim", c: Collector{Schedule: "0 3 * * *", UpdatedAt: updated, ScheduledUntil: &claimed},
			want: time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC), wantOK: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := tt.c.NextScheduledRun()
			if ok != tt.wantOK || !got.Equal(tt.want) {
				t.Errorf("NextScheduledRun = %s, %v; want %s, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
