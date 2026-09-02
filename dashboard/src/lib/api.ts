import type { Admin, Column, Row, CollectionRule } from './types';

const API_BASE = import.meta.env.VITE_API_BASE ?? 'http://localhost:8080';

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
			...(options.body ? { 'Content-Type': 'application/json' } : {}),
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
	getColumns: (table: string) =>
		request<Column[]>(`/tables/${encodeURIComponent(table)}/columns`),
	addColumns: (table: string, columns: Column[]) =>
		request(`/tables/${encodeURIComponent(table)}/columns`, {
			method: 'POST',
			body: JSON.stringify({ columns })
		}),
	updateColumn: (table: string, oldName: string, updated: { name?: string; type?: string }) =>
		request(
			`/tables/${encodeURIComponent(table)}/columns/${encodeURIComponent(oldName)}`,
			{ method: 'PATCH', body: JSON.stringify(updated) }
		),

	// --- rows ---
	getRows: (collection: string) => request<Row[]>(`/api/${encodeURIComponent(collection)}`),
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
