-- Bind history to a physical collection identity so renaming works and dropping
-- then recreating a table cannot restore an unrelated table's old records.
ALTER TABLE cyan_audit ADD COLUMN relation_oid OID;
CREATE FUNCTION cyan_audit_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 NEW.relation_oid := to_regclass('public.'||quote_ident(NEW.table_name));
 RETURN NEW;
END $$;
CREATE TRIGGER cyan_audit_identity BEFORE INSERT ON cyan_audit
 FOR EACH ROW EXECUTE FUNCTION cyan_audit_identity();
