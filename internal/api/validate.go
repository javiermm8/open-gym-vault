package api

import (
	"fmt"
	"unicode/utf8"

	"github.com/javiermm8/open-gym-vault/internal/api/gen"
)

// The validate functions return a message describing what's wrong, or "" if everything is valid.

const (
	minPasswordLength    = 8
	maxPasswordBytes     = 72 // bcrypt can't hash more
	maxUsernameLength    = 30
	maxDisplayNameLength = 40
	maxBioLength         = 500
	maxSexLength         = 20
	maxWeight            = 10000 // kg, the database can't store this or more
)

func validatePassword(field, password string) string {
	if utf8.RuneCountInString(password) < minPasswordLength {
		return fmt.Sprintf("%s must be at least %d characters long", field, minPasswordLength)
	}
	if len(password) > maxPasswordBytes {
		return fmt.Sprintf("%s must be at most %d bytes long", field, maxPasswordBytes)
	}
	return ""
}

// validateProfile skips the fields that are nil.
func validateProfile(username, displayName, bio, sex *string) string {
	for _, f := range []struct {
		name     string
		value    *string
		max      int
		required bool
	}{
		{"username", username, maxUsernameLength, true},
		{"display_name", displayName, maxDisplayNameLength, true},
		{"bio", bio, maxBioLength, false},
		{"sex", sex, maxSexLength, false},
	} {
		if f.value == nil {
			continue
		}
		if f.required && *f.value == "" {
			return f.name + " must not be empty"
		}
		if utf8.RuneCountInString(*f.value) > f.max {
			return fmt.Sprintf("%s must be at most %d characters long", f.name, f.max)
		}
	}
	return ""
}

func validateWeight(weight *float32) string {
	if weight != nil && (*weight >= maxWeight || *weight <= -maxWeight) {
		return fmt.Sprintf("weight must be less than %d", maxWeight)
	}
	return ""
}

func validateEffort(field string, effort *int) string {
	if effort != nil && (*effort < 1 || *effort > 10) {
		return field + " must be between 1 and 10"
	}
	return ""
}

func validateSession(body gen.CreateSessionRequest) string {
	// They're the zero value when the client doesn't send them
	if body.StartTime.IsZero() || body.EndTime.IsZero() {
		return "start_time and end_time are required"
	}
	if body.EndTime.Before(body.StartTime) {
		return "end_time must not be before start_time"
	}
	if msg := validateEffort("overall_perceived_effort", body.OverallPerceivedEffort); msg != "" {
		return msg
	}
	for i, a := range body.Activities {
		if msg := validateActivity(a); msg != "" {
			return fmt.Sprintf("activity %d: %s", i, msg)
		}
	}
	return ""
}

func validateActivity(a gen.CreateActivityRequest) string {
	switch a.ActivityType {
	case "exercise":
		if a.ExerciseId == nil {
			return `exercise_id is required when activity_type is "exercise"`
		}
		if a.Reps == nil {
			return `reps is required when activity_type is "exercise"`
		}
		if a.Weight == nil {
			return `weight is required when activity_type is "exercise", use 0 if there isn't any`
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
		if a.PerceivedEffort != nil {
			return `perceived_effort must not be set when activity_type is "rest"`
		}
	case "other":
	default:
		return `activity_type must be "exercise", "rest" or "other"`
	}

	if a.StartTime.IsZero() || a.EndTime.IsZero() {
		return "start_time and end_time are required"
	}
	if a.EndTime.Before(a.StartTime) {
		return "end_time must not be before start_time"
	}
	if msg := validateWeight(a.Weight); msg != "" {
		return msg
	}
	return validateEffort("perceived_effort", a.PerceivedEffort)
}
