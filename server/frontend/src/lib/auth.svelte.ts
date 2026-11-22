import { API_BASE } from './config';
import type { SessionInfo, UserRole } from './types';

// Cheap, no-round-trip "am I logged in" signal: the backend's POST
// /a/session sets a JS-readable "csrf" cookie alongside the HttpOnly
// "sid" one - its mere presence is a good enough client-side hint for nav
// state. Real enforcement always happens server-side (every /api/*
// request still needs a valid session or bearer token regardless of what
// this getter returns). The current user (username + role) is fetched once
// via refreshUser() for role-aware UI (hiding admin-only sections, disabling
// writes for read-only users).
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

	// canWrite is true for admin and read-write - read-only (and an unknown
	// role, e.g. before refreshUser resolves) cannot mutate.
	get canWrite(): boolean {
		return this.user?.role === 'admin' || this.user?.role === 'read-write';
	}

	// refreshUser fetches the current session's user from GET /a/session.
	// Uses raw fetch rather than api.ts to avoid an import cycle (api.ts reads
	// csrfToken from this module).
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
