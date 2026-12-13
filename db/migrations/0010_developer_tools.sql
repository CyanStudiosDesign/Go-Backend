ALTER TABLE auth_settings ADD COLUMN password_policy JSONB NOT NULL DEFAULT '{"min_length":8,"max_length":72}';
ALTER TABLE auth_settings ADD COLUMN redirect_urls TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE auth_settings ADD COLUMN allow_passwordless BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE auth_action_tokens DROP CONSTRAINT auth_action_tokens_purpose_check;
ALTER TABLE auth_action_tokens ADD CONSTRAINT auth_action_tokens_purpose_check CHECK(purpose IN ('reset','verify','magic'));
ALTER TABLE auth_action_tokens ADD COLUMN redirect_to TEXT NOT NULL DEFAULT '';
ALTER TABLE cyan_integrations ADD COLUMN cron_expression TEXT NOT NULL DEFAULT '';
ALTER TABLE cyan_integrations ADD COLUMN timezone TEXT NOT NULL DEFAULT 'UTC';
CREATE INDEX cyan_audit_record_identity_idx ON cyan_audit(relation_oid,record_id,id DESC);
