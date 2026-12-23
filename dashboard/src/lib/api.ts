import type {
	Admin,
	AuthOverview,
	AuthSession,
	AuthSettings,
	AuthUser,
	Column,
	CollectionRule,
	Row
} from './types';

// Production uses the Go server's origin. Vite proxies these paths in development.
const API_BASE = import.meta.env.VITE_API_BASE ?? '';

export class ApiError extends Error {
	status: number;

	constructor(status: number, message: string) {
		super(message);
		this.status = status;
	}
}

async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
	const response = await fetch(`${API_BASE}${path}`, {
		...options,
		credentials: 'include',
		headers: {
			...(options.body && !(options.body instanceof FormData)
				? { 'Content-Type': 'application/json' }
				: {}),
			...options.headers
		}
	});

	const isJSON = response.headers.get('Content-Type')?.includes('application/json');
	const body = isJSON ? await response.json() : undefined;

	if (!response.ok) {
		throw new ApiError(response.status, body?.error ?? `request failed (${response.status})`);
	}

	return body as T;
}

export const api = {
	primaryKey: (table: string) =>
		request<{ columns: string[] }>(`/tables/${encodeURIComponent(table)}/primary-key`),
	setPrimaryKey: (table: string, columns: string[]) =>
		request(`/tables/${encodeURIComponent(table)}/primary-key`, {
			method: 'PUT',
			body: JSON.stringify({ columns })
		}),
	buckets: () => request<import('./types').StorageBucket[]>('/admin/storage/buckets'),
	createBucket: (bucket: import('./types').StorageBucket) =>
		request('/admin/storage/buckets', { method: 'POST', body: JSON.stringify(bucket) }),
	setBucketPublic: (id: string, value: boolean) =>
		request(`/admin/storage/buckets/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify({ public: value })
		}),
	bucketObjects: (id: string, page = 1) =>
		request<import('./types').BucketObject[]>(
			`/api/storage/v1/buckets/${encodeURIComponent(id)}/objects?page=${page}`
		),
	uploadBucket: (id: string, file: File) => {
		const body = new FormData();
		body.set('file', file);
		return request(`/api/storage/v1/buckets/${encodeURIComponent(id)}/objects`, {
			method: 'POST',
			body
		});
	},
	deleteBucketObject: (id: string) =>
		request(`/api/storage/v1/objects/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	signBucketObject: (id: string) =>
		request<{ path: string }>(`/api/storage/v1/objects/${encodeURIComponent(id)}/sign`, {
			method: 'POST',
			body: JSON.stringify({ expires_in: 60 })
		}),
	bucketDownload: (id: string) => `${API_BASE}/api/storage/v1/objects/${encodeURIComponent(id)}`,

	sql: (sql: string, allow_write = false) =>
		request<{ columns: string[]; rows: Row[]; truncated: boolean; duration_ms: number }>(
			'/admin/sql',
			{ method: 'POST', body: JSON.stringify({ sql, allow_write }) }
		),
	createJunction: (data: {
		name: string;
		left: string;
		right: string;
		left_column: string;
		right_column: string;
	}) => request('/tables/junctions', { method: 'POST', body: JSON.stringify(data) }),
	expanded: (collection: string, id: number, expand: string) =>
		request<Row>(
			`/api/${encodeURIComponent(collection)}/${id}?expand=${encodeURIComponent(expand)}`
		),
	linkRows: (
		collection: string,
		id: number,
		relation: string,
		action: 'connect' | 'disconnect',
		ids: number[]
	) =>
		request(`/api/${encodeURIComponent(collection)}/${id}`, {
			method: 'PATCH',
			body: JSON.stringify({ $relations: { [relation]: { [action]: ids } } })
		}),
	importCSV: (collection: string, csv: string) =>
		request<{ imported: number }>(`/admin/collections/${encodeURIComponent(collection)}/csv`, {
			method: 'POST',
			headers: { 'Content-Type': 'text/csv' },
			body: csv
		}),
	importJSON: (collection: string, records: unknown[], mode: 'insert' | 'upsert' = 'insert', conflict: string[] = []) =>
		request<{ imported: number }>(`/admin/collections/${encodeURIComponent(collection)}/json`, {
			method: 'POST',
			body: JSON.stringify({ records, mode, conflict })
		}),
	csvURL: (collection: string, raw = false) =>
		`${API_BASE}/admin/collections/${encodeURIComponent(collection)}/csv${raw ? '?raw=true' : ''}`,
	jobHandlers: () => request<string[]>('/admin/job-handlers'),
	attachFile: (file: string, collection: string, record_id: number, column: string) =>
		request(`/admin/files/${encodeURIComponent(file)}/attach`, {
			method: 'POST',
			body: JSON.stringify({ collection, record_id, column })
		}),
	roles: () => request<import('./types').Role[]>('/admin/roles'),
	saveRole: (id: string, name: string) =>
		request('/admin/roles', { method: 'POST', body: JSON.stringify({ id, name }) }),
	deleteRole: (id: string) =>
		request(`/admin/roles/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	memberships: () => request<import('./types').Membership[]>('/admin/memberships'),
	saveMembership: (value: import('./types').Membership, remove = false) =>
		request('/admin/memberships', {
			method: remove ? 'DELETE' : 'POST',
			body: JSON.stringify(value)
		}),
	policies: (table: string) =>
		request<import('./types').RolePolicy[]>(`/tables/${encodeURIComponent(table)}/policies`),
	savePolicies: (table: string, values: import('./types').RolePolicy[]) =>
		request(`/tables/${encodeURIComponent(table)}/policies`, {
			method: 'PUT',
			body: JSON.stringify(values)
		}),
	relationships: (table: string) =>
		request<import('./types').Relationship[]>(`/tables/${encodeURIComponent(table)}/relationships`),
	validations: (table: string) =>
		request<Record<string, import('./types').ValidationRule>>(
			`/tables/${encodeURIComponent(table)}/validations`
		),
	saveValidation: (table: string, column: string, rules: import('./types').ValidationRule) =>
		request(`/tables/${encodeURIComponent(table)}/validations/${encodeURIComponent(column)}`, {
			method: 'PUT',
			body: JSON.stringify(rules)
		}),
	audit: (page = 1, collection = '') =>
		request<import('./types').AuditEntry[]>(
			`/admin/audit?${new URLSearchParams({ page: String(page), collection })}`
		),
	auditDetail: (id: number) =>
		request<{ entry: import('./types').AuditEntry; latest_id: number }>(`/admin/audit/${id}`),
	restoreAudit: (id: number, target: string, expected_latest_id: number) =>
		request(`/admin/audit/${id}/restore`, {
			method: 'POST',
			body: JSON.stringify({ target, expected_latest_id })
		}),
	integrations: () => request<import('./types').Integration[]>('/admin/integrations'),
	saveIntegration: (value: import('./types').Integration) =>
		request('/admin/integrations' + (value.id ? '/' + value.id : ''), {
			method: value.id ? 'PUT' : 'POST',
			body: JSON.stringify(value)
		}),
	deleteIntegration: (id: number) => request(`/admin/integrations/${id}`, { method: 'DELETE' }),
	runIntegration: (id: number) =>
		request(`/admin/integrations/${id}/run`, {
			method: 'POST',
			body: JSON.stringify({ operation: 'manual' })
		}),
	jobs: () => request<Record<string, unknown>[]>('/admin/jobs'),
	retryJob: (id: number) => request(`/admin/jobs/${id}/retry`, { method: 'POST' }),

	projectHealth: () => request<{ database: string; pool: Record<string, number> }>('/admin/health'),
	projectSettings: () =>
		request<{
			settings: import('./types').ProjectSettings;
			runtime: Record<string, unknown>;
			registered_extensions: string[];
		}>('/admin/settings'),
	saveProjectSettings: (settings: import('./types').ProjectSettings) =>
		request('/admin/settings', { method: 'PUT', body: JSON.stringify(settings) }),
	projectLogs: () => request<Record<string, unknown>[]>('/admin/logs'),
	schemaPlan: (schema: unknown) =>
		request<{ current_hash: string; changes: string[]; destructive: boolean; warnings: string[] }>(
			'/tables/schema/plan',
			{ method: 'POST', body: JSON.stringify(schema) }
		),
	schemaValidate: (schema: unknown) =>
		request<{ valid: boolean; current_hash: string; warnings: string[] }>('/tables/schema/validate', {
			method: 'POST',
			body: JSON.stringify(schema)
		}),
	schemaApply: (schema: unknown, currentHash: string, allowDestructive: boolean) =>
		request<{ changes: string[]; destructive: boolean; warnings: string[] }>('/tables/schema/apply-ai', {
			method: 'POST',
			body: JSON.stringify({ schema, current_hash: currentHash, allow_destructive: allowDestructive })
		}),
	managedFiles: (page = 1, q = '', collection = '') =>
		request<import('./types').FilePage>(
			`/admin/files?${new URLSearchParams({ page: String(page), q, collection })}`
		),
	deleteManagedFile: (id: string) =>
		request(`/admin/files/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	getFieldPermissions: (table: string) =>
		request<import('./types').FieldPermission[]>(`/tables/${encodeURIComponent(table)}/fields`),
	setFieldPermission: (table: string, column: string, policy: import('./types').FieldPermission) =>
		request(`/tables/${encodeURIComponent(table)}/fields/${encodeURIComponent(column)}`, {
			method: 'PUT',
			body: JSON.stringify(policy)
		}),
	getConstraints: (table: string) =>
		request<import('./types').DatabaseConstraint[]>(
			`/tables/${encodeURIComponent(table)}/constraints`
		),
	saveConstraint: (table: string, constraint: import('./types').DatabaseConstraint, old = '') =>
		request(
			`/tables/${encodeURIComponent(table)}/constraints${old ? '/' + encodeURIComponent(old) : ''}`,
			{ method: old ? 'PUT' : 'POST', body: JSON.stringify(constraint) }
		),
	deleteConstraint: (table: string, name: string) =>
		request(`/tables/${encodeURIComponent(table)}/constraints/${encodeURIComponent(name)}`, {
			method: 'DELETE'
		}),
	// --- auth ---
	login: (email: string, password: string) =>
		request<{ message: string }>('/auth/login', {
			method: 'POST',
			body: JSON.stringify({ email, password })
		}),
	logout: () => request<{ message: string }>('/auth/logout', { method: 'POST' }),
	me: () => request<Admin>('/auth/me'),

	// --- project-wide end-user authentication administration ---
	getAuthOverview: () => request<AuthOverview>('/auth/overview'),
	getAuthSettings: () => request<AuthSettings>('/auth/config'),
	updateAuthSettings: (settings: AuthSettings) =>
		request<AuthSettings>('/auth/config', {
			method: 'PUT',
			body: JSON.stringify(settings)
		}),
	getAuthUsers: (query = '', status = '') => {
		const params = new URLSearchParams();
		if (query) params.set('q', query);
		if (status) params.set('status', status);
		const suffix = params.size ? `?${params.toString()}` : '';
		return request<AuthUser[]>(`/auth/users${suffix}`);
	},
	getAuthUser: (id: string) => request<AuthUser>(`/auth/users/${encodeURIComponent(id)}`),
	setAuthUserStatus: (id: string, status: 'active' | 'disabled') =>
		request<AuthUser>(`/auth/users/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify({ status })
		}),
	deleteAuthUser: (id: string) =>
		request<{ message: string }>(`/auth/users/${encodeURIComponent(id)}`, {
			method: 'DELETE',
			body: JSON.stringify({ confirm: true })
		}),
	getAuthSessions: () => request<AuthSession[]>('/auth/sessions'),

	// Legacy collection-scoped authentication remains callable for existing
	// projects, but new configuration lives under the project Authentication area.
	getAuthStatus: (table: string) =>
		request<{ identity_column: string }>(`/tables/${encodeURIComponent(table)}/auth`),
	enableAuth: (table: string, identityColumn: string) =>
		request<{ message: string; identity_column: string }>(
			`/tables/${encodeURIComponent(table)}/auth`,
			{ method: 'POST', body: JSON.stringify({ identity_column: identityColumn }) }
		),

	getRules: (table: string) =>
		request<CollectionRule[]>(`/tables/${encodeURIComponent(table)}/rules`),
	setRule: (table: string, operation: string, rule: string, ownerColumn?: string) =>
		request<{ message: string }>(
			`/tables/${encodeURIComponent(table)}/rules/${encodeURIComponent(operation)}`,
			{ method: 'PUT', body: JSON.stringify({ rule, owner_column: ownerColumn ?? '' }) }
		),

	// --- tables ---
	getTables: () => request<string[]>('/tables'),
	createTable: (name: string, columns: Column[]) =>
		request('/tables', { method: 'POST', body: JSON.stringify({ name, columns }) }),
	deleteTable: (name: string) =>
		request(`/tables/${encodeURIComponent(name)}`, { method: 'DELETE' }),
	renameTable: (name: string, newName: string) =>
		request(`/tables/${encodeURIComponent(name)}`, {
			method: 'PATCH',
			body: JSON.stringify({ name: newName })
		}),
	deleteColumn: (table: string, column: string) =>
		request(`/tables/${encodeURIComponent(table)}/columns/${encodeURIComponent(column)}`, {
			method: 'DELETE'
		}),
	getIndexes: (table: string) =>
		request<import('./types').DatabaseIndex[]>(`/tables/${encodeURIComponent(table)}/indexes`),
	createIndex: (table: string, index: { name: string; columns: string[]; unique: boolean }) =>
		request(`/tables/${encodeURIComponent(table)}/indexes`, {
			method: 'POST',
			body: JSON.stringify(index)
		}),
	deleteIndex: (table: string, index: string) =>
		request(`/tables/${encodeURIComponent(table)}/indexes/${encodeURIComponent(index)}`, {
			method: 'DELETE'
		}),

	// --- columns ---
	getColumns: (table: string) => request<Column[]>(`/tables/${encodeURIComponent(table)}/columns`),
	addColumns: (table: string, columns: Column[]) =>
		request(`/tables/${encodeURIComponent(table)}/columns`, {
			method: 'POST',
			body: JSON.stringify({ columns })
		}),
	updateColumn: (
		table: string,
		oldName: string,
		updated: {
			name?: string;
			type?: string;
			required?: boolean;
			unique?: boolean;
			default?: string;
			drop_default?: boolean;
		}
	) =>
		request(`/tables/${encodeURIComponent(table)}/columns/${encodeURIComponent(oldName)}`, {
			method: 'PATCH',
			body: JSON.stringify(updated)
		}),

	// --- rows ---
	getRows: (collection: string, page = 1, q = '', sort = 'id', filter = '') => {
		const params = new URLSearchParams({
			envelope: 'true',
			page: String(page),
			perPage: '50',
			sort
		});
		if (q) params.set('q', q);
		if (filter) params.set('filter', filter);
		return request<{
			items: Row[];
			page: number;
			perPage: number;
			totalItems: number;
			totalPages: number;
		}>(`/api/${encodeURIComponent(collection)}?${params}`);
	},
	uploadFile: (collection: string, id: number, column: string, file: File) => {
		const body = new FormData();
		body.set('file', file);
		return request(
			`/api/${encodeURIComponent(collection)}/${id}/files/${encodeURIComponent(column)}`,
			{ method: 'POST', body }
		);
	},
	deleteFile: (collection: string, id: number, column: string) =>
		request(`/api/${encodeURIComponent(collection)}/${id}/files/${encodeURIComponent(column)}`, {
			method: 'DELETE'
		}),
	addRow: (collection: string, values: Row) =>
		request<{ id: number }>(`/api/${encodeURIComponent(collection)}`, {
			method: 'POST',
			body: JSON.stringify(values)
		}),
	updateRow: (collection: string, id: number, values: Row) =>
		request(`/api/${encodeURIComponent(collection)}/${id}`, {
			method: 'PATCH',
			body: JSON.stringify(values)
		}),
	deleteRow: (collection: string, id: number) =>
		request(`/api/${encodeURIComponent(collection)}/${id}`, { method: 'DELETE' })
};
