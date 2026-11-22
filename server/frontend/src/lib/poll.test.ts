import { test, mock, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { startPolling } from './poll.ts';

// startPolling needs a document (visibility); a minimal stand-in is enough.
type Listener = () => void;
let hidden = false;
let listeners: Listener[] = [];

beforeEach(() => {
	hidden = false;
	listeners = [];
	(globalThis as any).document = {
		get hidden() {
			return hidden;
		},
		addEventListener: (_: string, l: Listener) => listeners.push(l),
		removeEventListener: (_: string, l: Listener) => {
			listeners = listeners.filter((x) => x !== l);
		}
	};
	mock.timers.enable({ apis: ['setInterval'] });
});

afterEach(() => {
	mock.timers.reset();
	delete (globalThis as any).document;
});

const flush = () => new Promise((r) => setImmediate(r));

test('calls the function once per interval', async () => {
	let calls = 0;
	const stop = startPolling(() => void calls++, 1000);
	for (let i = 0; i < 3; i++) {
		mock.timers.tick(1000);
		await flush();
	}
	assert.equal(calls, 3);
	stop();
});

test('never overlaps: a slow call makes the following ticks skip', async () => {
	let started = 0;
	let release!: () => void;
	const stop = startPolling(
		() => {
			started++;
			return new Promise<void>((r) => (release = r));
		},
		1000
	);
	mock.timers.tick(1000);
	mock.timers.tick(1000);
	mock.timers.tick(1000);
	await flush();
	assert.equal(started, 1, 'ticks during a running call are skipped');

	release();
	await flush();
	mock.timers.tick(1000);
	await flush();
	assert.equal(started, 2, 'polling resumes once the call finished');
	stop();
});

test('a failing call does not stop the polling', async () => {
	let calls = 0;
	const logged = mock.method(console, 'error', () => {});
	const stop = startPolling(async () => {
		calls++;
		if (calls === 1) throw new Error('boom');
	}, 1000);
	mock.timers.tick(1000);
	await flush();
	mock.timers.tick(1000);
	await flush();
	assert.equal(calls, 2, 'the tick after a failure still runs');
	assert.equal(logged.mock.callCount(), 1, 'the failure is logged once, not left unhandled');
	logged.mock.restore();
	stop();
});

test('pauses while the tab is hidden and refreshes at once when it is visible again', async () => {
	let calls = 0;
	const stop = startPolling(() => void calls++, 1000);
	hidden = true;
	mock.timers.tick(5000);
	await flush();
	assert.equal(calls, 0, 'nothing while hidden');

	hidden = false;
	listeners.forEach((l) => l());
	await flush();
	assert.equal(calls, 1, 'an immediate refresh when the tab comes back');
	stop();
});

test('stop() ends the polling and removes the visibility listener', async () => {
	let calls = 0;
	const stop = startPolling(() => void calls++, 1000);
	stop();
	mock.timers.tick(5000);
	await flush();
	assert.equal(calls, 0);
	assert.equal(listeners.length, 0);
});
