package api

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/javiermm8/open-gym-vault/internal/db"
	"github.com/javiermm8/open-gym-vault/internal/persistence"
)

func TestNextWeight(t *testing.T) {
	f := func(v float32) *float32 { return &v }
	setAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		target        *float32
		noProgression bool
		old           []float32 // lifted before the target was set, newest first
		lifted        []float32 // newest first
		want          *float32
	}{
		{name: "no history uses the target", target: f(60), want: f(60)},
		{name: "not enough sessions yet", target: f(60), lifted: []float32{60}, want: f(60)},
		{name: "enough sessions", target: f(60), lifted: []float32{60, 60}, want: f(61.25)},
		{name: "first session after an increase", target: f(60), lifted: []float32{61.25, 60, 60}, want: f(61.25)},
		{name: "second increase", target: f(60), lifted: []float32{61.25, 61.25, 60, 60}, want: f(62.5)},
		{name: "user ignored the increase", target: f(60), lifted: []float32{60, 60, 60}, want: f(61.25)},
		{name: "user went lighter", target: f(60), lifted: []float32{55, 60, 60}, want: f(55)},
		{name: "user went heavier", target: f(60), lifted: []float32{70, 70, 60}, want: f(71.25)},
		{name: "history before the target is ignored", target: f(50), old: []float32{60, 60}, want: f(50)},
		{name: "old history doesn't count towards the streak", target: f(60), old: []float32{60}, lifted: []float32{60}, want: f(60)},
		{name: "no progression keeps the target", target: f(60), noProgression: true, lifted: []float32{70, 70}, want: f(60)},
		{name: "no target and no history"},
		{name: "no target continues from history", lifted: []float32{40, 40}, want: f(41.25)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := db.TemplateActivity{
				Weight:       persistence.ToPgNumericPtr(tt.target),
				TargetsSetAt: persistence.ToPgTimestamptz(setAt),
			}
			if !tt.noProgression {
				a.WeightIncrement = persistence.ToPgNumericPtr(f(1.25))
				a.EverySessions = pgtype.Int4{Int32: 2, Valid: true}
			}
			var history []performedSet
			for _, w := range tt.lifted {
				history = append(history, performedSet{weight: w, loggedAt: setAt.Add(time.Hour)})
			}
			for _, w := range tt.old {
				history = append(history, performedSet{weight: w, loggedAt: setAt.Add(-time.Hour)})
			}

			got, _ := nextTargets(a, history)
			if (got == nil) != (tt.want == nil) || got != nil && *got != *tt.want {
				t.Errorf("got %v, want %v", persistence.ToPgNumericPtr(got), persistence.ToPgNumericPtr(tt.want))
			}
		})
	}
}

func TestNextTargetsWithReps(t *testing.T) {
	type set struct {
		weight float32
		reps   int32
	}
	i4 := func(v int32) pgtype.Int4 { return pgtype.Int4{Int32: v, Valid: v != 0} }

	tests := []struct {
		name      string
		increment float32 // 0 to only progress reps
		maxReps   int32   // 0 for no maximum
		lifted    []set   // newest first
		want      set
	}{
		{"both: no history", 2.5, 12, nil, set{60, 8}},
		{"both: not enough sessions", 2.5, 12, []set{{60, 8}}, set{60, 8}},
		{"both: reps go up first", 2.5, 12, []set{{60, 8}, {60, 8}}, set{60, 10}},
		{"both: stays after an increase", 2.5, 12, []set{{60, 10}, {60, 8}, {60, 8}}, set{60, 10}},
		{"both: reps stop at the maximum", 2.5, 12, []set{{60, 11}, {60, 11}}, set{60, 12}},
		{"both: maximum reached once", 2.5, 12, []set{{60, 12}, {60, 10}}, set{60, 12}},
		{"both: weight goes up and reps start over", 2.5, 12, []set{{60, 12}, {60, 12}}, set{62.5, 8}},
		{"both: above the maximum", 2.5, 12, []set{{60, 15}, {60, 15}}, set{62.5, 8}},
		{"both: missed reps don't increase the weight", 2.5, 12, []set{{60, 9}, {60, 12}}, set{60, 9}},
		{"both: continues with the new weight", 2.5, 12, []set{{62.5, 8}, {62.5, 8}, {60, 12}}, set{62.5, 10}},
		{"reps only: goes up", 0, 0, []set{{60, 20}, {60, 20}}, set{60, 22}},
		{"reps only: stays at the maximum", 0, 12, []set{{60, 12}, {60, 12}}, set{60, 12}},
		{"reps only: weight follows the user", 0, 0, []set{{65, 8}}, set{65, 8}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := float32(60)
			a := db.TemplateActivity{
				Weight:        persistence.ToPgNumericPtr(&base),
				Reps:          i4(8),
				EverySessions: i4(2),
				RepsIncrement: i4(2),
				MaxReps:       i4(tt.maxReps),
			}
			if tt.increment != 0 {
				a.WeightIncrement = persistence.ToPgNumericPtr(&tt.increment)
			}
			var history []performedSet
			for _, s := range tt.lifted {
				history = append(history, performedSet{weight: s.weight, reps: s.reps, loggedAt: time.Now()})
			}

			weight, reps := nextTargets(a, history)
			if weight == nil || reps == nil {
				t.Fatalf("got nil targets, want %v", tt.want)
			}
			if got := (set{*weight, *reps}); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGroupPerformedSets(t *testing.T) {
	row := func(session, exercise string, weight float32) db.ListPerformedSetsByTemplateRow {
		return db.ListPerformedSetsByTemplateRow{
			SessionID:  session,
			ExerciseID: persistence.ToPgText(exercise),
			Weight:     persistence.ToPgNumericPtr(&weight),
		}
	}
	history := groupPerformedSets([]db.ListPerformedSetsByTemplateRow{
		row("new", "bench", 60), row("new", "squat", 100), row("new", "bench", 50),
		row("old", "bench", 59),
	})

	check := func(exercise string, set int, want ...float32) {
		t.Helper()
		got := history[persistence.SetKey{ExerciseID: exercise, Set: set}]
		if len(got) != len(want) {
			t.Fatalf("%s set %d: got %v, want %v", exercise, set, got, want)
		}
		for i := range want {
			if got[i].weight != want[i] {
				t.Errorf("%s set %d: got %v, want %v", exercise, set, got, want)
			}
		}
	}
	check("bench", 0, 60, 59)
	check("bench", 1, 50) // skipped in the old session
	check("squat", 0, 100)
}
