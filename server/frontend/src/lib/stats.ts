// Pure logic behind the device charts: turning the stats API's responses into
// plottable series, and the axis maths. No DOM, no Svelte - unit-tested.

export interface Point {
	t: number; // ms since epoch
	v: number;
	// note is an optional full annotation for the hover tooltip (e.g. a
	// per-SSID client count with its per-band breakdown). When present it
	// replaces the default "value + label" readout for that point.
	note?: string;
}

export interface Series {
	id: string;
	label: string;
	slot: 1 | 2 | 3 | 4; // categorical colour slot, fixed per entity
	points: Point[];
}

export type RangeId = '1h' | '6h' | '24h' | '3d' | '7d' | '14d' | '30d';

export interface RangeDef {
	id: RangeId;
	label: string;
	ms: number;
	// undefined: raw samples (GET .../last/{task}); otherwise the rollup tier
	// for GET .../timeseries/{task}.
	granularity?: '5m' | '1h';
}

const HOUR = 3600_000;

export const RANGES: RangeDef[] = [
	{ id: '1h', label: '1 h', ms: HOUR },
	{ id: '6h', label: '6 h', ms: 6 * HOUR },
	{ id: '24h', label: '24 h', ms: 24 * HOUR, granularity: '5m' },
	{ id: '3d', label: '3 d', ms: 3 * 24 * HOUR, granularity: '1h' },
	{ id: '7d', label: '7 d', ms: 7 * 24 * HOUR, granularity: '1h' },
	{ id: '14d', label: '14 d', ms: 14 * 24 * HOUR, granularity: '1h' },
	{ id: '30d', label: '30 d', ms: 30 * 24 * HOUR, granularity: '1h' }
];

// A group's charts only have rollups (there is no raw per-group read); the
// "raw" ranges (1 h/6 h) fall back to the finest 5 m bucket.
export const GROUP_RANGES: RangeDef[] = RANGES.filter(
	(r) => r.granularity !== undefined || r.id === '1h' || r.id === '6h'
).map((r) => (r.granularity ? r : { ...r, granularity: '5m' as const }));

// GET .../last/{task}?n= is capped at 500 by the API.
export const RAW_SAMPLE_LIMIT = 500;

// ---- parsing -------------------------------------------------------------

export interface RawStat {
	recorded_at: string;
	value: string; // a JSON object, as a string
}

export interface Sample {
	t: number;
	value: Record<string, any>;
}

/** Raw stats (the API returns them newest first) as ascending samples no older than `since`. */
export function parseSamples(stats: RawStat[], since: number): Sample[] {
	const out: Sample[] = [];
	for (const s of stats) {
		const t = new Date(s.recorded_at).getTime();
		if (Number.isNaN(t) || t < since) continue;
		try {
			const value: unknown = JSON.parse(s.value);
			if (typeof value === 'object' && value !== null) out.push({ t, value: value as Record<string, any> });
		} catch {
			// an unparseable sample is skipped, not fatal
		}
	}
	return out.sort((a, b) => a.t - b.t);
}

export function sampleSeries(samples: Sample[], field: string): Point[] {
	const out: Point[] = [];
	for (const s of samples) {
		const v = s.value[field];
		if (typeof v === 'number' && Number.isFinite(v)) out.push({ t: s.t, v });
	}
	return out;
}

export interface RollupPoint {
	bucket_start: string;
	partial?: boolean;
	fields: Record<string, { avg: number; min: number; max: number; sum?: number; count: number }>;
}

/** One statistic of one field per rollup bucket - the average unless asked for the min, max or sum. */
export function rollupSeries(points: RollupPoint[], field: string, stat: 'avg' | 'min' | 'max' | 'sum' = 'avg'): Point[] {
	const out: Point[] = [];
	for (const p of points) {
		const t = new Date(p.bucket_start).getTime();
		const v = p.fields?.[field]?.[stat];
		if (!Number.isNaN(t) && typeof v === 'number' && Number.isFinite(v)) out.push({ t, v });
	}
	return out.sort((a, b) => a.t - b.t);
}

// GET /api/stats_{device,group}/{id}/wifi_ssid - per-SSID×band client counts
// (see server/backend/internal/types.WifiSSIDStat). Each bucket carries one
// entry per SSID×band with its accumulated count/signal aggregates.
export interface WifiSSIDField {
	avg: number;
	min: number;
	max: number;
	sum?: number;
	count: number;
}

export interface WifiSSIDPoint {
	ssid: string;
	band: string;
	count: WifiSSIDField;
	signal?: WifiSSIDField;
}

export interface WifiSSIDBucket {
	bucket_start: string;
	ssids: WifiSSIDPoint[];
	// The whole device/group aggregate across every SSID×band (the total).
	total: { count: WifiSSIDField; signal?: WifiSSIDField };
}

export interface WifiSSIDResponse {
	granularity: string;
	points: WifiSSIDBucket[];
}

/** "2g" -> "2GHz" etc., for the per-band hover annotation. */
const BAND_GHZ: Record<string, string> = { '2g': '2GHz', '5g': '5GHz', '6g': '6GHz' };

/**
 * Pivots the per-bucket per-SSID×band response into one series per SSID (all
 * bands combined): the line's value is the total client count across bands,
 * and each point carries a note for the hover tooltip of the form
 * "N SSID (n 2GHz, m 5GHz, ...)". Slots are assigned cyclically over the 4
 * categorical colours, deterministically by sorted SSID, so an SSID keeps a
 * stable colour even as other SSIDs come and go.
 */
export function wifiSSIDSeries(buckets: WifiSSIDBucket[]): Series[] {
	const bySSID = new Map<string, Point[]>();
	for (const b of buckets) {
		const t = new Date(b.bucket_start).getTime();
		if (Number.isNaN(t)) continue;
		const perSSID = new Map<string, { band: string; v: number }[]>();
		for (const s of b.ssids) {
			const v = s.count?.avg;
			if (typeof v !== 'number' || !Number.isFinite(v)) continue;
			let bands = perSSID.get(s.ssid);
			if (!bands) {
				bands = [];
				perSSID.set(s.ssid, bands);
			}
			bands.push({ band: s.band, v });
		}
		for (const [ssid, bands] of perSSID) {
			const total = bands.reduce((sum, x) => sum + x.v, 0);
			const note = buildSSIDNote(ssid, bands, total);
			let points = bySSID.get(ssid);
			if (!points) {
				points = [];
				bySSID.set(ssid, points);
			}
			points.push({ t, v: total, note });
		}
	}
	const keys = [...bySSID.keys()].sort();
	return keys.map((ssid, i) => ({
		id: ssid,
		label: ssid,
		slot: ((i % 4) + 1) as Series['slot'],
		points: bySSID.get(ssid)!.sort((a, b) => a.t - b.t)
	}));
}

function buildSSIDNote(ssid: string, bands: { band: string; v: number }[], total: number): string {
	const parts = bands
		.sort((a, b) => a.band.localeCompare(b.band))
		.map((x) => `${Math.round(x.v)}x ${BAND_GHZ[x.band] ?? x.band}`)
		.join(', ');
	return `${Math.round(total)} ${ssid} (${parts})`;
}

/** The whole device/group client count (summed across SSIDs) over time. */
export function wifiTotalCountSeries(buckets: WifiSSIDBucket[]): Series[] {
	const points: Point[] = [];
	for (const b of buckets) {
		const t = new Date(b.bucket_start).getTime();
		const v = b.total?.count?.avg;
		if (!Number.isNaN(t) && typeof v === 'number' && Number.isFinite(v)) points.push({ t, v });
	}
	points.sort((a, b) => a.t - b.t);
	return [{ id: 'clients', label: 'Connected clients', slot: 1, points }];
}

/** The group's client count: average/maximum per device plus the total across devices. */
export function wifiGroupClientsSeries(buckets: WifiSSIDBucket[]): Series[] {
	const avg: Point[] = [];
	const max: Point[] = [];
	const sum: Point[] = [];
	for (const b of buckets) {
		const t = new Date(b.bucket_start).getTime();
		if (Number.isNaN(t)) continue;
		const c = b.total?.count;
		if (c && typeof c.avg === 'number' && Number.isFinite(c.avg)) avg.push({ t, v: c.avg });
		if (c && typeof c.max === 'number' && Number.isFinite(c.max)) max.push({ t, v: c.max });
		if (c && typeof c.sum === 'number' && Number.isFinite(c.sum)) sum.push({ t, v: c.sum });
	}
	return [
		{ id: 'avg', label: 'Average', slot: 1, points: avg },
		{ id: 'max', label: 'Maximum', slot: 2, points: max },
		{ id: 'sum', label: 'Sum', slot: 3, points: sum }
	];
}

/** The whole device/group signal quality (avg/best/worst across SSIDs) as raw dBm points. */
export function wifiTotalSignalPoints(buckets: WifiSSIDBucket[]): { avg: Point[]; max: Point[]; min: Point[] } {
	const avg: Point[] = [];
	const max: Point[] = [];
	const min: Point[] = [];
	for (const b of buckets) {
		const t = new Date(b.bucket_start).getTime();
		if (Number.isNaN(t)) continue;
		const s = b.total?.signal;
		if (!s) continue;
		if (typeof s.avg === 'number' && Number.isFinite(s.avg)) avg.push({ t, v: s.avg });
		if (typeof s.max === 'number' && Number.isFinite(s.max)) max.push({ t, v: s.max });
		if (typeof s.min === 'number' && Number.isFinite(s.min)) min.push({ t, v: s.min });
	}
	return { avg, max, min };
}

/** Whether any bucket carries the field (a group has no CPU percentage until a device reported its cores). */
export function hasField(points: RollupPoint[], field: string): boolean {
	return points.some((p) => p.fields?.[field] !== undefined);
}

/**
 * The two lines of a group chart: the average over all the group's devices
 * and the highest value any of them reached. Colour follows the entity - the
 * average is always slot 1, the maximum slot 2.
 */
export function aggregateSeries(points: RollupPoint[], field: string): Series[] {
	return [
		{ id: 'avg', label: 'Average', slot: 1, points: rollupSeries(points, field, 'avg') },
		{ id: 'max', label: 'Maximum', slot: 2, points: rollupSeries(points, field, 'max') }
	];
}

// ---- axes ----------------------------------------------------------------

/**
 * The smallest "nice" number (1, 2, 4, 5, 8 x 10^n) that is >= value. These
 * are the ones four equal tick intervals divide into clean steps (0.25, 0.5,
 * 1, 1.25, 2): a top of 2.5 would label its axis 0.63 / 1.25 / 1.88.
 */
export function niceCeil(value: number): number {
	if (!(value > 0)) return 1;
	const exp = Math.floor(Math.log10(value));
	const base = Math.pow(10, exp);
	for (const m of [1, 2, 4, 5, 8, 10]) {
		if (m * base >= value * (1 - 1e-9)) return m * base;
	}
	return 10 * base;
}

/** Smallest value axes top out at, so quiet data does not fill the chart. */
export const MIN_CPU_LOAD_SCALE = 1; // a raw load average (core count unknown): one fully busy core
export const MIN_CPU_PERCENT_SCALE = 100; // load as a percentage of the device's capacity: fully busy
export const MIN_NETWORK_SCALE_BPS = 100e6; // 100 Mbit/s, a fast-ethernet link

/**
 * The top of a chart's value axis: `yMax` if the scale is fixed (percent),
 * otherwise the data's maximum rounded up to a nice number - but never below
 * `minTop`, so a quiet signal stays small on the chart and the axis only grows
 * once the data exceeds it.
 */
export function axisTop(maxValue: number, opts: { yMax?: number; minTop?: number } = {}): number {
	if (opts.yMax !== undefined) return opts.yMax;
	return Math.max(opts.minTop ?? 0, niceCeil(maxValue * 1.05));
}

/** Evenly spaced ticks 0..max (max being a nice number from niceCeil). */
export function valueTicks(max: number, count = 4): number[] {
	return Array.from({ length: count + 1 }, (_, i) => (max * i) / count);
}

const MINUTE = 60_000;
const TICK_STEPS = [5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 10080].map((m) => m * MINUTE);

/** Time ticks inside [from, to], aligned to whole steps of local time, roughly `target` of them. */
export function timeTicks(from: number, to: number, target = 6): number[] {
	const span = to - from;
	const step = TICK_STEPS.find((s) => span / s <= target) ?? TICK_STEPS[TICK_STEPS.length - 1];
	const offset = new Date(from).getTimezoneOffset() * MINUTE; // local = utc - offset
	const first = Math.ceil((from - offset) / step) * step + offset;
	const ticks: number[] = [];
	for (let t = first; t <= to; t += step) ticks.push(t);
	return ticks;
}

/** Index in the ascending `times` nearest to t (-1 for none). */
export function nearestIndex(times: number[], t: number): number {
	if (times.length === 0) return -1;
	let lo = 0;
	let hi = times.length - 1;
	while (lo < hi) {
		const mid = (lo + hi) >> 1;
		if (times[mid] < t) lo = mid + 1;
		else hi = mid;
	}
	if (lo > 0 && Math.abs(times[lo - 1] - t) <= Math.abs(times[lo] - t)) return lo - 1;
	return lo;
}

export function medianInterval(points: Point[]): number {
	if (points.length < 2) return 0;
	const gaps: number[] = [];
	for (let i = 1; i < points.length; i++) gaps.push(points[i].t - points[i - 1].t);
	gaps.sort((a, b) => a - b);
	return gaps[gaps.length >> 1];
}

/** Splits a series where consecutive points are further apart than maxGap (the device was away). */
export function splitOnGaps(points: Point[], maxGap: number): Point[][] {
	const segments: Point[][] = [];
	let current: Point[] = [];
	for (const p of points) {
		if (current.length > 0 && p.t - current[current.length - 1].t > maxGap) {
			segments.push(current);
			current = [];
		}
		current.push(p);
	}
	if (current.length > 0) segments.push(current);
	return segments;
}

// ---- formatting ----------------------------------------------------------

export function formatPercent(v: number): string {
	return `${v < 10 ? v.toFixed(1) : Math.round(v)}%`;
}

/** Axis labels of a 0-100 scale: whole percents only ("0%", "25%"). */
export function formatPercentTick(v: number): string {
	return `${Math.round(v)}%`;
}

export function formatLoad(v: number): string {
	return v.toFixed(2);
}

const BIT_RATE_UNITS = [
	{ div: 1, label: 'bit/s' },
	{ div: 1e3, label: 'kbit/s' },
	{ div: 1e6, label: 'Mbit/s' },
	{ div: 1e9, label: 'Gbit/s' }
];

/** The unit a whole axis is labelled in, picked from its top value. */
export function bitRateUnit(max: number): { div: number; label: string } {
	let unit = BIT_RATE_UNITS[0];
	for (const u of BIT_RATE_UNITS) if (max >= u.div) unit = u;
	return unit;
}

function trim(n: number): string {
	if (n === 0) return '0';
	return n >= 100 ? n.toFixed(0) : n >= 10 ? n.toFixed(1) : n.toFixed(2);
}

/** A bit rate in its own best unit (tooltips, legends): 3.40 Mbit/s. */
export function formatBitRate(v: number): string {
	const u = bitRateUnit(v);
	return `${trim(v / u.div)} ${u.label}`;
}

/** An axis label for `v`, in the unit of the axis' top value: "25 Mbit/s". */
export function formatBitRateTick(v: number, axisTopValue: number): string {
	const u = bitRateUnit(axisTopValue);
	return `${+(v / u.div).toFixed(2)} ${u.label}`;
}

const KB_UNITS = [
	{ div: 1, label: 'kB' },
	{ div: 1024, label: 'MB' },
	{ div: 1024 * 1024, label: 'GB' }
];

/** The unit a whole axis is labelled in, picked from its top value (KiB-based). */
export function kbUnit(max: number): { div: number; label: string } {
	let unit = KB_UNITS[0];
	for (const u of KB_UNITS) if (max >= u.div) unit = u;
	return unit;
}

/** A size in KiB in its own best unit (tooltips, legends): 3.5 MB. */
export function formatKb(v: number): string {
	const u = kbUnit(v);
	return `${trim(v / u.div)} ${u.label}`;
}

/** An axis label for a KiB value, in the unit of the axis' top value: "2 MB". */
export function formatKbTick(v: number, axisTopValue: number): string {
	const u = kbUnit(axisTopValue);
	return `${+(v / u.div).toFixed(2)} ${u.label}`;
}

/**
 * A load average as a percentage of the device's capacity: 100% means every
 * core is busy on average (1.0 on a single core, 4.0 on four). Capped at 100
 * (a load average above the core count is "overloaded", shown as fully busy).
 * Without a core count the load average is returned unchanged.
 */
export function loadToPercent(points: Point[], cores: number | undefined): Point[] {
	if (!cores || !(cores > 0)) return points;
	return points.map((p) => ({ t: p.t, v: Math.min((p.v / cores) * 100, 100) }));
}

/** Bytes per second as bits per second - link speeds are quoted in bits. */
export function bytesToBits(points: Point[]): Point[] {
	return points.map((p) => ({ t: p.t, v: p.v * 8 }));
}

const mediumFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium', hourCycle: 'h23' });
const timeFormat = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const dayFormat = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short' });

export function formatMedium(t: number): string {
	return mediumFormat.format(new Date(t));
}

/** Axis label for a time tick: the clock time within two days, else the date. */
export function formatTimeTick(t: number, span: number): string {
	return span <= 2 * 24 * 3600_000 ? timeFormat.format(new Date(t)) : dayFormat.format(new Date(t));
}
