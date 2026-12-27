import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
	formatLoad,
	formatPercent,
	formatPercentTick,
	formatBitRate,
	formatBitRateTick,
	formatKb,
	formatKbTick,
	kbUnit,
	axisTop,
	aggregateSeries,
	hasField,
	GROUP_RANGES,
	bitRateUnit,
	bytesToBits,
	loadToPercent,
	MIN_CPU_PERCENT_SCALE,
	MIN_CPU_LOAD_SCALE,
	MIN_NETWORK_SCALE_BPS,
	medianInterval,
	nearestIndex,
	niceCeil,
	parseSamples,
	rollupSeries,
	sampleSeries,
	splitOnGaps,
	timeTicks,
	valueTicks,
	wifiSSIDSeries,
	wifiTotalCountSeries,
	wifiTotalSignalPoints,
	wifiGroupClientsSeries,
	RANGES,
	RAW_SAMPLE_LIMIT
} from './stats.ts';

const T0 = Date.parse('2026-10-31T12:00:00Z');
const at = (min: number) => new Date(T0 + min * 60_000).toISOString();
const raw = (min: number, value: object) => ({ recorded_at: at(min), value: JSON.stringify(value) });

test('the ranges split into raw samples and rollups the API can serve', () => {
	assert.deepEqual(RANGES.map((r) => r.id), ['1h', '6h', '24h', '3d', '7d', '14d', '30d']);
	for (const r of RANGES) {
		if (r.granularity === undefined) {
			// raw: the last-N cap must cover the range at the default 60 s interval
			assert.ok(r.ms / 60_000 <= RAW_SAMPLE_LIMIT, `${r.id} is not covered by ${RAW_SAMPLE_LIMIT} raw samples`);
		} else {
			// rollups: at most 1000 buckets per request
			const bucket = r.granularity === '5m' ? 5 * 60_000 : 3600_000;
			assert.ok(r.ms / bucket <= 1000, `${r.id} asks for too many buckets`);
		}
	}
});

test('parseSamples returns ascending samples within range and skips garbage', () => {
	const samples = parseSamples(
		[raw(5, { load1: 3 }), raw(4, { load1: 2 }), { recorded_at: at(3), value: 'not json' }, raw(-120, { load1: 9 }), raw(2, { load1: 1 })],
		T0 - 60 * 60_000
	);
	assert.deepEqual(samples.map((s) => s.value.load1), [1, 2, 3]);
	assert.ok(samples[0].t < samples[2].t);
	assert.deepEqual(parseSamples([{ recorded_at: 'nope', value: '{}' }], 0), []);
	assert.deepEqual(parseSamples([{ recorded_at: at(0), value: '[1]' }].map((s) => ({ ...s, value: '"str"' })), 0), []);
});

test('sampleSeries picks one numeric field', () => {
	const samples = parseSamples([raw(0, { load1: 0.5 }), raw(1, { other: 1 }), raw(2, { load1: 'x' }), raw(3, { load1: 1.5 })], 0);
	assert.deepEqual(sampleSeries(samples, 'load1').map((p) => p.v), [0.5, 1.5]);
});

test('rollupSeries takes the bucket average, ascending', () => {
	const pts = rollupSeries(
		[
			{ bucket_start: at(5), fields: { used_percent: { avg: 40, min: 30, max: 50, count: 5 } } },
			{ bucket_start: at(0), fields: { used_percent: { avg: 20, min: 10, max: 30, count: 5 } } },
			{ bucket_start: at(10), fields: {} },
			{ bucket_start: 'bad', fields: { used_percent: { avg: 1, min: 1, max: 1, count: 1 } } }
		],
		'used_percent'
	);
	assert.deepEqual(pts.map((p) => p.v), [20, 40]);
	assert.ok(pts[0].t < pts[1].t);
});

test('network throughput samples are flat per-second rates', () => {
	// network-load is stored server-side as a rate gauge (bytes/sec), not
	// per-interface counters - the chart just reads the two flat fields.
	const samples = parseSamples([raw(0, { rx_bytes_per_sec: 100, tx_bytes_per_sec: 50 })], 0);
	assert.deepEqual(sampleSeries(samples, 'rx_bytes_per_sec').map((p) => p.v), [100]);
	assert.deepEqual(sampleSeries(samples, 'tx_bytes_per_sec').map((p) => p.v), [50]);
	assert.deepEqual(bytesToBits(sampleSeries(samples, 'rx_bytes_per_sec')).map((p) => p.v), [800]);
});

test('nice axis maxima and ticks', () => {
	assert.equal(niceCeil(0.37), 0.4);
	assert.equal(niceCeil(1.1), 2);
	assert.equal(niceCeil(2.3), 4);
	assert.equal(niceCeil(4.5), 5);
	assert.equal(niceCeil(7), 8);
	assert.equal(niceCeil(9), 10);
	assert.equal(niceCeil(100), 100);
	assert.equal(niceCeil(0), 1);
	assert.equal(niceCeil(-5), 1);
	assert.equal(niceCeil(NaN), 1);
	assert.deepEqual(valueTicks(100), [0, 25, 50, 75, 100]);
	assert.deepEqual(valueTicks(2, 2), [0, 1, 2]);
});

test('time ticks stay inside the range, are evenly spaced and few', () => {
	for (const hours of [1, 6, 24, 24 * 7, 24 * 30]) {
		const from = T0;
		const to = T0 + hours * 3600_000;
		const ticks = timeTicks(from, to);
		assert.ok(ticks.length >= 2 && ticks.length <= 8, `${hours} h gave ${ticks.length} ticks`);
		assert.ok(ticks.every((t) => t >= from && t <= to));
		const steps = new Set(ticks.slice(1).map((t, i) => t - ticks[i]));
		assert.equal(steps.size, 1, 'ticks are evenly spaced');
	}
});

test('nearestIndex snaps to the closest time', () => {
	const times = [10, 20, 40];
	assert.equal(nearestIndex(times, 0), 0);
	assert.equal(nearestIndex(times, 14), 0);
	assert.equal(nearestIndex(times, 16), 1);
	assert.equal(nearestIndex(times, 31), 2);
	assert.equal(nearestIndex(times, 999), 2);
	assert.equal(nearestIndex([], 5), -1);
});

test('lines break where the device was away', () => {
	const pts = [0, 1, 2, 10, 11].map((m) => ({ t: m * 60_000, v: m }));
	assert.equal(medianInterval(pts), 60_000);
	const segments = splitOnGaps(pts, 3 * 60_000);
	assert.deepEqual(segments.map((s) => s.length), [3, 2]);
	assert.deepEqual(splitOnGaps([], 1), []);
	assert.equal(medianInterval([{ t: 1, v: 1 }]), 0);
});

test('number formatting', () => {
	assert.equal(formatPercent(7.25), '7.3%');
	assert.equal(formatPercent(34.4), '34%');
	assert.equal(formatLoad(0.4), '0.40');
	assert.deepEqual([0, 25, 50, 75, 100].map(formatPercentTick), ['0%', '25%', '50%', '75%', '100%']);
	assert.equal(formatBitRate(0), '0 bit/s');
	assert.equal(formatBitRate(950), '950 bit/s');
	assert.equal(formatBitRate(12_500), '12.5 kbit/s');
	assert.equal(formatBitRate(3_400_000), '3.40 Mbit/s');
	assert.equal(formatBitRate(940_000_000), '940 Mbit/s');
	assert.equal(formatBitRate(2.5e9), '2.50 Gbit/s');
	assert.deepEqual(bitRateUnit(5_000_000), { div: 1e6, label: 'Mbit/s' });
	assert.deepEqual(bitRateUnit(10), { div: 1, label: 'bit/s' });
});

test('the axis never tops out below the minimum scale, and grows once the data exceeds it', () => {
	// CPU load: a quiet 0.3 stays on a 0-1 axis, a busy 1.8 pushes it to 2
	assert.equal(axisTop(0.3, { minTop: MIN_CPU_LOAD_SCALE }), 1);
	assert.equal(axisTop(0, { minTop: MIN_CPU_LOAD_SCALE }), 1);
	assert.equal(axisTop(0.9, { minTop: MIN_CPU_LOAD_SCALE }), 1);
	// 5% headroom keeps a line off the top edge, so a value that close to the top moves the axis up
	assert.equal(axisTop(0.97, { minTop: MIN_CPU_LOAD_SCALE }), 2);
	assert.equal(axisTop(1.8, { minTop: MIN_CPU_LOAD_SCALE }), 2);
	assert.equal(axisTop(7.5, { minTop: MIN_CPU_LOAD_SCALE }), 8);
	// network: 0-100 Mbit/s at least, then the next nice value
	assert.equal(axisTop(0, { minTop: MIN_NETWORK_SCALE_BPS }), 100e6);
	assert.equal(axisTop(11e6, { minTop: MIN_NETWORK_SCALE_BPS }), 100e6);
	assert.equal(axisTop(94e6, { minTop: MIN_NETWORK_SCALE_BPS }), 100e6);
	assert.equal(axisTop(150e6, { minTop: MIN_NETWORK_SCALE_BPS }), 200e6);
	assert.equal(axisTop(240e6, { minTop: MIN_NETWORK_SCALE_BPS }), 400e6);
	assert.equal(axisTop(940e6, { minTop: MIN_NETWORK_SCALE_BPS }), 1e9);
	// without a minimum the axis fits the data; a fixed yMax always wins
	assert.equal(axisTop(0.3), 0.4);
	assert.equal(axisTop(34, { yMax: 100 }), 100);
	assert.equal(axisTop(500, { yMax: 100, minTop: 1000 }), 100);
});

test('network axis labels use the unit of the axis top', () => {
	assert.deepEqual([0, 25e6, 50e6, 75e6, 100e6].map((v) => formatBitRateTick(v, 100e6)), ['0 Mbit/s', '25 Mbit/s', '50 Mbit/s', '75 Mbit/s', '100 Mbit/s']);
	assert.equal(formatBitRateTick(250e6, 1e9), '0.25 Gbit/s');
	assert.equal(formatBitRateTick(1e9, 1e9), '1 Gbit/s');
});

test('KiB sizes format in their best unit and axis ticks share the axis top unit', () => {
	assert.equal(formatKb(0), '0 kB');
	assert.equal(formatKb(950), '950 kB');
	assert.equal(formatKb(1024), '1.00 MB');
	assert.equal(formatKb(3_500), '3.42 MB');
	assert.equal(formatKb(1.5 * 1024 * 1024), '1.50 GB');
	assert.deepEqual(kbUnit(5 * 1024 * 1024), { div: 1024 * 1024, label: 'GB' });
	assert.deepEqual(kbUnit(500), { div: 1, label: 'kB' });
	assert.deepEqual([0, 512, 1024, 1536, 2048].map((v) => formatKbTick(v, 2048)), ['0 MB', '0.5 MB', '1 MB', '1.5 MB', '2 MB']);
});

test('byte rates become bit rates, times kept', () => {
	assert.deepEqual(bytesToBits([{ t: 5, v: 1_250_000 }, { t: 6, v: 0 }]), [{ t: 5, v: 10_000_000 }, { t: 6, v: 0 }]);
});

test('every axis top yields tick steps with at most two decimals', () => {
	for (const value of [0.03, 0.2, 0.37, 0.9, 1.1, 2.3, 3.1, 4.5, 6, 7, 9, 12, 23, 47, 66, 90]) {
		const top = niceCeil(value);
		for (const tick of valueTicks(top, 4)) {
			assert.ok(Math.abs(+tick.toFixed(2) - tick) < 1e-9, `${tick} (top ${top}) needs more than two decimals`);
		}
	}
});

test('a load average becomes a percentage of the device capacity, capped at 100', () => {
	const load = [{ t: 1, v: 0.5 }, { t: 2, v: 2 }, { t: 3, v: 0 }];
	assert.deepEqual(loadToPercent(load, 1).map((p) => p.v), [50, 100, 0]); // one core: 2.0 would be 200%, capped at 100
	assert.deepEqual(loadToPercent(load, 4).map((p) => p.v), [12.5, 50, 0]); // four cores: 4.0 is 100%
	assert.deepEqual(loadToPercent(load, 4).map((p) => p.t), [1, 2, 3], 'times are kept');
	assert.equal(load[0].v, 0.5, 'the input is not modified');
});

test('without a usable core count the load average is left alone', () => {
	const load = [{ t: 1, v: 0.5 }];
	assert.equal(loadToPercent(load, undefined), load);
	assert.equal(loadToPercent(load, 0), load);
	assert.equal(loadToPercent(load, -2), load);
	assert.equal(loadToPercent(load, NaN), load);
});

test('the percent axis is at least 0-100% and grows when the device is overloaded', () => {
	assert.equal(axisTop(12, { minTop: MIN_CPU_PERCENT_SCALE }), 100);
	assert.equal(axisTop(90, { minTop: MIN_CPU_PERCENT_SCALE }), 100);
	assert.equal(axisTop(96, { minTop: MIN_CPU_PERCENT_SCALE }), 200); // within 5% of the top: headroom moves it up
	assert.equal(axisTop(180, { minTop: MIN_CPU_PERCENT_SCALE }), 200);
	assert.equal(axisTop(380, { minTop: MIN_CPU_PERCENT_SCALE }), 400);
});

const bucket = (min: number, f: Record<string, { avg: number; min: number; max: number; sum?: number; count: number }>) => ({ bucket_start: at(min), fields: f });

test('rollup series can take the minimum, maximum or sum instead of the average', () => {
	const pts = [bucket(0, { used_percent: { avg: 20, min: 10, max: 30, sum: 100, count: 5 } }), bucket(5, { used_percent: { avg: 40, min: 35, max: 55, sum: 240, count: 5 } })];
	assert.deepEqual(rollupSeries(pts, 'used_percent').map((p) => p.v), [20, 40]);
	assert.deepEqual(rollupSeries(pts, 'used_percent', 'max').map((p) => p.v), [30, 55]);
	assert.deepEqual(rollupSeries(pts, 'used_percent', 'min').map((p) => p.v), [10, 35]);
	assert.deepEqual(rollupSeries(pts, 'used_percent', 'sum').map((p) => p.v), [100, 240]);
});

test('group charts have rollup ranges only, none finer than the 5 minute bucket can serve', () => {
	assert.deepEqual(GROUP_RANGES.map((r) => r.id), ['1h', '6h', '24h', '3d', '7d', '14d', '30d']);
	for (const r of GROUP_RANGES) {
		assert.ok(r.granularity, `${r.id} needs a rollup granularity`);
		const bucketMs = r.granularity === '5m' ? 5 * 60_000 : 3600_000;
		assert.ok(r.ms / bucketMs <= 1000, `${r.id} asks for too many buckets`);
		assert.ok(r.ms / bucketMs >= 12, `${r.id} would be a chart of only ${r.ms / bucketMs} points`);
	}
});

test('a group chart plots the average and the maximum, always in the same colours', () => {
	const pts = [bucket(0, { load5_percent: { avg: 25, min: 5, max: 60, count: 8 } }), bucket(5, { load5_percent: { avg: 30, min: 10, max: 90, count: 8 } })];
	const [avg, max] = aggregateSeries(pts, 'load5_percent');
	assert.deepEqual([avg.id, avg.label, avg.slot], ['avg', 'Average', 1]);
	assert.deepEqual([max.id, max.label, max.slot], ['max', 'Maximum', 2]);
	assert.deepEqual(avg.points.map((p) => p.v), [25, 30]);
	assert.deepEqual(max.points.map((p) => p.v), [60, 90]);
	assert.deepEqual(aggregateSeries([], 'x').map((s) => s.points.length), [0, 0]);
});

test('hasField tells whether any bucket carries a field', () => {
	const pts = [bucket(0, { load1: { avg: 1, min: 1, max: 1, count: 1 } }), bucket(5, {})];
	assert.equal(hasField(pts, 'load1'), true);
	assert.equal(hasField(pts, 'load1_percent'), false);
	assert.equal(hasField([], 'load1'), false);
});


test('wifiSSIDSeries pivots buckets into one series per SSID, bands combined, with a note', () => {
	const field = (avg: number) => ({ avg, min: 0, max: 0, count: 1 });
	const total = { count: field(0) };
	const series = wifiSSIDSeries([
		{
			bucket_start: at(0),
			ssids: [
				{ ssid: 'Office', band: '2g', count: field(3) },
				{ ssid: 'Office', band: '5g', count: field(1) },
				{ ssid: 'Guest', band: '5g', count: field(1) }
			],
			total
		},
		{
			bucket_start: at(5),
			ssids: [{ ssid: 'Office', band: '2g', count: field(4) }],
			total
		}
	]);
	assert.deepEqual(series.map((s) => s.label), ['Guest', 'Office']);
	assert.deepEqual(series[0].points.map((p) => p.v), [1]);
	assert.deepEqual(series[1].points.map((p) => p.v), [4, 4]);
	// Office at t=0: 3 on 2g + 1 on 5g -> total 4, with a per-band note.
	assert.equal(series[1].points[0].note, '4 Office (3x 2GHz, 1x 5GHz)');
	assert.equal(series[1].points[1].note, '4 Office (4x 2GHz)');
	assert.ok(series[0].slot >= 1 && series[0].slot <= 4, 'slot stays within the 4 colours');
});

test('wifiSSIDSeries uses the per-SSID sum across devices, not the device average', () => {
	// A group with the same SSID on two devices: 2 + 5 clients = 7 total, but a
	// 3.5 average. The per-SSID line must show the 7 that adds up to the total.
	const field = (avg: number) => ({ avg, min: 0, max: 0, count: 1 });
	const buckets = [
		{
			bucket_start: at(0),
			ssids: [
				{ ssid: 'Office', band: '2g', count: field(3.5), sum: 7 }
			],
			total: { count: field(3.5), sum: 7 }
		}
	];
	const series = wifiSSIDSeries(buckets);
	assert.deepEqual(series.map((s) => s.points.map((p) => p.v)), [[7]]);
	assert.equal(series[0].points[0].note, '7 Office (7x 2GHz)');
});

test('wifiTotalCountSeries reads the bucket total count', () => {
	const f = (avg: number) => ({ avg, min: 0, max: 0, count: 1 });
	const buckets = [
		{ bucket_start: at(0), ssids: [], total: { count: f(3) } },
		{ bucket_start: at(5), ssids: [], total: { count: f(5) } }
	];
	assert.deepEqual(wifiTotalCountSeries(buckets)[0].points.map((p) => p.v), [3, 5]);
});

test('wifiTotalSignalPoints reads avg/best/worst across SSIDs', () => {
	const f = (avg: number, min: number, max: number) => ({ avg, min, max, count: 1 });
	const buckets = [
		{ bucket_start: at(0), ssids: [], total: { count: f(3, 3, 3), signal: f(-60, -70, -50) } },
		{ bucket_start: at(5), ssids: [], total: { count: f(5, 5, 5), signal: f(-65, -75, -55) } }
	];
	const s = wifiTotalSignalPoints(buckets);
	assert.deepEqual(s.avg.map((p) => p.v), [-60, -65]);
	assert.deepEqual(s.max.map((p) => p.v), [-50, -55]);
	assert.deepEqual(s.min.map((p) => p.v), [-70, -75]);
});

test('wifiGroupClientsSeries sums total.sum, not the sample-time count.sum', () => {
	// count.sum is the sum over every sample in the bucket (inflated for a
	// gauge); total.sum is the group total across devices. The "Sum" series
	// must use total.sum.
	const buckets = [
		{
			bucket_start: at(0),
			ssids: [],
			total: { count: { avg: 10, min: 9, max: 11, sum: 300, count: 30 }, sum: 10 }
		},
		{
			bucket_start: at(5),
			ssids: [],
			total: { count: { avg: 4, min: 3, max: 5, sum: 120, count: 30 }, sum: 4 }
		}
	];
	const series = wifiGroupClientsSeries(buckets);
	const byID = Object.fromEntries(series.map((s) => [s.id, s.points.map((p) => p.v)]));
	assert.deepEqual(byID.avg, [10, 4]);
	assert.deepEqual(byID.max, [11, 5]);
	assert.deepEqual(byID.sum, [10, 4]);
});
