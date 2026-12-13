CREATE TABLE auth_magic_pending (
 token_hash TEXT PRIMARY KEY,
 email TEXT NOT NULL UNIQUE,
 redirect_to TEXT NOT NULL,
 expires_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX auth_magic_pending_expiry_idx ON auth_magic_pending(expires_at);
