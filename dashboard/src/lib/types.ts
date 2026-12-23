export interface Column {
	reference?: { table: string; column: string; on_delete?: string };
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

export interface PasswordPolicy {
	min_length: number;
	max_length: number;
	require_uppercase: boolean;
	require_lowercase: boolean;
	require_digit: boolean;
	require_symbol: boolean;
}
export interface AuthSettings {
	password_policy: PasswordPolicy;
	redirect_urls: string[];
	allow_passwordless: boolean;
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
	'SMALLINT',
	'TEXT',
	'INTEGER',
	'BIGINT',
	'NUMERIC',
	'BOOLEAN',
	'DATE',
	'TIME',
	'TIMESTAMP',
	'TIMESTAMPTZ',
	'REAL',
	'DOUBLE PRECISION',
	'JSON',
	'JSONB',
	'BYTEA',
	'INET',
	'CIDR',
	'MACADDR',
	'MONEY',
	'UUID',
	'TEXT[]',
	'UUID[]',
	'INTEGER[]',
	'JSONB[]'
] as const;

export const SIZED_COLUMN_TYPES = ['VARCHAR', 'CHAR'] as const;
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

export interface Role {
	id: string;
	name: string;
}
export interface RolePolicy {
	condition?: Record<string, unknown>;
	role: string;
	operation: CollectionOperation;
	mode: 'none' | 'all' | 'owner' | 'member';
	column?: string;
}
export interface Membership {
	user_id: string;
	role_id: string;
	scope: string;
	email?: string;
}
export interface Relationship {
	columns?: string[];
	target_columns?: string[];
	through?: string;
	through_source?: string;
	through_target?: string;
	name: string;
	constraint: string;
	collection: string;
	column: string;
	target: string;
	target_column: string;
	many: boolean;
}
export interface ValidationRule {
	min?: number;
	max?: number;
	greater_than?: number;
	less_than?: number;
	min_length?: number;
	max_length?: number;
	pattern?: string;
	one_of?: unknown[];
}
export interface AuditEntry {
	id: number;
	table_name: string;
	record_id: number;
	operation: string;
	actor: string;
	before_data: Row | null;
	after_data: Row | null;
	created_at: string;
}
export interface Integration {
	cron_expression?: string;
	timezone?: string;
	id?: number;
	name: string;
	enabled: boolean;
	collection: string;
	events: string[];
	kind: 'webhook' | 'email' | 'task';
	config: {
		url?: string;
		secret_env?: string;
		to?: string;
		subject?: string;
		body?: string;
		task?: string;
	};
	interval_seconds: number;
	next_run: string | null;
}

export interface StorageBucket {
	id: string;
	public: boolean;
	provider: 'local' | 's3';
	max_bytes: number;
	mime_types: string[];
}
export interface BucketObject {
	id: string;
	bucket_id: string;
	owner_id: string;
	filename: string;
	mime_type: string;
	size_bytes: number;
	created_at: string;
}
