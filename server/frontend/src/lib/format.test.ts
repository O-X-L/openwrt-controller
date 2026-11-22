import { test } from 'node:test';
import assert from 'node:assert/strict';
import { formatDateTime, formatFull, formatTimestamp } from './format.ts';

const NOW = Date.parse('2026-10-31T18:00:00Z');
const ago = (s: number) => new Date(NOW - s * 1000).toISOString();

test('recent timestamps read as relative times', () => {
	assert.equal(formatTimestamp(ago(0), NOW), 'just now');
	assert.equal(formatTimestamp(ago(9), NOW), 'just now');
	assert.equal(formatTimestamp(ago(10), NOW), 'seconds ago');
	assert.equal(formatTimestamp(ago(59), NOW), 'seconds ago');
	assert.equal(formatTimestamp(ago(60), NOW), '1 min ago');
	assert.equal(formatTimestamp(ago(3599), NOW), '59 min ago');
	assert.equal(formatTimestamp(ago(3600), NOW), '1 h ago');
	assert.equal(formatTimestamp(ago(86399), NOW), '23 h ago');
});

test('a timestamp in the future reads as just now', () => {
	assert.equal(formatTimestamp(ago(-120), NOW), 'just now');
});

test('older than a day falls back to an absolute date', () => {
	const out = formatTimestamp(ago(86400), NOW);
	assert.doesNotMatch(out, /ago|just now/);
	assert.match(out, /2026/);
	assert.match(formatTimestamp(ago(40 * 86400), NOW), /2026/);
});

test('an unparseable value is shown as it is', () => {
	assert.equal(formatTimestamp('not a date', NOW), 'not a date');
});

test('the full format carries the year and the time', () => {
	const out = formatFull('2026-10-31T18:30:12Z');
	assert.match(out, /2026/);
	assert.match(out, /\d{1,2}:\d{2}:\d{2}/);
});

test('times are 24-hour, never AM/PM', () => {
	assert.doesNotMatch(formatFull('2026-10-31T18:30:12Z'), /AM|PM/);
	assert.doesNotMatch(formatDateTime('2026-10-31T06:30:12Z'), /AM|PM/);
});

test('formatUptime shows the two largest units, - when unknown', async () => {
	const { formatUptime } = await import('./format.ts');
	assert.equal(formatUptime(undefined), '-');
	assert.equal(formatUptime(0), '-');
	assert.equal(formatUptime(42), '42 s');
	assert.equal(formatUptime(300), '5 min');
	assert.equal(formatUptime(4 * 3600 + 12 * 60 + 5), '4 h 12 min');
	assert.equal(formatUptime(3 * 86400 + 4 * 3600 + 59), '3 d 4 h');
});
