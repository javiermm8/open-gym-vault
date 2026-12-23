package api

import (
	"math"
	"time"

	"github.com/javiermm8/open-gym-vault/internal/db"
	"github.com/javiermm8/open-gym-vault/internal/persistence"
)

// performedSet is a set the user logged in a past session.
type performedSet struct {
	weight   float32
	reps     int32
	loggedAt time.Time
}

// groupPerformedSets groups sets by the template set they correspond to: the nth set of an exercise in a
// session matches the nth set of that exercise in the template. Rows must come sorted by session, newest
// first, and by sort_order inside each session. Each group keeps the newest first order.
func groupPerformedSets(rows []db.ListPerformedSetsByTemplateRow) map[persistence.SetKey][]performedSet {
	history := make(map[persistence.SetKey][]performedSet)
	var counter persistence.SetCounter
	session := ""
	for _, r := range rows {
		if r.SessionID != session {
			session = r.SessionID
			counter = persistence.SetCounter{}
		}
		key := counter.Next(r.ExerciseID.String)
		weight := persistence.FromPgNumericPtr(r.Weight)
		if weight == nil {
			continue
		}
		history[key] = append(history[key], performedSet{weight: *weight, reps: r.Reps.Int32, loggedAt: r.CreatedAt.Time})
	}
	return history
}

// nextTargets returns the weight and reps for the next workout. It continues from what the user last lifted and
// steps up once they've repeated it for enough sessions in a row. Without a progression it's the template's targets.
func nextTargets(a db.TemplateActivity, history []performedSet) (*float32, *int32) {
	weight := persistence.FromPgNumericPtr(a.Weight)
	reps := persistence.FromPgInt4Ptr(a.Reps)
	if !a.EverySessions.Valid {
		return weight, reps
	}
	progressesReps := a.RepsIncrement.Valid

	var last performedSet
	streak := 0
	for _, set := range history {
		// Logged before the user set the current targets, so it no longer counts
		if set.loggedAt.Before(a.TargetsSetAt.Time) {
			continue
		}
		if streak > 0 && (set.weight != last.weight || progressesReps && set.reps != last.reps) {
			break
		}
		if streak == 0 {
			last = set
		}
		streak++
	}
	if streak == 0 {
		return weight, reps
	}

	weight = &last.weight
	if progressesReps {
		reps = &last.reps
	}
	if streak < int(a.EverySessions.Int32) {
		return weight, reps
	}

	// Reps go first, until they reach the maximum
	if progressesReps && (!a.MaxReps.Valid || last.reps < a.MaxReps.Int32) {
		next := last.reps + a.RepsIncrement.Int32
		if a.MaxReps.Valid {
			next = min(next, a.MaxReps.Int32)
		}
		return weight, &next
	}

	if increment := persistence.FromPgNumericPtr(a.WeightIncrement); increment != nil {
		next := float32(math.Round((float64(last.weight)+float64(*increment))*100) / 100)
		// When progressing both, reps start over with the new weight
		return &next, persistence.FromPgInt4Ptr(a.Reps)
	}
	return weight, reps
}
