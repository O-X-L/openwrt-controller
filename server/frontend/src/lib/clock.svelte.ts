// One shared, reactive "now" (ticks every second) so relative timestamps
// ("3 min ago") keep counting between data refreshes without every
// component running its own timer.
export const clock = $state({ now: Date.now() });

if (typeof window !== 'undefined') {
	setInterval(() => {
		clock.now = Date.now();
	}, 1000);
}
