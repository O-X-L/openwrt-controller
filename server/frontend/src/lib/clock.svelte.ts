// One shared, reactive "now" (ticks every second) so relative timestamps
// ("3 min ago") keep counting between data refreshes without every
// component running its own timer.
export const clock = $state({ now: Date.now() });

if (typeof window !== 'undefined') {
	// `now` is deliberately frozen while the tab is hidden: the device data is
	// paused too (startPolling skips while document.hidden), so letting `now`
	// keep counting would let it run ahead of the stale data and a device
	// would briefly read as offline / "contact lost" the moment the tab is
	// shown again, until the first refresh lands. Freezing both keeps them in
	// lockstep; on return the data is refreshed first and `now` only catches
	// up on the next tick, so the shown state never regresses.
	const tick = () => {
		if (document.hidden) return;
		clock.now = Date.now();
	};
	setInterval(tick, 1000);
}
