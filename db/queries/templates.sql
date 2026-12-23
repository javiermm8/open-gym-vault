-- name: CreateTemplate :one
INSERT INTO templates (user_id, name, user_notes, client_s)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: UpdateTemplate :one
UPDATE templates
SET name = $3, user_notes = $4, client_s = $5, last_updated_at = now()
WHERE id = $1 AND user_id = $2
RETURNING *;

-- name: DeleteTemplateByID :execrows
DELETE FROM templates WHERE id = $1 AND user_id = $2;

-- name: DeleteTemplateActivities :exec
DELETE FROM template_activities WHERE template_id = $1;

-- name: CreateTemplateActivity :one
INSERT INTO template_activities (
    template_id, exercise_id, activity_type, reps, weight, duration_seconds,
    every_sessions, weight_increment, reps_increment, max_reps, targets_set_at, sort_order, client_s
)
VALUES (
    @template_id, @exercise_id, @activity_type, @reps, @weight, @duration_seconds,
    @every_sessions, @weight_increment, @reps_increment, @max_reps,
    COALESCE(sqlc.narg('targets_set_at')::timestamptz, now()), @sort_order, @client_s
)
RETURNING *;

-- name: ListPerformedSetsByTemplate :many
-- Every exercise set logged in sessions based on this template, newest session first.
SELECT a.session_id, a.exercise_id, a.weight, a.reps, s.created_at
FROM activities a
JOIN sessions s ON s.id = a.session_id
WHERE s.template_id = $1 AND a.activity_type = 'exercise'
ORDER BY s.start_time DESC, s.created_at DESC, s.id, a.sort_order;

-- name: ListTemplatesByUser :many
SELECT * FROM templates WHERE user_id = $1 ORDER BY name, id;

-- name: GetTemplateByID :one
SELECT * FROM templates WHERE id = $1;

-- name: ListTemplateActivities :many
SELECT * FROM template_activities WHERE template_id = $1 ORDER BY sort_order;

-- name: ListTemplateActivitiesByUser :many
SELECT ta.* FROM template_activities ta
JOIN templates t ON t.id = ta.template_id
WHERE t.user_id = $1
ORDER BY ta.template_id, ta.sort_order;
