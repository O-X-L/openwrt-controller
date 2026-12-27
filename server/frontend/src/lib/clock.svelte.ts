// One shared reactive "now" (ticks every second) for relative timestamps.
export const clock = $state({ now: Date.now() });

if (typeof window !== 'undefined') {
	// `now` is frozen while the tab is hidden: polling pauses too (startPolling
	// skips on document.hidden), so an advancing `now` would run ahead of the
	// stale data and devices would briefly read offline when the tab returns.
	// Freezing both keeps them in lockstep.
	const tick = () => {
		if (document.hidden) return;
		clock.now = Date.now();
	};
	setInterval(tick, 1000);
}
