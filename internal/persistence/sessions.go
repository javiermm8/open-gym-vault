package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/javiermm8/open-gym-vault/internal/db"
)

type NewActivity struct {
	ExerciseID      *string // nil for rest activities
	ActivityType    string  // "exercise" or "rest"
	Reps            *int32
	Weight          *float32 // kg
	StartTime       time.Time
	EndTime         time.Time
	PerceivedEffort *int32
	ClientS         *json.RawMessage
}

type NewSession struct {
	UserID                 string
	TemplateID             *string // nil for free workouts
	StartTime              time.Time
	EndTime                time.Time
	OverallPerceivedEffort *int32
	BurnedCals             *int32
	UserNotes              *string
	Activities             []NewActivity
	ClientS                *json.RawMessage
}

func (s *Store) CreateSessionWithActivities(ctx context.Context, in NewSession) (db.Session, []db.Activity, error) {
	var session db.Session
	var activities []db.Activity

	err := s.WithTx(ctx, func(q *db.Queries) error {
		totalWeight := computeTotalWeight(in.Activities)

		var clientStuff json.RawMessage
		if in.ClientS != nil {
			clientStuff = *in.ClientS
		}

		var err error
		session, err = q.CreateSession(ctx, db.CreateSessionParams{
			UserID:                 in.UserID,
			TemplateID:             ToPgTextPtr(in.TemplateID),
			StartTime:              ToPgTimestamptz(in.StartTime),
			EndTime:                ToPgTimestamptz(in.EndTime),
			TotalTime:              ToPgInterval(in.EndTime.Sub(in.StartTime)),
			TotalWeight:            totalWeight,
			OverallPerceivedEffort: ToPgInt4Ptr(in.OverallPerceivedEffort),
			BurnedCals:             ToPgInt4Ptr(in.BurnedCals),
			UserNotes:              ToPgTextPtr(in.UserNotes),
			ClientS:                clientStuff,
		})
		if err != nil {
			return fmt.Errorf("creating session: %w", err)
		}

		activities = make([]db.Activity, 0, len(in.Activities))
		for i, a := range in.Activities {
			var clientStuff json.RawMessage
			if a.ClientS != nil {
				clientStuff = *a.ClientS
			}

			activity, err := q.CreateActivity(ctx, db.CreateActivityParams{
				UserIDInAct:     session.UserID,
				SessionID:       session.ID,
				ExerciseID:      ToPgTextPtr(a.ExerciseID),
				ActivityType:    a.ActivityType,
				Reps:            ToPgInt4Ptr(a.Reps),
				Weight:          ToPgNumericPtr(a.Weight),
				SortOrder:       int32(i),
				StartTime:       ToPgTimestamptz(a.StartTime),
				EndTime:         ToPgTimestamptz(a.EndTime),
				TotalTime:       ToPgInterval(a.EndTime.Sub(a.StartTime)),
				PerceivedEffort: ToPgInt4Ptr(a.PerceivedEffort),
				ClientS:         clientStuff,
			})
			if err != nil {
				return fmt.Errorf("creating activity %d: %w", i, err)
			}
			activities = append(activities, activity)
		}

		return nil
	})
	if err != nil {
		return db.Session{}, nil, err
	}

	return session, activities, nil
}

func computeTotalWeight(activities []NewActivity) int32 {
	var total float64
	for _, a := range activities {
		if a.Weight == nil || a.Reps == nil {
			continue
		}
		total += float64(*a.Weight) * float64(*a.Reps)
	}
	return int32(math.Round(total))
}

func (s *Store) QuerySession(ctx context.Context, sessionID string) (db.Session, []db.Activity, error) {
	session, err := s.Queries.GetSessionByID(ctx, sessionID)
	if err != nil {
		return db.Session{}, nil, fmt.Errorf("Quering session: %w", err)
	}

	activities, err := s.Queries.ListActivitiesBySession(ctx, sessionID)
	if err != nil {
		return db.Session{}, nil, fmt.Errorf("Listing activities: %w", err)
	}

	return session, activities, nil
}

func (s *Store) QuerySessions(ctx context.Context, userID string) ([]db.Session, error) {
	sessions, err := s.Queries.ListSessionsByUser(ctx, userID)
	if err != nil {
		return []db.Session{}, fmt.Errorf("Quering sessions: %w", err)
	}

	return sessions, nil
}

func (s *Store) QueryActivities(ctx context.Context, sessionID string) ([]db.Activity, error) {
	activity, err := s.Queries.ListActivitiesBySession(ctx, sessionID)
	if err != nil {
		return []db.Activity{}, fmt.Errorf("Quering activities: %w", err)
	}

	return activity, nil
}

func (s *Store) QueryActivitiesByUser(ctx context.Context, userID string) ([]db.Activity, error) {
	activities, err := s.Queries.ListActivitiesByUser(ctx, userID)
	if err != nil {
		return []db.Activity{}, fmt.Errorf("Quering activities: %w", err)
	}

	return activities, nil
}
