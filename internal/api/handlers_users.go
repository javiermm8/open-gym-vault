package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/javiermm8/open-gym-vault/internal/api/gen"
	"github.com/javiermm8/open-gym-vault/internal/db"
	"github.com/javiermm8/open-gym-vault/internal/persistence"
)

func (s *Server) GetCurrentUser(ctx context.Context, r gen.GetCurrentUserRequestObject) (gen.GetCurrentUserResponseObject, error) {
	user, err := s.store.QueryUser(ctx, AuthenticateUserID(ctx))
	if err != nil {
		log.Printf("500 at GetCurrentUser: %v", err)
		return nil, err
	}

	return gen.GetCurrentUser200JSONResponse(toUserResponse(user)), nil
}

// UpdateCurrentUser only changes the fields that were sent. null clears the optional ones.
func (s *Server) UpdateCurrentUser(ctx context.Context, r gen.UpdateCurrentUserRequestObject) (gen.UpdateCurrentUserResponseObject, error) {
	badRequest := func(msg string) gen.UpdateCurrentUser400JSONResponse {
		return gen.UpdateCurrentUser400JSONResponse{
			BadRequestJSONResponse: gen.BadRequestJSONResponse{Error: msg},
		}
	}

	if msg := validateProfile(r.Body.Username, r.Body.DisplayName, r.Body.Bio.Value, r.Body.Sex.Value); msg != "" {
		return badRequest(msg), nil
	}

	user, err := s.store.QueryUser(ctx, AuthenticateUserID(ctx))
	if err != nil {
		log.Printf("500 at UpdateCurrentUser: %v", err)
		return nil, err
	}

	updated := persistence.UpdatedUser{
		Username:    user.Username,
		DisplayName: user.DisplayName,
		Bio:         persistence.FromPgTextPtr(user.Bio),
		Sex:         persistence.FromPgTextPtr(user.Sex),
	}
	if user.ClientS != nil {
		raw := json.RawMessage(user.ClientS)
		updated.ClientS = &raw
	}
	if user.Birthday.Valid {
		updated.Birthday = &user.Birthday.Time
	}

	if r.Body.Username != nil {
		updated.Username = *r.Body.Username
	}
	if r.Body.DisplayName != nil {
		updated.DisplayName = *r.Body.DisplayName
	}
	if r.Body.Bio.Set {
		updated.Bio = emptyToNil(r.Body.Bio.Value)
	}
	if r.Body.Sex.Set {
		updated.Sex = emptyToNil(r.Body.Sex.Value)
	}
	if r.Body.Birthday.Set {
		updated.Birthday = nil
		if r.Body.Birthday.Value != nil {
			updated.Birthday = &r.Body.Birthday.Value.Time
		}
	}
	if r.Body.ClientS.Set {
		updated.ClientS, err = clientS(r.Body.ClientS.Value)
		if err != nil {
			return badRequest("invalid client_s"), nil
		}
	}

	user, err = s.store.UpdateUser(ctx, AuthenticateUserID(ctx), updated)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return gen.UpdateCurrentUser409JSONResponse{
				Error: "username already in use",
			}, nil
		}
		log.Printf("500 at UpdateCurrentUser: %v", err)
		return nil, err
	}

	return gen.UpdateCurrentUser200JSONResponse(toUserResponse(user)), nil
}

func emptyToNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

func toUserResponse(user db.User) gen.UserResponse {
	return gen.UserResponse{
		Id:          &user.ID,
		Username:    &user.Username,
		DisplayName: &user.DisplayName,
		Bio:         persistence.FromPgTextPtr(user.Bio),
		Sex:         persistence.FromPgTextPtr(user.Sex),
		Birthday:    dateToPtr(user.Birthday),
		ClientS:     clientSFromDB(user.ClientS),
	}
}
