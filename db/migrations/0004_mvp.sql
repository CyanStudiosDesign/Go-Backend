ALTER TABLE auth_users ADD COLUMN IF NOT EXISTS email_verified BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE auth_settings ADD COLUMN IF NOT EXISTS require_email_verification BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS auth_action_tokens (
    token_hash TEXT PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES auth_users(id) ON DELETE CASCADE,
    purpose TEXT NOT NULL CHECK (purpose IN ('reset','verify')),
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS auth_action_tokens_user_idx ON auth_action_tokens(user_id,purpose);

CREATE TABLE IF NOT EXISTS file_fields (
    table_name TEXT NOT NULL,
    column_name TEXT NOT NULL,
    protected BOOLEAN NOT NULL DEFAULT TRUE,
    max_bytes BIGINT NOT NULL DEFAULT 5242880 CHECK (max_bytes BETWEEN 1 AND 52428800),
    mime_types TEXT[] NOT NULL DEFAULT ARRAY['image/png','image/jpeg','image/webp','application/pdf','text/plain','application/octet-stream'],
    PRIMARY KEY(table_name,column_name)
);
CREATE TABLE IF NOT EXISTS file_objects (
    id UUID PRIMARY KEY,
    table_name TEXT NOT NULL,
    column_name TEXT NOT NULL,
    record_id BIGINT NOT NULL,
    filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL,
    storage_key TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY(table_name,column_name) REFERENCES file_fields(table_name,column_name) ON DELETE CASCADE ON UPDATE CASCADE
);
CREATE INDEX IF NOT EXISTS file_objects_record_idx ON file_objects(table_name,record_id);
