CREATE FUNCTION cyan_notify_record() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM pg_notify('cyan_records',NEW.table_name||':'||NEW.id::text);
 RETURN NEW;
END $$;
CREATE TRIGGER cyan_notify_record AFTER INSERT ON cyan_audit FOR EACH ROW EXECUTE FUNCTION cyan_notify_record();
