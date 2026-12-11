CREATE TABLE IF NOT EXISTS auth_refresh_tokens (
 token_hash TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES auth_sessions(id) ON DELETE CASCADE,
 expires_at TIMESTAMPTZ NOT NULL,
 used_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS auth_refresh_session_idx ON auth_refresh_tokens(session_id);
CREATE TABLE IF NOT EXISTS signing_key_state(id SMALLINT PRIMARY KEY CHECK(id=1), fingerprint TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS project_settings(id SMALLINT PRIMARY KEY CHECK(id=1), value JSONB NOT NULL DEFAULT '{}');
INSERT INTO project_settings(id) VALUES(1) ON CONFLICT DO NOTHING;
