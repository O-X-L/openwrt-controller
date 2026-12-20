// One shared, reactive "now" (ticks every second) so relative timestamps
// ("3 min ago") keep counting between data refreshes without every
// component running its own timer.
export const clock = $state({ now: Date.now() });

if (typeof window !== 'undefined') {
	const tick = () => {
		clock.now = Date.now();
	};
	setInterval(tick, 1000);
	// When the tab is restored from the back-forward cache, its timers were
	// paused while hidden, so `now` is stale - a device would briefly read as
	// offline until the next interval tick. Reset it the moment the page is
	// shown again.
	window.addEventListener('pageshow', tick);
	document.addEventListener('visibilitychange', () => {
		if (!document.hidden) tick();
	});
}
