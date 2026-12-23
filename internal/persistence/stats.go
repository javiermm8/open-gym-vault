package persistence

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/javiermm8/open-gym-vault/internal/db"
)

// TimeRange includes From and excludes To. nil means there's no limit.
type TimeRange struct {
	From *time.Time
	To   *time.Time
}

func toPgTimestamptzPtr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return ToPgTimestamptz(*t)
}

// QuerySessionStats returns the totals of each session, oldest first. templateID is optional.
func (s *Store) QuerySessionStats(ctx context.Context, userID string, templateID *string, r TimeRange) ([]db.ListSessionStatsRow, error) {
	rows, err := s.Queries.ListSessionStats(ctx, db.ListSessionStatsParams{
		UserID:     userID,
		TemplateID: ToPgTextPtr(templateID),
		FromTime:   toPgTimestamptzPtr(r.From),
		ToTime:     toPgTimestamptzPtr(r.To),
	})
	if err != nil {
		return nil, fmt.Errorf("querying session stats: %w", err)
	}
	return rows, nil
}

// QuerySets returns the user's sets sorted by exercise and then by date. exerciseID is optional.
func (s *Store) QuerySets(ctx context.Context, userID string, exerciseID *string, r TimeRange) ([]db.ListSetsRow, error) {
	rows, err := s.Queries.ListSets(ctx, db.ListSetsParams{
		UserID:     userID,
		ExerciseID: ToPgTextPtr(exerciseID),
		FromTime:   toPgTimestamptzPtr(r.From),
		ToTime:     toPgTimestamptzPtr(r.To),
	})
	if err != nil {
		return nil, fmt.Errorf("querying sets: %w", err)
	}
	return rows, nil
}

func (s *Store) QueryExerciseStats(ctx context.Context, userID string, r TimeRange) ([]db.ListExerciseStatsRow, error) {
	rows, err := s.Queries.ListExerciseStats(ctx, db.ListExerciseStatsParams{
		UserID:   userID,
		FromTime: toPgTimestamptzPtr(r.From),
		ToTime:   toPgTimestamptzPtr(r.To),
	})
	if err != nil {
		return nil, fmt.Errorf("querying exercise stats: %w", err)
	}
	return rows, nil
}
