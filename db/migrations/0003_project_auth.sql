-- Project-wide end-user authentication. These tables are independent from
-- ordinary user-created collections and from the dashboard admin accounts.

CREATE TABLE IF NOT EXISTS auth_settings (
    id                       SMALLINT PRIMARY KEY CHECK (id = 1),
    enabled                  BOOLEAN NOT NULL DEFAULT FALSE,
    allow_registration       BOOLEAN NOT NULL DEFAULT TRUE,
    allow_login              BOOLEAN NOT NULL DEFAULT TRUE,
    session_ttl_seconds      INTEGER NOT NULL DEFAULT 86400
        CHECK (session_ttl_seconds BETWEEN 300 AND 2592000),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO auth_settings (id)
VALUES (1)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS auth_users (
    id                       UUID PRIMARY KEY,
    email                    TEXT NOT NULL UNIQUE,
    password_hash            TEXT NOT NULL,
    status                   TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'disabled')),
    metadata                 JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_sign_in_at          TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS auth_users_created_at_idx
    ON auth_users (created_at DESC);
CREATE INDEX IF NOT EXISTS auth_users_status_idx
    ON auth_users (status);

CREATE TABLE IF NOT EXISTS auth_sessions (
    id                       TEXT PRIMARY KEY,
    user_id                  UUID NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
    expires_at               TIMESTAMPTZ NOT NULL,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at               TIMESTAMPTZ,
    metadata                 JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS auth_sessions_user_id_idx
    ON auth_sessions (user_id);
CREATE INDEX IF NOT EXISTS auth_sessions_expires_at_idx
    ON auth_sessions (expires_at);

-- Admin-only collection access is now an explicit rule alongside public,
-- authenticated-user, and owner access. Existing rules are preserved.
ALTER TABLE collection_rules
    DROP CONSTRAINT IF EXISTS collection_rules_rule_check;
ALTER TABLE collection_rules
    ADD CONSTRAINT collection_rules_rule_check
    CHECK (rule IN ('public', 'authenticated', 'owner', 'admin'));
