// Light / dark mode: the user's choice ("system" follows the OS) and what it
// resolves to. Pure - unit-tested; theme.svelte.ts applies it to the page.

export type ThemeChoice = 'system' | 'light' | 'dark';

export const THEME_STORAGE_KEY = 'theme';

/** A stored value as a choice - anything unknown (or nothing) is "system". */
export function parseChoice(stored: string | null): ThemeChoice {
	return stored === 'light' || stored === 'dark' ? stored : 'system';
}

/** Whether the page is dark, given the choice and the OS preference. */
export function resolveTheme(choice: ThemeChoice, systemDark: boolean): 'light' | 'dark' {
	if (choice === 'system') return systemDark ? 'dark' : 'light';
	return choice;
}

/** The toggle cycles system -> light -> dark -> system. */
export function nextChoice(choice: ThemeChoice): ThemeChoice {
	return choice === 'system' ? 'light' : choice === 'light' ? 'dark' : 'system';
}

export const CHOICE_LABELS: Record<ThemeChoice, string> = {
	system: 'Theme: system',
	light: 'Theme: light',
	dark: 'Theme: dark'
};
