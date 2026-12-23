package api

import (
	"context"
	"errors"
	"log"
	"time"
	_ "time/tzdata" // so tz works even if the system has no timezone database
	"unicode/utf8"

	"github.com/javiermm8/open-gym-vault/internal/api/gen"
	"github.com/javiermm8/open-gym-vault/internal/persistence"
)

func (s *Server) GetPersonalRecord(ctx context.Context, r gen.GetPersonalRecordRequestObject) (gen.GetPersonalRecordResponseObject, error) {
	if r.Id == "" {
		return gen.GetPersonalRecord400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{
				Error: "id is required",
			},
		}, nil
	}
	if utf8.RuneCountInString(r.Id) != 36 {
		return gen.GetPersonalRecord400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{
				Error: "id must be a valid exercise id",
			},
		}, nil
	}

	pr, err := s.store.CalculatePR(ctx, AuthenticateUserID(ctx), r.Id)
	if err != nil {
		log.Printf("500 at GetPersonalRecord: %v", err)
		return nil, err
	}
	return gen.GetPersonalRecord200JSONResponse{
		MaxWeight: &pr,
	}, nil
}

func parseTimeRange(from, to *time.Time) (persistence.TimeRange, error) {
	if from != nil && to != nil && !from.Before(*to) {
		return persistence.TimeRange{}, errors.New("from must be before to")
	}
	return persistence.TimeRange{From: from, To: to}, nil
}

// parseTimezone defaults to UTC.
func parseTimezone(tz *string) (*time.Location, error) {
	if tz == nil {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(*tz)
	// Local would be the timezone of the server
	if err != nil || *tz == "" || *tz == "Local" {
		return nil, errors.New("tz must be a valid timezone name, like Europe/Madrid")
	}
	return loc, nil
}

func (s *Server) GetExerciseProgress(ctx context.Context, r gen.GetExerciseProgressRequestObject) (gen.GetExerciseProgressResponseObject, error) {
	if utf8.RuneCountInString(r.Id) != 36 {
		return gen.GetExerciseProgress400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: "id must be a valid exercise id"},
		}, nil
	}
	timeRange, err := parseTimeRange(r.Params.From, r.Params.To)
	if err != nil {
		return gen.GetExerciseProgress400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: err.Error()},
		}, nil
	}

	sets, err := s.store.QuerySets(ctx, AuthenticateUserID(ctx), &r.Id, timeRange)
	if err != nil {
		log.Printf("500 at GetExerciseProgress: %v", err)
		return nil, err
	}
	return gen.GetExerciseProgress200JSONResponse(progressPoints(sets)), nil
}

func (s *Server) GetExerciseRecords(ctx context.Context, r gen.GetExerciseRecordsRequestObject) (gen.GetExerciseRecordsResponseObject, error) {
	if utf8.RuneCountInString(r.Id) != 36 {
		return gen.GetExerciseRecords400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: "id must be a valid exercise id"},
		}, nil
	}

	sets, err := s.store.QuerySets(ctx, AuthenticateUserID(ctx), &r.Id, persistence.TimeRange{})
	if err != nil {
		log.Printf("500 at GetExerciseRecords: %v", err)
		return nil, err
	}
	return gen.GetExerciseRecords200JSONResponse(exerciseRecords(sets)), nil
}

func (s *Server) GetOverviewStats(ctx context.Context, r gen.GetOverviewStatsRequestObject) (gen.GetOverviewStatsResponseObject, error) {
	timeRange, err := parseTimeRange(r.Params.From, r.Params.To)
	if err != nil {
		return gen.GetOverviewStats400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: err.Error()},
		}, nil
	}

	sessions, err := s.store.QuerySessionStats(ctx, AuthenticateUserID(ctx), nil, timeRange)
	if err != nil {
		log.Printf("500 at GetOverviewStats: %v", err)
		return nil, err
	}
	return gen.GetOverviewStats200JSONResponse(overview(sessions)), nil
}

func (s *Server) GetActivityStats(ctx context.Context, r gen.GetActivityStatsRequestObject) (gen.GetActivityStatsResponseObject, error) {
	timeRange, err := parseTimeRange(r.Params.From, r.Params.To)
	if err != nil {
		return gen.GetActivityStats400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: err.Error()},
		}, nil
	}
	loc, err := parseTimezone(r.Params.Tz)
	if err != nil {
		return gen.GetActivityStats400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: err.Error()},
		}, nil
	}
	monthly := false
	if r.Params.Interval != nil {
		switch *r.Params.Interval {
		case "week":
		case "month":
			monthly = true
		default:
			return gen.GetActivityStats400JSONResponse{
				BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: `interval must be "week" or "month"`},
			}, nil
		}
	}

	sessions, err := s.store.QuerySessionStats(ctx, AuthenticateUserID(ctx), nil, timeRange)
	if err != nil {
		log.Printf("500 at GetActivityStats: %v", err)
		return nil, err
	}
	periods, ok := activityPeriods(sessions, monthly, loc)
	if !ok {
		return gen.GetActivityStats400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: "there are too many periods between your first and last session, use from and to"},
		}, nil
	}
	return gen.GetActivityStats200JSONResponse(periods), nil
}

func (s *Server) GetConsistencyStats(ctx context.Context, r gen.GetConsistencyStatsRequestObject) (gen.GetConsistencyStatsResponseObject, error) {
	loc, err := parseTimezone(r.Params.Tz)
	if err != nil {
		return gen.GetConsistencyStats400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: err.Error()},
		}, nil
	}

	sessions, err := s.store.QuerySessionStats(ctx, AuthenticateUserID(ctx), nil, persistence.TimeRange{})
	if err != nil {
		log.Printf("500 at GetConsistencyStats: %v", err)
		return nil, err
	}
	return gen.GetConsistencyStats200JSONResponse(consistency(sessions, time.Now(), loc)), nil
}

func (s *Server) ListExerciseStats(ctx context.Context, r gen.ListExerciseStatsRequestObject) (gen.ListExerciseStatsResponseObject, error) {
	timeRange, err := parseTimeRange(r.Params.From, r.Params.To)
	if err != nil {
		return gen.ListExerciseStats400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: err.Error()},
		}, nil
	}

	exercises, err := s.store.QueryExerciseStats(ctx, AuthenticateUserID(ctx), timeRange)
	if err != nil {
		log.Printf("500 at ListExerciseStats: %v", err)
		return nil, err
	}

	out := make([]gen.ExerciseStats, len(exercises))
	for i, e := range exercises {
		out[i] = gen.ExerciseStats{
			ExerciseId:             e.ExerciseID,
			ExerciseName:           e.ExerciseName,
			Sessions:               int(e.Sessions),
			Sets:                   int(e.Sets),
			Reps:                   int(e.Reps),
			Volume:                 round2(e.Volume),
			LastPerformed:          e.LastPerformed.Time,
			AveragePerceivedEffort: average(e.EffortSum, e.EffortCount),
			AverageRestSeconds:     average(e.RestSeconds, e.RestCount),
		}
	}
	return gen.ListExerciseStats200JSONResponse(out), nil
}

func (s *Server) GetTemplateStats(ctx context.Context, r gen.GetTemplateStatsRequestObject) (gen.GetTemplateStatsResponseObject, error) {
	if utf8.RuneCountInString(r.Id) != 36 {
		return gen.GetTemplateStats400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: "id must be a valid template id"},
		}, nil
	}
	timeRange, err := parseTimeRange(r.Params.From, r.Params.To)
	if err != nil {
		return gen.GetTemplateStats400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: err.Error()},
		}, nil
	}

	owned, _, err := s.queryOwnedTemplate(ctx, r.Id)
	if err != nil {
		log.Printf("500 at GetTemplateStats: %v", err)
		return nil, err
	}
	if !owned {
		return gen.GetTemplateStats403JSONResponse{Error: "forbidden"}, nil
	}

	sessions, err := s.store.QuerySessionStats(ctx, AuthenticateUserID(ctx), &r.Id, timeRange)
	if err != nil {
		log.Printf("500 at GetTemplateStats: %v", err)
		return nil, err
	}

	out := gen.GetTemplateStats200JSONResponse{
		TimesDone: len(sessions),
		Sessions:  make([]gen.TemplateSessionStats, len(sessions)),
	}
	for i, session := range sessions {
		out.Sessions[i] = gen.TemplateSessionStats{
			SessionId:        session.ID,
			Date:             session.StartTime.Time,
			TotalTimeSeconds: int(session.TotalSeconds),
			Volume:           round2(session.Volume),
		}
		out.LastDone = &out.Sessions[i].Date
	}
	return out, nil
}

func (s *Server) ListPlateaus(ctx context.Context, r gen.ListPlateausRequestObject) (gen.ListPlateausResponseObject, error) {
	minSessions := 5
	if r.Params.Sessions != nil {
		minSessions = *r.Params.Sessions
	}
	if minSessions < 1 || minSessions > 1000 {
		return gen.ListPlateaus400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: "sessions must be between 1 and 1000"},
		}, nil
	}

	sets, err := s.store.QuerySets(ctx, AuthenticateUserID(ctx), nil, persistence.TimeRange{})
	if err != nil {
		log.Printf("500 at ListPlateaus: %v", err)
		return nil, err
	}
	return gen.ListPlateaus200JSONResponse(plateaus(sets, minSessions)), nil
}
