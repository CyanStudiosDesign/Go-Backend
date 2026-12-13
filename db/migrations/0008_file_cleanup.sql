-- File bytes are reclaimed only after metadata deletion commits. This also
-- covers PostgreSQL cascading deletes, schema changes and interrupted cleanup.
CREATE TABLE cyan_file_gc (
 storage_key TEXT PRIMARY KEY,
 available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE FUNCTION cyan_retire_file() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO cyan_file_gc(storage_key) VALUES(OLD.storage_key) ON CONFLICT DO NOTHING;
 RETURN OLD;
END $$;
CREATE TRIGGER cyan_file_retirement AFTER DELETE ON file_objects
 FOR EACH ROW EXECUTE FUNCTION cyan_retire_file();
CREATE FUNCTION cyan_cleanup_record_files() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM file_objects WHERE table_name=TG_TABLE_NAME AND record_id=(to_jsonb(OLD)->>'id')::bigint;
 RETURN OLD;
END $$;
