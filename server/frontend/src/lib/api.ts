import { API_BASE } from './config';
import { authState } from './auth.svelte';
import { ApiError, parseJsonBody } from './http';

export { ApiError };

/**
 * Every page's data-fetching goes through this - one place to change if
 * the auth scheme evolves. Always sends cookies (the "sid" session), and
 * adds the CSRF header on any non-GET request (required by
 * apiserver.AuthMiddleware for session-cookie auth - see its doc comment).
 */
export async function apiFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
	const method = (init.method ?? 'GET').toUpperCase();
	const headers = new Headers(init.headers);
	if (!headers.has('Content-Type') && init.body) {
		headers.set('Content-Type', 'application/json');
	}
	if (method !== 'GET' && method !== 'HEAD') {
		headers.set('X-CSRF-Token', authState.csrfToken);
	}

	const res = await fetch(API_BASE + path, {
		...init,
		method,
		headers,
		credentials: 'include'
	});

	if (!res.ok) {
		const body = await res.text();
		throw new ApiError(res.status, body);
	}

	if (res.status === 204) {
		return undefined as T;
	}
	return parseJsonBody(res.status, await res.text(), path, res.url, res.redirected) as T;
}

export const api = {
	get: <T>(path: string) => apiFetch<T>(path),
	post: <T>(path: string, body?: unknown) =>
		apiFetch<T>(path, { method: 'POST', body: body !== undefined ? JSON.stringify(body) : undefined }),
	put: <T>(path: string, body?: unknown) =>
		apiFetch<T>(path, { method: 'PUT', body: body !== undefined ? JSON.stringify(body) : undefined }),
	patch: <T>(path: string, body?: unknown) =>
		apiFetch<T>(path, { method: 'PATCH', body: body !== undefined ? JSON.stringify(body) : undefined }),
	delete: <T>(path: string) => apiFetch<T>(path, { method: 'DELETE' })
};
