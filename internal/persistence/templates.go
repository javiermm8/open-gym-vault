package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/javiermm8/open-gym-vault/internal/db"
)

type NewTemplateActivity struct {
	ExerciseID      *string // nil for rest activities
	ActivityType    string  // "exercise", "rest" or "other"
	Reps            *int32
	Weight          *float32 // kg
	DurationSeconds *int32
	Progression     *NewProgression
	ClientS         *json.RawMessage
}

// NewProgression has at least one of WeightIncrement and RepsIncrement.
type NewProgression struct {
	EverySessions   int32
	WeightIncrement *float32 // kg
	RepsIncrement   *int32
	MaxReps         *int32
}

// SetKey identifies a set by its exercise and its position among the sets of that exercise.
// Unlike ids, it survives template edits and can be matched against the sets of a session.
type SetKey struct {
	ExerciseID string
	Set        int
}

// SetCounter hands out the SetKeys of a list of sets.
type SetCounter map[string]int

func (c SetCounter) Next(exerciseID string) SetKey {
	key := SetKey{ExerciseID: exerciseID, Set: c[exerciseID]}
	c[exerciseID]++
	return key
}

type NewTemplate struct {
	UserID     string
	Name       string
	UserNotes  *string
	Activities []NewTemplateActivity
	ClientS    *json.RawMessage
}

func (s *Store) CreateTemplateWithActivities(ctx context.Context, in NewTemplate) (db.Template, []db.TemplateActivity, error) {
	var template db.Template
	var activities []db.TemplateActivity

	err := s.WithTx(ctx, func(q *db.Queries) error {
		var clientStuff json.RawMessage
		if in.ClientS != nil {
			clientStuff = *in.ClientS
		}

		var err error
		template, err = q.CreateTemplate(ctx, db.CreateTemplateParams{
			UserID:    in.UserID,
			Name:      in.Name,
			UserNotes: ToPgTextPtr(in.UserNotes),
			ClientS:   clientStuff,
		})
		if err != nil {
			return fmt.Errorf("creating template: %w", err)
		}

		activities, err = insertTemplateActivities(ctx, q, template.ID, in.Activities, nil)
		return err
	})
	if err != nil {
		return db.Template{}, nil, err
	}

	return template, activities, nil
}

// UpdateTemplateWithActivities replaces a template and all of its activities.
// Returns pgx.ErrNoRows if the template doesn't exist or doesn't belong to in.UserID.
func (s *Store) UpdateTemplateWithActivities(ctx context.Context, templateID string, in NewTemplate) (db.Template, []db.TemplateActivity, error) {
	var template db.Template
	var activities []db.TemplateActivity

	err := s.WithTx(ctx, func(q *db.Queries) error {
		var clientStuff json.RawMessage
		if in.ClientS != nil {
			clientStuff = *in.ClientS
		}

		var err error
		template, err = q.UpdateTemplate(ctx, db.UpdateTemplateParams{
			ID:        templateID,
			UserID:    in.UserID,
			Name:      in.Name,
			UserNotes: ToPgTextPtr(in.UserNotes),
			ClientS:   clientStuff,
		})
		if err != nil {
			return fmt.Errorf("updating template: %w", err)
		}

		old, err := q.ListTemplateActivities(ctx, template.ID)
		if err != nil {
			return fmt.Errorf("listing old template activities: %w", err)
		}

		if err := q.DeleteTemplateActivities(ctx, template.ID); err != nil {
			return fmt.Errorf("deleting old template activities: %w", err)
		}

		activities, err = insertTemplateActivities(ctx, q, template.ID, in.Activities, old)
		return err
	})
	if err != nil {
		return db.Template{}, nil, err
	}

	return template, activities, nil
}

// insertTemplateActivities saves the activities of a template. old are the ones being replaced, if any: sets that
// keep their targets also keep their targets_set_at, so unrelated edits don't restart the progression.
func insertTemplateActivities(ctx context.Context, q *db.Queries, templateID string, in []NewTemplateActivity, old []db.TemplateActivity) ([]db.TemplateActivity, error) {
	oldSets := make(map[SetKey]db.TemplateActivity)
	oldCounter := SetCounter{}
	for _, a := range old {
		if a.ActivityType == "exercise" {
			oldSets[oldCounter.Next(a.ExerciseID.String)] = a
		}
	}

	counter := SetCounter{}
	activities := make([]db.TemplateActivity, 0, len(in))
	for i, a := range in {
		var clientStuff json.RawMessage
		if a.ClientS != nil {
			clientStuff = *a.ClientS
		}

		var targetsSetAt pgtype.Timestamptz // the database defaults to now()
		if a.ActivityType == "exercise" && a.ExerciseID != nil {
			if prev, ok := oldSets[counter.Next(*a.ExerciseID)]; ok && sameTargets(prev, a) {
				targetsSetAt = prev.TargetsSetAt
			}
		}

		var progression NewProgression
		var everySessions *int32
		if a.Progression != nil {
			progression = *a.Progression
			everySessions = &progression.EverySessions
		}

		activity, err := q.CreateTemplateActivity(ctx, db.CreateTemplateActivityParams{
			TemplateID:      templateID,
			ExerciseID:      ToPgTextPtr(a.ExerciseID),
			ActivityType:    a.ActivityType,
			Reps:            ToPgInt4Ptr(a.Reps),
			Weight:          ToPgNumericPtr(a.Weight),
			DurationSeconds: ToPgInt4Ptr(a.DurationSeconds),
			EverySessions:   ToPgInt4Ptr(everySessions),
			WeightIncrement: ToPgNumericPtr(progression.WeightIncrement),
			RepsIncrement:   ToPgInt4Ptr(progression.RepsIncrement),
			MaxReps:         ToPgInt4Ptr(progression.MaxReps),
			TargetsSetAt:    targetsSetAt,
			SortOrder:       int32(i),
			ClientS:         clientStuff,
		})
		if err != nil {
			return nil, fmt.Errorf("creating template activity %d: %w", i, err)
		}
		activities = append(activities, activity)
	}

	return activities, nil
}

// sameTargets reports whether an edited set should keep its progress. Changing the weight always restarts it.
// Changing the reps only does when reps are all that progresses: otherwise it'd throw away the weight progress.
func sameTargets(prev db.TemplateActivity, a NewTemplateActivity) bool {
	if !sameWeight(FromPgNumericPtr(prev.Weight), a.Weight) {
		return false
	}
	repsOnly := a.Progression != nil && a.Progression.WeightIncrement == nil
	return !repsOnly || prev.Reps == ToPgInt4Ptr(a.Reps)
}

// sameWeight compares weights with the two decimals the database stores.
func sameWeight(a, b *float32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return math.Round(float64(*a)*100) == math.Round(float64(*b)*100)
}

func (s *Store) QueryPerformedSets(ctx context.Context, templateID string) ([]db.ListPerformedSetsByTemplateRow, error) {
	sets, err := s.Queries.ListPerformedSetsByTemplate(ctx, ToPgText(templateID))
	if err != nil {
		return nil, fmt.Errorf("querying performed sets: %w", err)
	}

	return sets, nil
}

func (s *Store) QueryTemplate(ctx context.Context, templateID string) (db.Template, error) {
	template, err := s.Queries.GetTemplateByID(ctx, templateID)
	if err != nil {
		return db.Template{}, fmt.Errorf("querying template: %w", err)
	}

	return template, nil
}

func (s *Store) QueryTemplates(ctx context.Context, userID string) ([]db.Template, error) {
	templates, err := s.Queries.ListTemplatesByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("querying templates: %w", err)
	}

	return templates, nil
}

func (s *Store) QueryTemplateActivities(ctx context.Context, templateID string) ([]db.TemplateActivity, error) {
	activities, err := s.Queries.ListTemplateActivities(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("querying template activities: %w", err)
	}

	return activities, nil
}

func (s *Store) QueryTemplateActivitiesByUser(ctx context.Context, userID string) ([]db.TemplateActivity, error) {
	activities, err := s.Queries.ListTemplateActivitiesByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("querying template activities: %w", err)
	}

	return activities, nil
}
