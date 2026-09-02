export interface Column {
	name: string;
	type: string;
}

export interface Admin {
	id: number;
	email: string;
}

export interface CollectionRule {
	operation: CollectionOperation;
	rule: CollectionRuleKind;
	owner_column?: string;
}

export type Row = Record<string, unknown>;
export type CollectionOperation = 'create' | 'read' | 'update' | 'delete';
export type CollectionRuleKind = 'public' | 'authenticated' | 'owner';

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
export const COLLECTION_OPERATIONS: CollectionOperation[] = ['create', 'read', 'update', 'delete'];
export const COLLECTION_RULE_KINDS: CollectionRuleKind[] = ['public', 'authenticated', 'owner'];
