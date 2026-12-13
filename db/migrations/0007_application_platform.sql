CREATE TABLE cyan_roles (
 id TEXT PRIMARY KEY CHECK(id ~ '^[a-z][a-z0-9_]{0,47}$'), name TEXT NOT NULL
);
CREATE TABLE cyan_memberships (
 user_id UUID NOT NULL REFERENCES auth_users(id) ON DELETE CASCADE,
 role_id TEXT NOT NULL REFERENCES cyan_roles(id) ON DELETE CASCADE,
 scope TEXT NOT NULL DEFAULT '', PRIMARY KEY(user_id,role_id,scope)
);
CREATE INDEX cyan_memberships_scope_idx ON cyan_memberships(scope,role_id,user_id);
CREATE TABLE cyan_policies (
 table_name TEXT NOT NULL, role_id TEXT NOT NULL,
 operation TEXT NOT NULL CHECK(operation IN ('create','read','update','delete')),
 mode TEXT NOT NULL CHECK(mode IN ('none','all','owner','member')),
 column_name TEXT NOT NULL DEFAULT '', PRIMARY KEY(table_name,role_id,operation)
);
CREATE TABLE cyan_validations (
 table_name TEXT NOT NULL, column_name TEXT NOT NULL, rules JSONB NOT NULL,
 PRIMARY KEY(table_name,column_name)
);
CREATE TABLE cyan_audit (
 id BIGSERIAL PRIMARY KEY, table_name TEXT NOT NULL, record_id BIGINT,
 operation TEXT NOT NULL, actor TEXT NOT NULL, before_data JSONB, after_data JSONB,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX cyan_audit_record_idx ON cyan_audit(table_name,record_id,id DESC);
CREATE TABLE cyan_integrations (
 id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL, enabled BOOLEAN NOT NULL DEFAULT FALSE,
 collection TEXT NOT NULL DEFAULT '', events TEXT[] NOT NULL DEFAULT ARRAY['create','update','delete'],
 kind TEXT NOT NULL CHECK(kind IN ('webhook','email','task')),
 config JSONB NOT NULL DEFAULT '{}', interval_seconds INTEGER NOT NULL DEFAULT 0
 CHECK(interval_seconds=0 OR interval_seconds BETWEEN 10 AND 31536000),
 next_run TIMESTAMPTZ
);
CREATE TABLE cyan_jobs (
 id BIGSERIAL PRIMARY KEY, integration_id BIGINT REFERENCES cyan_integrations(id) ON DELETE CASCADE,
 payload JSONB NOT NULL, status TEXT NOT NULL DEFAULT 'pending'
 CHECK(status IN ('pending','running','complete','failed')),
 attempts INTEGER NOT NULL DEFAULT 0, available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 locked_until TIMESTAMPTZ, last_error TEXT NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX cyan_jobs_pending_idx ON cyan_jobs(status,available_at);

-- Audit and the event outbox commit in the same transaction as record changes.
-- Sensitive field values are never copied into history or webhook payloads.
CREATE FUNCTION cyan_record_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE old_value JSONB; new_value JSONB; action TEXT; audit_id BIGINT; event JSONB; secret_columns TEXT[];
BEGIN
 SELECT COALESCE(array_agg(key),ARRAY[]::text[]) INTO secret_columns
 FROM jsonb_object_keys(COALESCE(to_jsonb(NEW),to_jsonb(OLD))) AS key
 WHERE key ~* '(password|secret|token|credential|api_key)';
 old_value := CASE WHEN TG_OP='INSERT' THEN NULL ELSE to_jsonb(OLD)-secret_columns END;
 new_value := CASE WHEN TG_OP='DELETE' THEN NULL ELSE to_jsonb(NEW)-secret_columns END;
 action := CASE TG_OP WHEN 'INSERT' THEN 'create' WHEN 'UPDATE' THEN 'update' ELSE 'delete' END;
 INSERT INTO cyan_audit(table_name,record_id,operation,actor,before_data,after_data)
 VALUES(TG_TABLE_NAME,(COALESCE(new_value,old_value)->>'id')::bigint,action,
 COALESCE(NULLIF(current_setting('cyan.actor',true),''),'database'),old_value,new_value)
 RETURNING id INTO audit_id;
 event := jsonb_build_object('id',audit_id,'collection',TG_TABLE_NAME,'operation',action,
 'before',old_value,'after',new_value,'created_at',now());
 INSERT INTO cyan_jobs(integration_id,payload)
 SELECT id,event FROM cyan_integrations WHERE enabled AND collection=TG_TABLE_NAME AND action=ANY(events);
 RETURN COALESCE(NEW,OLD);
END $$;
