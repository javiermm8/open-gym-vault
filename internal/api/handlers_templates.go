package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/javiermm8/open-gym-vault/internal/api/gen"
	"github.com/javiermm8/open-gym-vault/internal/db"
	"github.com/javiermm8/open-gym-vault/internal/persistence"
)

// validateTemplateActivity returns a message describing what's wrong, or "" if the activity is valid.
func validateTemplateActivity(a gen.CreateTemplateActivityRequest) string {
	switch a.ActivityType {
	case "exercise":
		if a.ExerciseId == nil {
			return `exercise_id is required when activity_type is "exercise"`
		}
	case "rest":
		if a.ExerciseId != nil {
			return `exercise_id must not be set when activity_type is "rest"`
		}
		if a.Reps != nil {
			return `reps must not be set when activity_type is "rest"`
		}
		if a.Weight != nil {
			return `weight must not be set when activity_type is "rest"`
		}
	case "other":
	default:
		return `activity_type must be "exercise", "rest" or "other"`
	}
	if msg := validateWeight(a.Weight); msg != "" {
		return msg
	}
	if a.DurationSeconds != nil && *a.DurationSeconds < 0 {
		return "duration_seconds must not be negative"
	}
	if p := a.Progression; p != nil {
		if a.ActivityType != "exercise" {
			return `progression can only be set when activity_type is "exercise"`
		}
		if msg := validateProgression(*p, a.Reps); msg != "" {
			return msg
		}
	}
	return ""
}

// validateProgression returns a message describing what's wrong, or "" if the progression is valid.
func validateProgression(p gen.Progression, reps *int) string {
	if p.EverySessions < 1 || p.EverySessions > 365 {
		return "progression.every_sessions must be between 1 and 365"
	}
	if p.WeightIncrement == nil && p.RepsIncrement == nil {
		return "progression needs weight_increment, reps_increment or both"
	}
	if p.WeightIncrement != nil && *p.WeightIncrement < 0.01 {
		return "progression.weight_increment must be at least 0.01"
	}
	if p.RepsIncrement != nil && (*p.RepsIncrement < 1 || *p.RepsIncrement > 1000) {
		return "progression.reps_increment must be between 1 and 1000"
	}
	if p.MaxReps != nil {
		if p.RepsIncrement == nil {
			return "progression.max_reps can only be set together with reps_increment"
		}
		if *p.MaxReps < 1 || *p.MaxReps > 10000 {
			return "progression.max_reps must be between 1 and 10000"
		}
		if reps != nil && *p.MaxReps <= *reps {
			return "progression.max_reps must be higher than reps"
		}
	}
	if p.WeightIncrement != nil && p.RepsIncrement != nil && (p.MaxReps == nil || reps == nil) {
		return "reps and progression.max_reps are required when progressing both reps and weight"
	}
	return ""
}

// toNewTemplate validates the request body. The returned message describes what's wrong, or is "" if it's valid.
func toNewTemplate(userID string, body gen.CreateTemplateRequest) (persistence.NewTemplate, string) {
	if body.Name == "" {
		return persistence.NewTemplate{}, "name is required"
	}
	// Without this, a PUT that forgets activities would silently wipe them
	if body.Activities == nil {
		return persistence.NewTemplate{}, "activities is required"
	}

	activities := make([]persistence.NewTemplateActivity, len(body.Activities))
	for i, a := range body.Activities {
		if msg := validateTemplateActivity(a); msg != "" {
			return persistence.NewTemplate{}, fmt.Sprintf("activity %d: %s", i, msg)
		}
		activityClientS, err := clientS(a.ClientS)
		if err != nil {
			return persistence.NewTemplate{}, fmt.Sprintf("invalid client_s in activity %d", i)
		}
		activities[i] = persistence.NewTemplateActivity{
			ExerciseID:      a.ExerciseId,
			ActivityType:    string(a.ActivityType),
			Reps:            ToInt32Ptr(a.Reps),
			Weight:          a.Weight,
			DurationSeconds: ToInt32Ptr(a.DurationSeconds),
			ClientS:         activityClientS,
		}
		if a.Progression != nil {
			activities[i].Progression = &persistence.NewProgression{
				EverySessions:   int32(a.Progression.EverySessions),
				WeightIncrement: a.Progression.WeightIncrement,
				RepsIncrement:   ToInt32Ptr(a.Progression.RepsIncrement),
				MaxReps:         ToInt32Ptr(a.Progression.MaxReps),
			}
		}
	}

	templateClientS, err := clientS(body.ClientS)
	if err != nil {
		return persistence.NewTemplate{}, "invalid client_s"
	}

	return persistence.NewTemplate{
		UserID:     userID,
		Name:       body.Name,
		UserNotes:  body.UserNotes,
		Activities: activities,
		ClientS:    templateClientS,
	}, ""
}

// dbErrorMessage returns a message for database errors caused by bad input, or "" for any other error.
func dbErrorMessage(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23514", "22003": // check violation, numeric out of range
			return "invalid data"
		case "23503":
			return "references a resource that does not exist"
		}
	}
	return ""
}

func (s *Server) CreateTemplate(ctx context.Context, r gen.CreateTemplateRequestObject) (gen.CreateTemplateResponseObject, error) {
	badRequest := func(msg string) gen.CreateTemplate400JSONResponse {
		return gen.CreateTemplate400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: msg},
		}
	}

	in, msg := toNewTemplate(AuthenticateUserID(ctx), *r.Body)
	if msg != "" {
		return badRequest(msg), nil
	}

	template, activities, err := s.store.CreateTemplateWithActivities(ctx, in)
	if err != nil {
		if msg := dbErrorMessage(err); msg != "" {
			return badRequest(msg), nil
		}
		log.Printf("500 at CreateTemplate: %v", err)
		return nil, err
	}

	return gen.CreateTemplate201JSONResponse(toTemplateResponse(template, activities)), nil
}

func (s *Server) UpdateTemplateById(ctx context.Context, r gen.UpdateTemplateByIdRequestObject) (gen.UpdateTemplateByIdResponseObject, error) {
	badRequest := func(msg string) gen.UpdateTemplateById400JSONResponse {
		return gen.UpdateTemplateById400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: msg},
		}
	}

	if utf8.RuneCountInString(r.Id) != 36 {
		return badRequest("id must be a valid template id"), nil
	}

	in, msg := toNewTemplate(AuthenticateUserID(ctx), *r.Body)
	if msg != "" {
		return badRequest(msg), nil
	}

	template, activities, err := s.store.UpdateTemplateWithActivities(ctx, r.Id, in)
	if err != nil {
		// Either it doesn't exist or it belongs to another user
		if errors.Is(err, pgx.ErrNoRows) {
			return gen.UpdateTemplateById403JSONResponse{
				Error: "forbidden",
			}, nil
		}
		if msg := dbErrorMessage(err); msg != "" {
			return badRequest(msg), nil
		}
		log.Printf("500 at UpdateTemplateById: %v", err)
		return nil, err
	}

	return gen.UpdateTemplateById200JSONResponse(toTemplateResponse(template, activities)), nil
}

func (s *Server) DeleteTemplateById(ctx context.Context, r gen.DeleteTemplateByIdRequestObject) (gen.DeleteTemplateByIdResponseObject, error) {
	if utf8.RuneCountInString(r.Id) != 36 {
		return gen.DeleteTemplateById400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{
				Error: "id must be a valid template id",
			},
		}, nil
	}

	deleted, err := s.store.Queries.DeleteTemplateByID(ctx, db.DeleteTemplateByIDParams{
		ID:     r.Id,
		UserID: AuthenticateUserID(ctx),
	})
	if err != nil {
		log.Printf("500 at DeleteTemplateById: %v", err)
		return nil, err
	}
	// Either it doesn't exist or it belongs to another user
	if deleted == 0 {
		return gen.DeleteTemplateById403JSONResponse{
			Error: "forbidden",
		}, nil
	}

	return gen.DeleteTemplateById204Response{}, nil
}

func (s *Server) ListTemplates(ctx context.Context, r gen.ListTemplatesRequestObject) (gen.ListTemplatesResponseObject, error) {
	userID := AuthenticateUserID(ctx)

	templates, err := s.store.QueryTemplates(ctx, userID)
	if err != nil {
		log.Printf("500 at ListTemplates: %v", err)
		return nil, err
	}

	if len(templates) == 0 {
		return gen.ListTemplates204Response{}, nil
	}

	responses := make([]gen.TemplateResponse, len(templates))

	if r.Params.Full == nil || !*r.Params.Full {
		for i, t := range templates {
			responses[i] = gen.TemplateResponse{
				Id:      &t.ID,
				Name:    &t.Name,
				ClientS: clientSFromDB(t.ClientS),
			}
		}
		return gen.ListTemplates200JSONResponse(responses), nil
	}

	activities, err := s.store.QueryTemplateActivitiesByUser(ctx, userID)
	if err != nil {
		log.Printf("500 at ListTemplates: %v", err)
		return nil, err
	}
	activitiesByTemplate := make(map[string][]db.TemplateActivity, len(templates))
	for _, a := range activities {
		activitiesByTemplate[a.TemplateID] = append(activitiesByTemplate[a.TemplateID], a)
	}
	for i, t := range templates {
		responses[i] = toTemplateResponse(t, activitiesByTemplate[t.ID])
	}

	return gen.ListTemplates200JSONResponse(responses), nil
}

func (s *Server) GetTemplateById(ctx context.Context, r gen.GetTemplateByIdRequestObject) (gen.GetTemplateByIdResponseObject, error) {
	if utf8.RuneCountInString(r.Id) != 36 {
		return gen.GetTemplateById400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{
				Error: "id must be a valid template id",
			},
		}, nil
	}

	owned, template, err := s.queryOwnedTemplate(ctx, r.Id)
	if err != nil {
		log.Printf("500 at GetTemplateById: %v", err)
		return nil, err
	}
	if !owned {
		return gen.GetTemplateById403JSONResponse{
			Error: "forbidden",
		}, nil
	}

	activities, err := s.store.QueryTemplateActivities(ctx, template.ID)
	if err != nil {
		log.Printf("500 at GetTemplateById: %v", err)
		return nil, err
	}

	return gen.GetTemplateById200JSONResponse(toTemplateResponse(template, activities)), nil
}

func (s *Server) GetNextWorkout(ctx context.Context, r gen.GetNextWorkoutRequestObject) (gen.GetNextWorkoutResponseObject, error) {
	if utf8.RuneCountInString(r.Id) != 36 {
		return gen.GetNextWorkout400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{
				Error: "id must be a valid template id",
			},
		}, nil
	}

	owned, template, err := s.queryOwnedTemplate(ctx, r.Id)
	if err != nil {
		log.Printf("500 at GetNextWorkout: %v", err)
		return nil, err
	}
	if !owned {
		return gen.GetNextWorkout403JSONResponse{
			Error: "forbidden",
		}, nil
	}

	activities, err := s.store.QueryTemplateActivities(ctx, template.ID)
	if err != nil {
		log.Printf("500 at GetNextWorkout: %v", err)
		return nil, err
	}

	sets, err := s.store.QueryPerformedSets(ctx, template.ID)
	if err != nil {
		log.Printf("500 at GetNextWorkout: %v", err)
		return nil, err
	}
	history := groupPerformedSets(sets)

	counter := persistence.SetCounter{}
	activitiesOut := make([]gen.NextWorkoutActivity, len(activities))
	for i, a := range activities {
		weight := persistence.FromPgNumericPtr(a.Weight)
		reps := persistence.FromPgInt4Ptr(a.Reps)
		if a.ActivityType == "exercise" {
			weight, reps = nextTargets(a, history[counter.Next(a.ExerciseID.String)])
		}
		activitiesOut[i] = gen.NextWorkoutActivity{
			ExerciseId:      persistence.FromPgTextPtr(a.ExerciseID),
			ActivityType:    a.ActivityType,
			Reps:            FromInt32Ptr(reps),
			Weight:          weight,
			DurationSeconds: FromInt32Ptr(persistence.FromPgInt4Ptr(a.DurationSeconds)),
			ClientS:         clientSFromDB(a.ClientS),
		}
	}

	return gen.GetNextWorkout200JSONResponse{
		TemplateId: template.ID,
		Activities: activitiesOut,
	}, nil
}

// queryOwnedTemplate reports false if the template doesn't exist or belongs to another user.
func (s *Server) queryOwnedTemplate(ctx context.Context, id string) (bool, db.Template, error) {
	template, err := s.store.QueryTemplate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, db.Template{}, nil
	}
	if err != nil {
		return false, db.Template{}, err
	}
	if template.UserID != AuthenticateUserID(ctx) {
		return false, db.Template{}, nil
	}
	return true, template, nil
}

func toTemplateResponse(t db.Template, activities []db.TemplateActivity) gen.TemplateResponse {
	activitiesOut := make([]gen.TemplateActivityResponse, len(activities))
	for i, a := range activities {
		activitiesOut[i] = gen.TemplateActivityResponse{
			Id:              &a.ID,
			ExerciseId:      persistence.FromPgTextPtr(a.ExerciseID),
			ActivityType:    &a.ActivityType,
			Reps:            FromInt32Ptr(persistence.FromPgInt4Ptr(a.Reps)),
			Weight:          persistence.FromPgNumericPtr(a.Weight),
			DurationSeconds: FromInt32Ptr(persistence.FromPgInt4Ptr(a.DurationSeconds)),
			SortOrder:       FromInt32(a.SortOrder),
			ClientS:         clientSFromDB(a.ClientS),
		}
		if a.EverySessions.Valid {
			activitiesOut[i].Progression = &gen.Progression{
				EverySessions:   int(a.EverySessions.Int32),
				WeightIncrement: persistence.FromPgNumericPtr(a.WeightIncrement),
				RepsIncrement:   FromInt32Ptr(persistence.FromPgInt4Ptr(a.RepsIncrement)),
				MaxReps:         FromInt32Ptr(persistence.FromPgInt4Ptr(a.MaxReps)),
			}
		}
	}

	return gen.TemplateResponse{
		Id:         &t.ID,
		UserId:     &t.UserID,
		Name:       &t.Name,
		UserNotes:  persistence.FromPgTextPtr(t.UserNotes),
		CreatedAt:  &t.CreatedAt.Time,
		Activities: &activitiesOut,
		ClientS:    clientSFromDB(t.ClientS),
	}
}
