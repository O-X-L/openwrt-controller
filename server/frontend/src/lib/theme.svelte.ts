// Applies the theme choice (see theme.ts) to <html class="dark">, remembers
// it in localStorage and, while "system" is chosen, follows OS changes live.
// app.html applies the saved choice before the first paint.

import { parseChoice, resolveTheme, nextChoice, THEME_STORAGE_KEY, type ThemeChoice } from './theme.ts';

const DARK_QUERY = '(prefers-color-scheme: dark)';

function readStored(): string | null {
	try {
		return localStorage.getItem(THEME_STORAGE_KEY);
	} catch {
		return null; // storage blocked - the choice just isn't remembered
	}
}

class ThemeState {
	choice = $state<ThemeChoice>(typeof window === 'undefined' ? 'system' : parseChoice(readStored()));

	constructor() {
		if (typeof window === 'undefined') return;
		matchMedia(DARK_QUERY).addEventListener('change', () => this.apply());
		this.apply();
	}

	cycle() {
		this.choice = nextChoice(this.choice);
		try {
			if (this.choice === 'system') localStorage.removeItem(THEME_STORAGE_KEY);
			else localStorage.setItem(THEME_STORAGE_KEY, this.choice);
		} catch {
			// storage blocked - still applies for this page load
		}
		this.apply();
	}

	private apply() {
		const dark = resolveTheme(this.choice, matchMedia(DARK_QUERY).matches) === 'dark';
		document.documentElement.classList.toggle('dark', dark);
	}
}

export const themeState = new ThemeState();
