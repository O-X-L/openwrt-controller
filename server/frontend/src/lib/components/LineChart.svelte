<script lang="ts">
	import { Button } from '$shadcn/components/ui/button';
	import {
		formatMedium,
		axisTop,
		formatTimeTick,
		medianInterval,
		nearestIndex,
		splitOnGaps,
		timeTicks,
		valueTicks,
		type Series
	} from '$lib/stats';

	let {
		title,
		series,
		domain,
		yMax,
		minTop,
		formatValue,
		formatTick,
		loading = false,
		emptyText = 'No data in this range yet.',
		splitGaps = true
	}: {
		title: string;
		series: Series[];
		// The time window [from, to] in ms - fixed by the range, not by the data, so gaps at either end show.
		domain: [number, number];
		// A fixed top of the value axis (100 for percentages); otherwise fitted to the data...
		yMax?: number;
		// ...but never lower than this, so quiet data stays visibly quiet (the axis grows when it is exceeded).
		minTop?: number;
		// A value as text (tooltip, legend); formatTick does the axis labels, defaulting to formatValue.
		formatValue: (v: number) => string;
		formatTick?: (v: number) => string;
		loading?: boolean;
		emptyText?: string;
		// Break the line where the samples have a long gap (the device went away).
		// Disable for a series whose value is implied between points - e.g. the
		// uptime sawtooth, where a turning point's ramp is continuous, not a gap.
		splitGaps?: boolean;
	} = $props();

	const maxValue = $derived(Math.max(0, ...series.flatMap((s) => s.points.map((p) => p.v))));
	const top = $derived(axisTop(maxValue, { yMax, minTop }));
	const tick = $derived(formatTick ?? formatValue);

	const HEIGHT = 220;
	const plotH = HEIGHT - 10 - 26;
	// The browser's own measure of a tick label, so the left margin fits whatever font is in use
	// (a character count is only a guess - and clips the labels of a wider font).
	let measureCtx: CanvasRenderingContext2D | null | undefined;
	function textWidth(text: string): number {
		if (measureCtx === undefined) {
			measureCtx = typeof document === 'undefined' ? null : document.createElement('canvas').getContext('2d');
			if (measureCtx) measureCtx.font = `11px ${getComputedStyle(document.body).fontFamily}`;
		}
		return measureCtx ? measureCtx.measureText(text).width : text.length * 6.5;
	}
	const labelWidth = $derived(Math.max(...valueTicks(top, 4).map((v) => textWidth(tick(v)))));
	const M = $derived({ l: Math.max(36, Math.ceil(labelWidth) + 14), r: 20, t: 10, b: 26 });

	let width = $state(640);
	let showTable = $state(false);
	let active = $state<number | null>(null); // index into allTimes
	let svgEl: SVGSVGElement | undefined = $state();

	const plotW = $derived(Math.max(width - M.l - M.r, 10));
	const from = $derived(domain[0]);
	const to = $derived(domain[1]);
	const x = (t: number) => M.l + ((t - from) / (to - from || 1)) * plotW;
	const y = (v: number) => M.t + plotH - (Math.min(v, top) / top) * plotH;
	const yTicks = $derived(valueTicks(top, 4));
	// about one time label per 90px, and none so close to the right edge that it would be cut off
	const xTicks = $derived(timeTicks(from, to, Math.max(2, Math.floor(plotW / 90))).filter((t) => x(t) <= width - 24));

	const hasData = $derived(series.some((s) => s.points.length > 0));

	const lines = $derived(
		series.map((s) => {
			// A gap far beyond the sampling interval is the device being away: break the line there.
			const segments = splitGaps
				? splitOnGaps(s.points, Math.max(3 * medianInterval(s.points), 120_000))
				: s.points.length > 0
					? [s.points]
					: [];
			const drawn = segments.filter((g) => g.length > 1);
			const path = (g: typeof s.points) => g.map((p) => `${x(p.t).toFixed(1)} ${y(p.v).toFixed(1)}`).join(' L');
			const base = (M.t + plotH).toFixed(1);
			return {
				s,
				d: drawn.map((g) => `M${path(g)}`).join(' '),
				// a single series gets the ~10% wash under its line
				area:
					series.length === 1
						? drawn
								.map((g) => `M${path(g)} L${x(g[g.length - 1].t).toFixed(1)} ${base} L${x(g[0].t).toFixed(1)} ${base} Z`)
								.join(' ')
						: '',
				singles: segments.filter((g) => g.length === 1).map((g) => g[0]),
				last: s.points[s.points.length - 1]
			};
		})
	);

	const allTimes = $derived([...new Set(series.flatMap((s) => s.points.map((p) => p.t)))].sort((a, b) => a - b));
	const times = $derived(series.map((s) => s.points.map((p) => p.t)));
	const byTime = $derived(series.map((s) => new Map(s.points.map((p) => [p.t, p.v]))));

	// The value of series i at the hovered time: the sample closest to it, if it is a close one.
	function valueAt(i: number, t: number): number | undefined {
		const idx = nearestIndex(times[i], t);
		if (idx < 0) return undefined;
		const tol = Math.max(0.6 * medianInterval(series[i].points), 1000);
		return Math.abs(times[i][idx] - t) <= tol ? series[i].points[idx].v : undefined;
	}

	// A point's optional full annotation (see Point.note), shown in place of
	// the default "value + label" readout.
	function noteAt(i: number, t: number): string | undefined {
		const idx = nearestIndex(times[i], t);
		if (idx < 0) return undefined;
		const tol = Math.max(0.6 * medianInterval(series[i].points), 1000);
		return Math.abs(times[i][idx] - t) <= tol ? series[i].points[idx].note : undefined;
	}

	const activeTime = $derived(active === null ? null : (allTimes[active] ?? null));
	const readout = $derived(
		activeTime === null
			? []
			: series.map((s, i) => ({ s, v: valueAt(i, activeTime), note: noteAt(i, activeTime) }))
	);

	function onPointerMove(e: PointerEvent) {
		if (!svgEl || allTimes.length === 0) return;
		const px = e.clientX - svgEl.getBoundingClientRect().left;
		const t = from + ((px - M.l) / plotW) * (to - from);
		active = nearestIndex(allTimes, t);
	}

	function onKeydown(e: KeyboardEvent) {
		if (allTimes.length === 0) return;
		const last = allTimes.length - 1;
		if (e.key === 'ArrowLeft') active = active === null ? last : Math.max(active - 1, 0);
		else if (e.key === 'ArrowRight') active = active === null ? last : Math.min(active + 1, last);
		else if (e.key === 'Home') active = 0;
		else if (e.key === 'End') active = last;
		else if (e.key === 'Escape') active = null;
		else return;
		e.preventDefault();
	}

	const latestText = (i: number) => {
		const last = lines[i]?.last;
		return last ? formatValue(last.v) : '–';
	};
	const label = $derived(
		`${title}. ${series.map((s, i) => `${s.label}: ${latestText(i)}`).join(', ')}. ` +
			'Focus the chart and use the arrow keys to read values, or open the table.'
	);
</script>

<div class="viz flex flex-col gap-2">
	<div class="flex items-start justify-between gap-3">
		<h3 class="text-sm font-medium text-foreground">{title}</h3>
		<div class="flex items-center gap-3">
			{#if series.length === 1 && lines[0]?.last}
				<span class="text-sm font-semibold text-foreground">{formatValue(lines[0].last.v)}</span>
			{/if}
			<Button
				variant="ghost"
				size="sm"
				class="cursor-pointer"
				aria-pressed={showTable}
				onclick={() => (showTable = !showTable)}
			>
				{showTable ? 'Chart' : 'Table'}
			</Button>
		</div>
	</div>

	{#if series.length > 1}
		<ul class="flex flex-wrap gap-x-4 gap-y-1 text-xs">
			{#each series as s, i (s.id)}
				<li class="slot-{s.slot} flex items-center gap-1.5">
					<span class="key" aria-hidden="true"></span>
					<span class="text-muted-foreground">{s.label}</span>
					<span class="font-semibold text-foreground">{latestText(i)}</span>
				</li>
			{/each}
		</ul>
	{/if}

	{#if showTable}
		<div class="max-h-56 overflow-auto rounded-md border border-border">
			<table class="w-full text-xs">
				<thead class="sticky top-0 bg-card text-left text-muted-foreground">
					<tr>
						<th class="px-2 py-1.5 font-medium">Time</th>
						{#each series as s (s.id)}
							<th class="px-2 py-1.5 font-medium">{s.label}</th>
						{/each}
					</tr>
				</thead>
				<tbody>
					{#each [...allTimes].reverse() as t (t)}
						<tr class="border-t border-border">
							<td class="px-2 py-1 text-muted-foreground">{formatMedium(t)}</td>
							{#each series as s, i (s.id)}
								{@const v = byTime[i].get(t)}
								<td class="px-2 py-1 tabular-nums text-foreground">{v === undefined ? '–' : formatValue(v)}</td>
							{/each}
						</tr>
					{/each}
					{#if allTimes.length === 0}
						<tr><td class="px-2 py-3 text-muted-foreground" colspan={series.length + 1}>{emptyText}</td></tr>
					{/if}
				</tbody>
			</table>
		</div>
	{:else}
		<div class="relative transition-opacity {loading ? 'opacity-60' : ''}" bind:clientWidth={width}>
			<!-- The chart is a keyboard-operable widget (arrow keys / Home / End / Escape move the readout), which
			     Svelte's a11y lint cannot see through an <svg>; role="application" and the label say so. -->
			<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
			<svg
				bind:this={svgEl}
				{width}
				height={HEIGHT}
				role="application"
				aria-roledescription="line chart"
				aria-label={label}
				tabindex="0"
				class="block touch-pan-y rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring"
				onpointermove={onPointerMove}
				onpointerleave={() => (active = null)}
				onkeydown={onKeydown}
				onblur={() => (active = null)}
			>
				{#each yTicks as v (v)}
					<line class="grid" x1={M.l} x2={M.l + plotW} y1={y(v)} y2={y(v)} />
					<text class="tick" x={M.l - 8} y={y(v)} text-anchor="end" dominant-baseline="middle">{tick(v)}</text>
				{/each}
				<line class="axis" x1={M.l} x2={M.l + plotW} y1={M.t + plotH} y2={M.t + plotH} />
				{#each xTicks as t (t)}
					<text class="tick" x={x(t)} y={HEIGHT - 8} text-anchor="middle">{formatTimeTick(t, to - from)}</text>
				{/each}

				{#if hasData}
					{#each lines as l (l.s.id)}
						<g class="slot-{l.s.slot}">
							{#if l.area}<path class="area" d={l.area} />{/if}
							<path class="line" d={l.d} />
							{#each l.singles as p (p.t)}
								<circle class="mark" cx={x(p.t)} cy={y(p.v)} r="3" />
							{/each}
							{#if l.last}
								<circle class="mark" cx={x(l.last.t)} cy={y(l.last.v)} r="4" />
							{/if}
						</g>
					{/each}
				{:else}
					<text class="empty" x={M.l + plotW / 2} y={M.t + plotH / 2} text-anchor="middle">{emptyText}</text>
				{/if}

				{#if activeTime !== null}
					<line class="axis" x1={x(activeTime)} x2={x(activeTime)} y1={M.t} y2={M.t + plotH} />
					{#each readout as r (r.s.id)}
						{#if r.v !== undefined}
							<g class="slot-{r.s.slot}"><circle class="mark" cx={x(activeTime)} cy={y(r.v)} r="4" /></g>
						{/if}
					{/each}
				{/if}
			</svg>

			{#if activeTime !== null}
				<div
					class="pointer-events-none absolute top-2 z-10 w-max rounded-md border border-border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md"
					style="left: {x(activeTime)}px; transform: translateX({x(activeTime) > width * 0.6 ? 'calc(-100% - 12px)' : '12px'});"
				>
					<p class="mb-1 whitespace-nowrap text-muted-foreground">{formatMedium(activeTime)}</p>
					<ul class="flex flex-col gap-0.5">
						{#each readout as r (r.s.id)}
							<li class="slot-{r.s.slot} flex items-center gap-2">
								<span class="key" aria-hidden="true"></span>
								{#if r.note !== undefined}
									<span class="font-semibold text-foreground">{r.note}</span>
								{:else}
									<span class="font-semibold text-foreground">{r.v === undefined ? '–' : formatValue(r.v)}</span>
									<span class="text-muted-foreground">{r.s.label}</span>
								{/if}
							</li>
						{/each}
					</ul>
				</div>
			{/if}
		</div>
	{/if}
</div>

<style>
	/* Categorical slots 1-4 of the data-viz reference palette, light and dark - the first three validated
	   against this app's card surface (#ffffff / #171717) with the palette validator. The app switches dark
	   mode with the `.dark` class (nothing follows the OS setting), so the charts follow exactly that. */
	.viz {
		--series-1: #2a78d6;
		--series-2: #eb6834;
		--series-3: #1baf7a;
		--series-4: #eda100;
		--grid: #e1e0d9;
		--axis: #c3c2b7;
		--ink-muted: #898781;
	}
	:global(.dark) .viz {
		--series-1: #3987e5;
		--series-2: #d95926;
		--series-3: #199e70;
		--series-4: #c98500;
		--grid: #2c2c2a;
		--axis: #383835;
	}
	.slot-1 {
		--c: var(--series-1);
	}
	.slot-2 {
		--c: var(--series-2);
	}
	.slot-3 {
		--c: var(--series-3);
	}
	.slot-4 {
		--c: var(--series-4);
	}

	.line {
		fill: none;
		stroke: var(--c);
		stroke-width: 2;
		stroke-linejoin: round;
		stroke-linecap: round;
	}
	.area {
		fill: var(--c);
		opacity: 0.1;
	}
	/* end/hover dots: the series colour with a 2px ring in the surface colour */
	.mark {
		fill: var(--c);
		stroke: var(--card);
		stroke-width: 2;
	}
	.grid {
		stroke: var(--grid);
		stroke-width: 1;
	}
	.axis {
		stroke: var(--axis);
		stroke-width: 1;
	}
	.tick {
		fill: var(--ink-muted);
		font-size: 11px;
	}
	.empty {
		fill: var(--ink-muted);
		font-size: 13px;
	}
	/* a short stroke of the series colour keys a legend/tooltip row (a line, not a box) */
	.key {
		display: inline-block;
		width: 14px;
		height: 2px;
		border-radius: 1px;
		background: var(--c);
	}
</style>
