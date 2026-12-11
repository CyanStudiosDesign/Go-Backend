// internal/db.go's GetColumns reads information_schema.columns, which
// reports Postgres's own normalized type names (e.g. "character varying",
// "timestamp without time zone") — different strings than the ones
// CreateTable/AddColumns/UpdateColumn accept (e.g. "VARCHAR", "TIMESTAMP").
// This module bridges the two: picking a form widget from what we read, and
// mapping back to a canonical type keyword for what we write.

export type ColumnKind = 'text' | 'integer' | 'boolean' | 'date' | 'timestamp' | 'json' | 'file';

export function kindOf(dataType: string): ColumnKind {
	const t = dataType.toLowerCase();

	if (t === 'file') return 'file';
	if (t === 'boolean') return 'boolean';
	if (t === 'date') return 'date';
	if (t.startsWith('timestamp')) return 'timestamp';
	if (
		t.startsWith('numeric(') ||
		['integer', 'bigint', 'smallint', 'real', 'double precision', 'numeric'].includes(t)
	) {
		return 'integer';
	}
	if (t === 'jsonb' || t === 'json') return 'json';

	return 'text';
}

// Best-effort mapping back to a canonical type keyword. Sized types
// (VARCHAR(n), NUMERIC(p,s)) lose their size/precision here since
// information_schema.columns' plain data_type column doesn't carry it —
// re-enter the size if changing a sized column's type.
const CANONICAL: Record<string, string> = {
	text: 'TEXT',
	integer: 'INTEGER',
	bigint: 'BIGINT',
	boolean: 'BOOLEAN',
	date: 'DATE',
	'timestamp without time zone': 'TIMESTAMP',
	'timestamp with time zone': 'TIMESTAMPTZ',
	real: 'REAL',
	'double precision': 'DOUBLE PRECISION',
	jsonb: 'JSONB',
	uuid: 'UUID',
	'character varying': 'VARCHAR',
	numeric: 'NUMERIC'
};

export function canonicalType(dataType: string): string {
	return (
		CANONICAL[dataType.toLowerCase()] ??
		dataType.toUpperCase().replace('CHARACTER VARYING', 'VARCHAR').replace('CHARACTER(', 'CHAR(')
	);
}

export function toInputValue(kind: ColumnKind, value: unknown): string {
	if (value === null || value === undefined) return '';
	if (kind === 'boolean') return value === true ? 'true' : value === false ? 'false' : '';
	if (kind === 'date') return String(value).slice(0, 10);
	if (kind === 'timestamp') return String(value).slice(0, 16);
	if (kind === 'json') return typeof value === 'string' ? value : JSON.stringify(value, null, 2);

	return String(value);
}

// Throws on invalid JSON for kind "json" — callers should catch it.
export function fromInputValue(kind: ColumnKind, raw: string): unknown {
	if (raw === '' && kind !== 'text') throw new Error('Enter a value or choose NULL');
	if (kind === 'boolean') return raw === 'true';
	if (kind === 'json') return JSON.parse(raw);

	if (kind === 'integer') {
		const n = Number(raw);
		return Number.isFinite(n) ? n : raw;
	}

	return raw;
}
