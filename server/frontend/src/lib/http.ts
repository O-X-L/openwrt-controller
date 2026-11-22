// The error type and response handling behind api.ts, kept free of the app's
// state so it can be unit-tested.

export class ApiError extends Error {
	status: number;
	body: string;
	constructor(status: number, body: string) {
		super(body || `request failed with status ${status}`);
		this.status = status;
		this.body = body;
	}
}

/**
 * The JSON of a successful response. A 2xx answer that is not JSON - typically
 * the web page, served for an endpoint the running controller does not know,
 * or for a session that has expired - is reported as exactly that, not as an
 * anonymous parse failure.
 */
export function parseJsonBody(status: number, text: string, path: string, finalUrl = '', redirected = false): unknown {
	try {
		return JSON.parse(text);
	} catch {
		const looksLikeHtml = /^\s*<(!doctype|html)/i.test(text);
		if (!looksLikeHtml) throw new ApiError(status, `${path} answered with something that is not JSON`);

		// Where the answer really came from: a redirect (to the login page) means the session is gone; a plain
		// web page for an API path means the server behind this URL has no such endpoint.
		const origin = originOf(finalUrl);
		throw new ApiError(
			status,
			redirected
				? `${path} was redirected to ${finalUrl || 'another page'} - the session has expired, log in again`
				: `${path} answered with a web page, not JSON - the server${origin ? ` at ${origin}` : ''} does not know this endpoint ` +
					'(an older controller than this page, or not the controller at all - check where the page sends its API calls)'
		);
	}
}

function originOf(url: string): string {
	try {
		return new URL(url).origin;
	} catch {
		return '';
	}
}

/** A short, human-readable reason for a failed request, for showing next to "Failed to load …". */
export function describeFailure(err: unknown): string {
	if (err instanceof ApiError) {
		const firstLine = err.body.trim().split('\n')[0];
		return firstLine ? `${err.status}: ${firstLine}` : `HTTP ${err.status}`;
	}
	return 'the controller is not reachable';
}
