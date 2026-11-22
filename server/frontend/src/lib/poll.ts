/**
 * Calls fn every intervalMs until the returned stop function is called.
 * Never overlaps two calls (a slow response just skips ticks) and pauses
 * while the tab is hidden, refreshing at once when it becomes visible
 * again. No push mechanism exists yet (Roadmap.md's C10).
 */
export function startPolling(fn: () => Promise<unknown> | unknown, intervalMs = 1000): () => void {
	let stopped = false;
	let running = false;

	const tick = async () => {
		if (stopped || running || document.hidden) return;
		running = true;
		try {
			await fn();
		} catch (err) {
			// A failing refresh must neither stop the polling nor surface as
			// an unhandled rejection - the next tick simply tries again.
			console.error('polling failed:', err);
		} finally {
			running = false;
		}
	};

	const handle = setInterval(tick, intervalMs);
	const onVisible = () => {
		if (!document.hidden) tick();
	};
	document.addEventListener('visibilitychange', onVisible);

	return () => {
		stopped = true;
		clearInterval(handle);
		document.removeEventListener('visibilitychange', onVisible);
	};
}
