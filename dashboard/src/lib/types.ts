export interface Column {
	name: string;
	type: string;
	required?: boolean;
	unique?: boolean;
	default?: string;
	file?: { protected: boolean; max_bytes: number; mime_types: string[] };
}

export interface DatabaseIndex {
	name: string;
	columns: string[];
	unique: boolean;
	primary: boolean;
	constraint: boolean;
	definition?: string;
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

export interface AuthSettings {
	enabled: boolean;
	require_email_verification: boolean;
	allow_registration: boolean;
	allow_login: boolean;
	session_ttl_seconds: number;
	updated_at: string;
}

export interface AuthUser {
	id: string;
	email: string;
	status: 'active' | 'disabled';
	email_verified: boolean;
	metadata: Record<string, unknown>;
	created_at: string;
	updated_at: string;
	last_sign_in_at?: string;
}

export interface AuthSession {
	id: string;
	user_id: string;
	user_email?: string;
	created_at: string;
	expires_at: string;
	revoked_at?: string;
}

export interface AuthOverview {
	settings: AuthSettings;
	total_users: number;
	active_users: number;
	disabled_users: number;
	active_sessions: number;
	recent_users: AuthUser[];
}

export type Row = Record<string, unknown>;
export type CollectionOperation = 'create' | 'read' | 'update' | 'delete';
export type CollectionRuleKind = 'public' | 'authenticated' | 'owner' | 'admin';

// The fixed column types the backend accepts as-is (internal/db.go's
// allowedTypes), plus VARCHAR/NUMERIC which take a size/precision argument.
export const FIXED_COLUMN_TYPES = [
	'FILE',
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
export const COLLECTION_RULE_KINDS: CollectionRuleKind[] = [
	'public',
	'authenticated',
	'owner',
	'admin'
];

export interface FieldPermission {
	column: string;
	read: string;
	write: string;
	owner_column?: string;
}
export interface DatabaseConstraint {
	name: string;
	kind: string;
	columns?: string[];
	reference_table?: string;
	reference_columns?: string[];
	on_delete?: string;
	on_update?: string;
	check?: { column: string; operator: string; value?: unknown };
	definition?: string;
}

export interface ProjectSettings {
	name: string;
	maintenance_mode: boolean;
	extensions: Record<string, { enabled: boolean; config: unknown }>;
}
export interface ManagedFile {
	id: string;
	collection: string;
	column: string;
	record_id: number;
	filename: string;
	mime_type: string;
	size: number;
	created_at: string;
}
export interface FilePage {
	items: ManagedFile[];
	page: number;
	perPage: number;
	totalItems: number;
	totalBytes: number;
}
