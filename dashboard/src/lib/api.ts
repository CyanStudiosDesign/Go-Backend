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

	// --- columns ---
	getColumns: (table: string) => request<Column[]>(`/tables/${encodeURIComponent(table)}/columns`),
	addColumns: (table: string, columns: Column[]) =>
		request(`/tables/${encodeURIComponent(table)}/columns`, {
			method: 'POST',
			body: JSON.stringify({ columns })
		}),
	updateColumn: (table: string, oldName: string, updated: { name?: string; type?: string }) =>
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
