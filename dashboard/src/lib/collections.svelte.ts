import { api } from './api';

class CollectionsState {
	tables: string[] = $state([]);
	loaded: boolean = $state(false);
	loading: boolean = $state(false);

	async refresh() {
		this.loading = true;
		try {
			this.tables = await api.getTables();
			this.loaded = true;
		} finally {
			this.loading = false;
		}
	}
}

export const collections = new CollectionsState();
