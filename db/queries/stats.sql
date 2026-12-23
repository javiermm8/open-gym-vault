-- In every stat a set is an activity of type exercise with at least one rep, so failed attempts don't count.

-- name: ListSessionStats :many
-- Totals of each session, oldest first.
SELECT
    s.id,
    s.start_time,
    ROUND(EXTRACT(EPOCH FROM s.total_time))::bigint AS total_seconds,
    s.overall_perceived_effort,
    COALESCE(SUM(a.weight * a.reps), 0)::float8 AS volume,
    COUNT(a.id)::bigint AS sets,
    COALESCE(SUM(a.reps), 0)::bigint AS reps
FROM sessions s
LEFT JOIN activities a ON a.session_id = s.id AND a.activity_type = 'exercise' AND a.reps > 0
WHERE s.user_id = @user_id
  AND (sqlc.narg('from_time')::timestamptz IS NULL OR s.start_time >= sqlc.narg('from_time'))
  AND (sqlc.narg('to_time')::timestamptz IS NULL OR s.start_time < sqlc.narg('to_time'))
  AND (sqlc.narg('template_id')::text IS NULL OR s.template_id = sqlc.narg('template_id'))
GROUP BY s.id
ORDER BY s.start_time, s.id;

-- name: ListSets :many
-- Every set the user has done, oldest first inside each exercise. exercise_id is optional.
SELECT
    e.id AS exercise_id,
    e.name AS exercise_name,
    s.id AS session_id,
    s.start_time,
    a.weight::float8 AS weight,
    a.reps::integer AS reps
FROM activities a
JOIN sessions s ON s.id = a.session_id
JOIN exercises e ON e.id = a.exercise_id
WHERE a.user_id_in_act = @user_id
  AND a.activity_type = 'exercise' AND a.reps > 0
  AND (sqlc.narg('exercise_id')::text IS NULL OR a.exercise_id = sqlc.narg('exercise_id'))
  AND (sqlc.narg('from_time')::timestamptz IS NULL OR s.start_time >= sqlc.narg('from_time'))
  AND (sqlc.narg('to_time')::timestamptz IS NULL OR s.start_time < sqlc.narg('to_time'))
ORDER BY e.name, e.id, s.start_time, s.id, a.sort_order;

-- name: ListExerciseStats :many
-- Totals of each exercise, most trained first. A set's rest is the rest activity right after it.
WITH acts AS (
    SELECT
        a.exercise_id, a.session_id, a.activity_type, a.reps, a.weight, a.perceived_effort, s.start_time,
        LEAD(a.activity_type) OVER w AS next_type,
        LEAD(EXTRACT(EPOCH FROM a.total_time)) OVER w AS next_seconds
    FROM activities a
    JOIN sessions s ON s.id = a.session_id
    WHERE a.user_id_in_act = @user_id
      AND (sqlc.narg('from_time')::timestamptz IS NULL OR s.start_time >= sqlc.narg('from_time'))
      AND (sqlc.narg('to_time')::timestamptz IS NULL OR s.start_time < sqlc.narg('to_time'))
    WINDOW w AS (PARTITION BY a.session_id ORDER BY a.sort_order)
)
SELECT
    e.id AS exercise_id,
    e.name AS exercise_name,
    COUNT(DISTINCT acts.session_id)::bigint AS sessions,
    COUNT(*)::bigint AS sets,
    SUM(acts.reps)::bigint AS reps,
    SUM(acts.weight * acts.reps)::float8 AS volume,
    MAX(acts.start_time)::timestamptz AS last_performed,
    COUNT(acts.perceived_effort)::bigint AS effort_count,
    COALESCE(SUM(acts.perceived_effort), 0)::float8 AS effort_sum,
    (COUNT(*) FILTER (WHERE acts.next_type = 'rest'))::bigint AS rest_count,
    COALESCE(SUM(acts.next_seconds) FILTER (WHERE acts.next_type = 'rest'), 0)::float8 AS rest_seconds
FROM acts
JOIN exercises e ON e.id = acts.exercise_id
WHERE acts.activity_type = 'exercise' AND acts.reps > 0
GROUP BY e.id
ORDER BY sets DESC, volume DESC, e.id;
