CREATE TABLE templates (
    id              TEXT PRIMARY KEY DEFAULT generate_prefixed_id('tpl'),
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    user_notes      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    client_s        JSONB
);

CREATE INDEX idx_templates_user_id ON templates(user_id);

-- Planned activities. Unlike activities these have no timestamps, and every target is optional.
CREATE TABLE template_activities (
    id               TEXT PRIMARY KEY DEFAULT generate_prefixed_id('tac'),
    template_id      TEXT NOT NULL REFERENCES templates(id) ON DELETE CASCADE,
    exercise_id      TEXT REFERENCES exercises(id),
    activity_type    TEXT NOT NULL,
    reps             INTEGER,
    weight           NUMERIC(6,2), -- kg, exact decimals
    duration_seconds INTEGER,
    every_sessions   INTEGER,      -- progression: how many sessions between increases, NULL if there's no progression
    weight_increment NUMERIC(6,2), -- kg
    reps_increment   INTEGER,
    max_reps         INTEGER,      -- with both increments, weight goes up and reps start over once this is reached
    targets_set_at   TIMESTAMPTZ NOT NULL DEFAULT now(), -- sessions logged before this don't count for the progression
    sort_order       INTEGER NOT NULL,
    client_s         JSONB,

    CONSTRAINT valid_template_activity_type CHECK (activity_type IN ('exercise', 'rest', 'other')),
    CONSTRAINT template_exercise_has_id CHECK (activity_type <> 'exercise' OR exercise_id IS NOT NULL),
    CONSTRAINT template_rest_has_no_exercise_data CHECK (
        activity_type <> 'rest' OR (exercise_id IS NULL AND reps IS NULL AND weight IS NULL)
    ),
    CONSTRAINT valid_template_activity_duration CHECK (duration_seconds >= 0),
    CONSTRAINT valid_template_progression CHECK (
        (every_sessions IS NULL AND weight_increment IS NULL AND reps_increment IS NULL AND max_reps IS NULL) OR
        (activity_type = 'exercise' AND every_sessions IS NOT NULL
            AND (weight_increment IS NOT NULL OR reps_increment IS NOT NULL))
    ),
    CONSTRAINT valid_template_progression_values CHECK (
        every_sessions > 0 AND weight_increment > 0 AND reps_increment > 0 AND max_reps > 0
    ),
    CONSTRAINT valid_template_max_reps CHECK (max_reps IS NULL OR reps_increment IS NOT NULL),
    CONSTRAINT valid_template_double_progression CHECK (
        weight_increment IS NULL OR reps_increment IS NULL OR
        (reps IS NOT NULL AND max_reps IS NOT NULL AND max_reps > reps)
    ),
    CONSTRAINT unique_template_sort_order UNIQUE (template_id, sort_order)
);

CREATE INDEX idx_template_activities_exercise_id ON template_activities(exercise_id);

-- NULL template_id means a free workout
ALTER TABLE sessions ADD COLUMN template_id TEXT REFERENCES templates(id) ON DELETE SET NULL;
CREATE INDEX idx_sessions_template_id ON sessions(template_id);

-- Keep the old session_type values in client_s (an existing client_s.session_type wins)
UPDATE sessions
SET client_s = jsonb_build_object('session_type', session_type) || COALESCE(client_s, '{}'::jsonb);

ALTER TABLE sessions DROP COLUMN session_type;
