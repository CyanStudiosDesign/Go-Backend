import { api } from './api';
import type { Admin } from './types';

class AuthState {
	admin: Admin | null = $state(null);
	checked: boolean = $state(false);

	async check() {
		try {
			this.admin = await api.me();
		} catch {
			this.admin = null;
		} finally {
			this.checked = true;
		}
	}

	async login(email: string, password: string) {
		await api.login(email, password);
		await this.check();
	}

	async logout() {
		await api.logout();
		this.admin = null;
	}
}

export const auth = new AuthState();
