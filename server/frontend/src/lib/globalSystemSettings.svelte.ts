import { api } from './api';
import type { GlobalSystemSettingsResponse } from './types';

/**
 * Shared, reactive cache of GET /api/settings/global_system - a true
 * singleton on the backend, so one fetch's result is good for every reader:
 * +layout.svelte's nav warning badge and settings/+page.svelte's own form
 * both read from here instead of each doing their own independent fetch,
 * so saving the form updates the nav badge immediately (via refresh())
 * rather than only on the next full page load.
 */
class GlobalSystemSettingsState {
	response = $state<GlobalSystemSettingsResponse | null>(null);

	get onboardingBlocked(): boolean {
		return this.response?.onboarding_blocked ?? false;
	}

	async refresh(): Promise<GlobalSystemSettingsResponse | null> {
		try {
			this.response = await api.get<GlobalSystemSettingsResponse>('/api/settings/global_system');
		} catch {
			// A transient fetch failure (not logged in yet, controller
			// unreachable) shouldn't flip the nav badge off - leave the
			// last-known state as-is.
		}
		return this.response;
	}
}

export const globalSystemSettingsState = new GlobalSystemSettingsState();
