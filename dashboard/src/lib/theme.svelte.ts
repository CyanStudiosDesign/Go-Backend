type Theme = 'light' | 'dark';
let current = $state<Theme>('light');
const key = 'cyan-theme';
function systemTheme(): Theme {
	return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}
function apply(theme: Theme) {
	current = theme;
	document.documentElement.dataset.theme = theme;
}
function saved(): Theme | null {
	try {
		const value = localStorage.getItem(key);
		return value === 'light' || value === 'dark' ? value : null;
	} catch {
		return null;
	}
}
export const appearance = {
	get current() {
		return current;
	},
	init() {
		const media = window.matchMedia('(prefers-color-scheme: dark)');
		apply(saved() ?? systemTheme());
		const sync = () => {
			if (!saved()) apply(systemTheme());
		};
		const storage = (event: StorageEvent) => {
			if (event.key === key || event.key === null) apply(saved() ?? systemTheme());
		};
		media.addEventListener('change', sync);
		window.addEventListener('storage', storage);
		return () => {
			media.removeEventListener('change', sync);
			window.removeEventListener('storage', storage);
		};
	},
	toggle() {
		const next = current === 'dark' ? 'light' : 'dark';
		apply(next);
		try {
			localStorage.setItem(key, next);
		} catch {}
	}
};
