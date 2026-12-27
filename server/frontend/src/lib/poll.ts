/**
 * Calls fn every intervalMs until the returned stop fn runs. Never overlaps,
 * pauses while hidden (refreshing on visibility). No push yet (Roadmap.md C10).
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
			// A failing refresh must not stop polling or reject - the next tick retries.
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
