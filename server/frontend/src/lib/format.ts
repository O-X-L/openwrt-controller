const fullFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'long', hourCycle: 'h23' });
const shortFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short', hourCycle: 'h23' });

/** "Oct 31, 2026, 18:30:12" in the browser's locale and timezone (24h). */
export function formatFull(iso: string): string {
	return fullFormat.format(new Date(iso));
}

/** "Oct 31, 2026, 18:30" in the browser's locale and timezone (24h). */
export function formatDateTime(iso: string): string {
	return shortFormat.format(new Date(iso));
}

/**
 * Relative for anything under a day ("just now", "seconds ago", "3 min ago",
 * "5 h ago"), a short absolute date and time beyond that. A timestamp in
 * the future (clock skew between controller and browser) reads as "just
 * now".
 */
export function formatTimestamp(iso: string, now: number): string {
	const t = new Date(iso).getTime();
	if (Number.isNaN(t)) return iso;
	const s = Math.floor((now - t) / 1000);
	if (s < 10) return 'just now';
	if (s < 60) return 'seconds ago';
	if (s < 3600) return `${Math.floor(s / 60)} min ago`;
	if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
	return shortFormat.format(new Date(t));
}

/**
 * A duration in seconds as the two largest units: "3 d 4 h", "4 h 12 min",
 * "5 min", "30 s". Unknown (0 or negative - the agent has not reported one)
 * is "-".
 */
export function formatUptime(seconds: number | undefined): string {
	if (!seconds || seconds <= 0) return '-';
	const d = Math.floor(seconds / 86400);
	const h = Math.floor((seconds % 86400) / 3600);
	const m = Math.floor((seconds % 3600) / 60);
	if (d > 0) return `${d} d ${h} h`;
	if (h > 0) return `${h} h ${m} min`;
	if (m > 0) return `${m} min`;
	return `${Math.floor(seconds)} s`;
}
