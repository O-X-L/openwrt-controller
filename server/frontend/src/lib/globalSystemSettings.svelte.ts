import { api } from './api';
import type { GlobalSystemSettingsResponse } from './types';

/**
 * Shared reactive cache of GET /api/settings/global_system (a backend
 * singleton). The nav badge and the settings form both read it, so saving the
 * form updates the badge immediately via refresh().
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
			// A transient failure shouldn't flip the nav badge off - keep last-known state.
		}
		return this.response;
	}
}

export const globalSystemSettingsState = new GlobalSystemSettingsState();
