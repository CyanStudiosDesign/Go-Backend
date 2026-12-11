CREATE TABLE IF NOT EXISTS managed_constraints (
 table_name TEXT NOT NULL, constraint_name TEXT NOT NULL, spec JSONB NOT NULL,
 PRIMARY KEY(table_name,constraint_name)
);
CREATE TABLE IF NOT EXISTS field_permissions (
 table_name TEXT NOT NULL, column_name TEXT NOT NULL,
 read_rule TEXT NOT NULL DEFAULT 'inherit' CHECK(read_rule IN ('inherit','public','authenticated','owner','admin')),
 write_rule TEXT NOT NULL DEFAULT 'inherit' CHECK(write_rule IN ('inherit','public','authenticated','owner','admin')),
 owner_column TEXT NOT NULL DEFAULT '', PRIMARY KEY(table_name,column_name)
);
