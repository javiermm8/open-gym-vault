ALTER TABLE sessions ADD COLUMN session_type TEXT;
UPDATE sessions SET session_type = COALESCE(client_s->>'session_type', 'unknown');
ALTER TABLE sessions ALTER COLUMN session_type SET NOT NULL;

ALTER TABLE sessions DROP COLUMN template_id;
DROP TABLE IF EXISTS template_activities;
DROP TABLE IF EXISTS templates;
