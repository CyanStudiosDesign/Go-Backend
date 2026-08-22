CREATE TABLE IF NOT EXISTS auth_collections (
    table_name      TEXT PRIMARY KEY,
    identity_column TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS collection_sessions (
    jti         TEXT PRIMARY KEY,
    table_name  TEXT NOT NULL,
    row_id      INTEGER NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS collection_rules (
    table_name   TEXT NOT NULL,
    operation    TEXT NOT NULL CHECK (operation IN ('create','read','update','delete')),
    rule         TEXT NOT NULL CHECK (rule IN ('public','authenticated','owner')),
    owner_column TEXT,
    PRIMARY KEY (table_name, operation)
);
