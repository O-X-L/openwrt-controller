import { API_BASE } from './config';
import type { SessionInfo, UserRole } from './types';

// Cheap "logged in" signal: POST /a/session sets a JS-readable "csrf" cookie
// (beside the HttpOnly "sid") whose presence is enough for nav state. Real
// enforcement is server-side regardless. The user (name + role) is fetched via
// refreshUser() for role-aware UI.
function getCookie(name: string): string {
	if (typeof document === 'undefined') return '';
	const match = document.cookie.match(new RegExp('(?:^|; )' + name + '=([^;]*)'));
	return match ? decodeURIComponent(match[1]) : '';
}

class AuthState {
	user = $state<SessionInfo | null>(null);

	get isLoggedIn(): boolean {
		return getCookie('csrf') !== '';
	}

	get csrfToken(): string {
		return getCookie('csrf');
	}

	get role(): UserRole | undefined {
		return this.user?.role;
	}

	get isAdmin(): boolean {
		return this.user?.role === 'admin';
	}

	// admin + read-write can write; read-only and unknown (pre-refresh) cannot.
	get canWrite(): boolean {
		return this.user?.role === 'admin' || this.user?.role === 'read-write';
	}

	// Fetches the session user via raw fetch (not api.ts) to avoid an import
	// cycle - api.ts reads csrfToken from here.
	async refreshUser(): Promise<void> {
		if (!this.isLoggedIn) {
			this.user = null;
			return;
		}
		try {
			const res = await fetch(API_BASE + '/a/session', { credentials: 'include' });
			this.user = res.ok ? await res.json() : null;
		} catch {
			this.user = null;
		}
	}
}

export const authState = new AuthState();
