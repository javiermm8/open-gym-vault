package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/javiermm8/open-gym-vault/internal/api/gen"
	"github.com/javiermm8/open-gym-vault/internal/persistence"
)

const cookieName = "opengymvault_token"

var publicOperations = map[string]bool{
	"LoginUser":        true,
	"RegisterUser":     true,
	"LogoutUser":       true,
	"ServeOpenAPISpec": true,
	"ServeOpenAPIDocs": true,
}

type ctxKeyUserID struct{}
type ctxKeyToken struct{}

// extractToken also reports whether the token came from the cookie.
func extractToken(r *http.Request) (token string, fromCookie, ok bool) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		if token := strings.TrimPrefix(h, "Bearer "); len(token) == 43 {
			return token, false, true
		}
	}
	if cookie, err := r.Cookie(cookieName); err == nil && len(cookie.Value) == 43 {
		return cookie.Value, true, true
	}
	return "", false, false
}

func setAuthCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		Path:     "/",
	})
}

func clearAuthCookie(w http.ResponseWriter) {
	w.Header().Del("Set-Cookie") // Authenticate may have just renewed it
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		Path:     "/",
	})
}

func (s *Server) Authenticate(f gen.StrictHandlerFunc, operationID string) gen.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		token, fromCookie, ok := extractToken(r)
		if ok {
			ctx = context.WithValue(ctx, ctxKeyToken{}, token)
		}
		if publicOperations[operationID] {
			return f(ctx, w, r, request)
		}

		if !ok {
			writeErrorMessage(w, http.StatusUnauthorized, "authentication required")
			return nil, nil
		}

		userID, expiresAt, err := s.store.ExtendTokenExpiry(ctx, token)
		if err != nil {
			if errors.Is(err, persistence.ErrTokenInvalidOrExpired) {
				writeErrorMessage(w, http.StatusUnauthorized, "invalid or expired token")
				return nil, nil
			}
			log.Printf("500 at ExtendTokenExpiry: %v", err)
			return nil, err
		}

		if fromCookie {
			setAuthCookie(w, token, expiresAt)
		}

		return f(context.WithValue(ctx, ctxKeyUserID{}, userID), w, r, request)
	}
}

func AuthenticateUserID(ctx context.Context) string {
	id, ok := ctx.Value(ctxKeyUserID{}).(string)
	if !ok {
		panic("AuthenticateUserID called on a request not wrapped with Authenticate")
	}
	return id
}

func TokenFromContext(ctx context.Context) (string, bool) {
	token, ok := ctx.Value(ctxKeyToken{}).(string)
	return token, ok
}
