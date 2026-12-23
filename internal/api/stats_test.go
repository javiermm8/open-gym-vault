package api

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/javiermm8/open-gym-vault/internal/db"
	"github.com/javiermm8/open-gym-vault/internal/persistence"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t.Add(12 * time.Hour)
}

func testSet(exercise, date string, weight float64, reps int32) db.ListSetsRow {
	return db.ListSetsRow{
		ExerciseID: exercise,
		SessionID:  "ses_" + date,
		StartTime:  persistence.ToPgTimestamptz(day(date)),
		Weight:     weight,
		Reps:       reps,
	}
}

func testSessions(dates ...string) []db.ListSessionStatsRow {
	var out []db.ListSessionStatsRow
	for _, d := range dates {
		out = append(out, db.ListSessionStatsRow{
			StartTime:    persistence.ToPgTimestamptz(day(d)),
			TotalSeconds: 3600,
			Volume:       100.5,
		})
	}
	return out
}

func TestEstimated1RM(t *testing.T) {
	for _, tt := range []struct {
		weight float64
		reps   int32
		want   float64
	}{{100, 1, 100}, {60, 10, 80}, {62.5, 8, 79.17}, {0, 20, 0}} {
		if got := estimated1RM(tt.weight, tt.reps); got != tt.want {
			t.Errorf("estimated1RM(%v, %v) = %v, want %v", tt.weight, tt.reps, got, tt.want)
		}
	}
}

func TestProgressPoints(t *testing.T) {
	points := progressPoints([]db.ListSetsRow{
		testSet("a", "2026-01-01", 60, 5), testSet("a", "2026-01-01", 62.5, 1), testSet("a", "2026-01-01", 62.5, 2),
		testSet("a", "2026-01-03", 65, 3),
	})
	if len(points) != 2 {
		t.Fatalf("got %d points, want 2", len(points))
	}
	p := points[0]
	// The best estimated 1RM comes from the lighter set
	if p.TopWeight != 62.5 || p.TopWeightReps != 2 || p.Estimated1rm != 70 || p.Volume != 487.5 || p.TotalReps != 8 || p.Sets != 3 {
		t.Errorf("unexpected first point: %+v", p)
	}
	if got := progressPoints(nil); got == nil || len(got) != 0 {
		t.Errorf("no sets should be an empty list, got %#v", got)
	}
}

func TestExerciseRecords(t *testing.T) {
	r := exerciseRecords([]db.ListSetsRow{
		testSet("a", "2026-01-01", 60, 12), testSet("a", "2026-01-01", 60, 10),
		testSet("a", "2026-01-02", 70, 1),
		testSet("a", "2026-01-03", 70, 1), testSet("a", "2026-01-03", 60, 12),
	})
	if r.HeaviestWeight.Weight != 70 || !r.HeaviestWeight.Date.Equal(day("2026-01-02")) {
		t.Errorf("heaviest weight: %+v", r.HeaviestWeight)
	}
	if r.BestEstimated1rm.Estimated1rm != 84 || !r.BestEstimated1rm.Date.Equal(day("2026-01-01")) {
		t.Errorf("best 1RM: %+v", r.BestEstimated1rm)
	}
	if r.BestSessionVolume.Volume != 1320 || !r.BestSessionVolume.Date.Equal(day("2026-01-01")) {
		t.Errorf("best volume: %+v", r.BestSessionVolume)
	}
	if m := r.MostRepsByWeight; len(m) != 2 || m[0].Weight != 70 || m[1].Reps != 12 || !m[1].Date.Equal(day("2026-01-01")) {
		t.Errorf("most reps by weight: %+v", m)
	}
	if empty := exerciseRecords(nil); empty.HeaviestWeight != nil || empty.BestSessionVolume != nil || empty.MostRepsByWeight == nil {
		t.Errorf("no sets: %+v", empty)
	}
}

func TestPlateaus(t *testing.T) {
	got := plateaus([]db.ListSetsRow{
		testSet("bodyweight improving", "2026-01-01", 0, 8), testSet("bodyweight improving", "2026-01-02", 0, 9), testSet("bodyweight improving", "2026-01-03", 0, 10),
		testSet("bodyweight stuck", "2026-01-01", 0, 8), testSet("bodyweight stuck", "2026-01-02", 0, 8), testSet("bodyweight stuck", "2026-01-03", 0, 7),
		testSet("improving", "2026-01-01", 60, 8), testSet("improving", "2026-01-02", 60, 8), testSet("improving", "2026-01-03", 60, 9),
		testSet("stuck", "2026-01-01", 60, 8), testSet("stuck", "2026-01-02", 60, 8), testSet("stuck", "2026-01-03", 55, 8),
		testSet("too new", "2026-01-01", 60, 8), testSet("too new", "2026-01-02", 60, 8),
	}, 2)
	if len(got) != 2 || got[0].ExerciseId != "bodyweight stuck" || got[1].ExerciseId != "stuck" {
		t.Fatalf("got %+v", got)
	}
	if p := got[1]; p.SessionsSinceBest != 2 || !p.BestDate.Equal(day("2026-01-01")) || !p.LastPerformed.Equal(day("2026-01-03")) {
		t.Errorf("got %+v", p)
	}
}

func TestOverview(t *testing.T) {
	sessions := testSessions("2026-01-01", "2026-01-02")
	sessions[0].OverallPerceivedEffort = pgtype.Int4{Int32: 7, Valid: true}
	got := overview(sessions)
	// Sessions without effort don't lower the average
	if got.Sessions != 2 || got.Volume != 201 || *got.AverageSessionSeconds != 3600 || *got.AveragePerceivedEffort != 7 {
		t.Errorf("got %+v", got)
	}
	if empty := overview(nil); empty.AverageSessionSeconds != nil || empty.AveragePerceivedEffort != nil {
		t.Errorf("no sessions: %+v", empty)
	}
}

func TestActivityPeriods(t *testing.T) {
	// 2026-01-04 is a Sunday
	weeks, ok := activityPeriods(testSessions("2026-01-04", "2026-01-05", "2026-01-11", "2026-01-19"), false, time.UTC)
	want := []struct {
		start    string
		sessions int
	}{{"2025-12-29", 1}, {"2026-01-05", 2}, {"2026-01-12", 0}, {"2026-01-19", 1}}
	if !ok || len(weeks) != len(want) {
		t.Fatalf("got %+v", weeks)
	}
	for i, w := range want {
		if weeks[i].PeriodStart.Format(time.DateOnly) != w.start || weeks[i].Sessions != w.sessions {
			t.Errorf("week %d: got %+v, want %v", i, weeks[i], w)
		}
	}

	months, _ := activityPeriods(testSessions("2025-12-31", "2026-02-01"), true, time.UTC)
	if len(months) != 3 || months[1].Sessions != 0 || months[2].PeriodStart.Format(time.DateOnly) != "2026-02-01" {
		t.Errorf("got %+v", months)
	}

	if _, ok := activityPeriods(testSessions("0001-01-01", "2026-01-01"), false, time.UTC); ok {
		t.Error("expected too many periods")
	}
}

func TestWeekStartTimezone(t *testing.T) {
	// Sunday 23:30 in UTC is already Monday in Madrid
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 4, 23, 30, 0, 0, time.UTC)
	if got := weekStart(at, time.UTC).Format(time.DateOnly); got != "2025-12-29" {
		t.Errorf("UTC: got %s", got)
	}
	if got := weekStart(at, madrid).Format(time.DateOnly); got != "2026-01-05" {
		t.Errorf("Madrid: got %s", got)
	}
}

func TestConsistency(t *testing.T) {
	now := day("2026-01-28") // Wednesday
	for _, tt := range []struct {
		name             string
		dates            []string
		current, longest int
		average          float64
	}{
		{"no sessions", nil, 0, 0, 0},
		{"trained this week", []string{"2026-01-13", "2026-01-20", "2026-01-22", "2026-01-26"}, 3, 3, 1.33},
		{"not yet this week", []string{"2026-01-13", "2026-01-20"}, 2, 2, 0.67},
		{"broken streak", []string{"2026-01-01", "2026-01-06", "2026-01-13"}, 0, 3, 0.6},
		{"future sessions are ignored", []string{"2026-01-27", "2026-03-01"}, 1, 1, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := consistency(testSessions(tt.dates...), now, time.UTC)
			if got.CurrentStreakWeeks != tt.current || got.LongestStreakWeeks != tt.longest || got.AverageSessionsPerWeek != tt.average {
				t.Errorf("got %+v", got)
			}
		})
	}
}
