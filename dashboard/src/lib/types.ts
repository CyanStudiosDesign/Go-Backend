export interface Column {
	name: string;
	type: string;
}

export interface Admin {
	id: number;
	email: string;
}

export type Row = Record<string, unknown>;

// The fixed column types the backend accepts as-is (internal/db.go's
// allowedTypes), plus VARCHAR/NUMERIC which take a size/precision argument.
export const FIXED_COLUMN_TYPES = [
	'TEXT',
	'INTEGER',
	'BIGINT',
	'BOOLEAN',
	'DATE',
	'TIMESTAMP',
	'TIMESTAMPTZ',
	'REAL',
	'DOUBLE PRECISION',
	'JSONB',
	'UUID'
] as const;

export const SIZED_COLUMN_TYPES = ['VARCHAR', 'NUMERIC'] as const;
