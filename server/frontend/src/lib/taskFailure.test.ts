import { test } from 'node:test';
import assert from 'node:assert/strict';
import { describeFailure, describeConfigDetails, describeUpgradeDetails, isFailedStatus } from './taskFailure.ts';

const events = (...e: object[]) => JSON.stringify(e);
const cfg = (status: string, ...e: object[]) => ({ status, kind: 'config', events: events(...e) });

test('every failure status is a failure, the others are not', () => {
	for (const s of ['failed', 'failed_rolled_back', 'timed_out']) assert.equal(isFailedStatus(s), true, s);
	for (const s of ['queued', 'dispatched', 'started', 'verifying', 'finished']) assert.equal(isFailedStatus(s), false, s);
});

test('a task that did not fail has no failure info', () => {
	assert.equal(describeFailure(cfg('finished', { id: 'a', event: 'end' })), null);
	assert.equal(describeFailure(cfg('started', { id: 'a', event: 'start' })), null);
});

test('a verification failure that was rolled back names the step and shows every output', () => {
	const info = describeFailure(
		cfg(
			'failed_rolled_back',
			{ id: 'a', event: 'start' },
			{ id: 'a', event: 'apply', changed: ['/etc/config/network'] },
			{
				id: 'a',
				event: 'end',
				rollback_success: true,
				result_apply: ['network restarted\n'],
				result_verify: ['controller 10.0.0.1 unreachable\n'],
				result_rollback: ['network restarted\n'],
				changed: ['/etc/config/network']
			}
		)
	);
	assert.ok(info);
	assert.match(info.headline, /^Verification failed/);
	assert.match(info.headline, /previous config was restored/);
	const byTitle = Object.fromEntries(info.sections.map((s) => [s.title, s.lines]));
	assert.deepEqual(byTitle['Verify commands & output'], ['controller 10.0.0.1 unreachable']);
	assert.deepEqual(byTitle['Apply commands & output'], ['network restarted']);
	assert.deepEqual(byTitle['Files changed'], ['/etc/config/network']);
	assert.ok(byTitle['Rollback commands & output']);
});

test('an apply failure (no verify output) is reported as such', () => {
	const info = describeFailure(
		cfg('failed_rolled_back', {
			id: 'a',
			event: 'end',
			rollback_success: true,
			result_apply: ['/etc/init.d/system reload', 'wifi: not found'],
			result_rollback: ['ok']
		})
	);
	assert.ok(info);
	assert.match(info.headline, /^Applying the config failed/);
	assert.ok(info.sections.some((s) => s.title === 'Apply commands & output' && s.lines.includes('wifi: not found')));
	assert.ok(!info.sections.some((s) => s.title === 'Verify commands & output'));
});

test('a failed rollback is called out as dangerous', () => {
	const info = describeFailure(
		cfg('failed', { id: 'a', event: 'end', rollback_success: false, result_apply: ['boom'] })
	);
	assert.ok(info);
	assert.match(info.headline, /rollback failed too/);
	assert.match(info.headline, /inconsistent/);
});

test('an update the device rejected shows the reason', () => {
	const info = describeFailure(cfg('failed', { id: 'a', event: 'end', error: 'Update locked: another update is running' }));
	assert.ok(info);
	assert.equal(info.headline, 'The device rejected the update: Update locked: another update is running');
	assert.deepEqual(info.sections, []);
});

test('a failed update without any report says it may not have been delivered', () => {
	const info = describeFailure({ status: 'failed', kind: 'config', events: '[]' });
	assert.ok(info);
	assert.match(info.headline, /may not have been delivered/);
});

test('a timeout names the last step the device reported', () => {
	const info = describeFailure(cfg('timed_out', { id: 'a', event: 'start' }, { id: 'a', event: 'apply' }));
	assert.ok(info);
	assert.match(info.headline, /after "apply"/);
	assert.match(describeFailure({ status: 'timed_out', kind: 'config', events: '[]' })!.headline, /never reported back/);
});

test('a failed generic task shows the exit code and the output', () => {
	const info = describeFailure({
		status: 'failed',
		kind: 'generic',
		events: events({ id: 'g', trigger: 'start' }, { id: 'g', trigger: 'end', rc: 127, result: 'sh: foo: not found\n' })
	});
	assert.ok(info);
	assert.equal(info.headline, 'The command exited with code 127.');
	assert.deepEqual(info.sections, [{ title: 'Output', lines: ['sh: foo: not found'] }]);
});

test('a successful config task surfaces its changed files and output', () => {
	const sections = describeConfigDetails(
		cfg('finished', {
			id: 'a',
			event: 'end',
			result_apply: ['/etc/init.d/system reload', ' > ok'],
			result_verify: [' > controller: 10.0.0.1'],
			changed: ['/etc/config/wireless']
		})
	);
	const byTitle = Object.fromEntries(sections.map((s) => [s.title, s.lines]));
	assert.deepEqual(byTitle['Files changed'], ['/etc/config/wireless']);
	assert.deepEqual(byTitle['Apply commands & output'], ['/etc/init.d/system reload', ' > ok']);
	assert.deepEqual(byTitle['Verify commands & output'], [' > controller: 10.0.0.1']);
	assert.ok(!byTitle['Rollback commands & output']);
});

test('the pre-update warning from the start event is surfaced', () => {
	const sections = describeConfigDetails(
		cfg('finished', { id: 'a', event: 'start', error: 'Pre-update verification failed' }, { id: 'a', event: 'end', changed: ['/etc/config/wireless'] })
	);
	const byTitle = Object.fromEntries(sections.map((s) => [s.title, s.lines]));
	assert.deepEqual(byTitle['Warning'], ['Pre-update verification failed']);
	assert.deepEqual(byTitle['Files changed'], ['/etc/config/wireless']);
});

test('a config task with nothing to show yields no details', () => {
	// no change: the agent's end event carries no output
	assert.deepEqual(describeConfigDetails(cfg('finished', { id: 'a', event: 'end' })), []);
	// non-config tasks have no config details
	assert.deepEqual(describeConfigDetails({ kind: 'generic', events: events({ id: 'g', trigger: 'end', rc: 0 }) }), []);
	assert.deepEqual(describeConfigDetails({ kind: 'config', events: 'not json' }), []);
});

test('malformed events never throw', () => {
	for (const raw of ['', 'not json', '{}', 'null', '[1, "x", null]']) {
		assert.doesNotThrow(() => describeFailure({ status: 'failed', kind: 'config', events: raw }), raw);
	}
	// "empty" lists the agent encodes as objects are treated as none
	const info = describeFailure(cfg('failed', { id: 'a', event: 'end', rollback_success: false, result_apply: {}, result_verify: {} }));
	assert.ok(info);
	assert.deepEqual(info.sections, []);
});

const upg = (status: string, ...e: object[]) => ({ status, kind: 'system_upgrade', events: events(...e) });

test('a failed system_upgrade names the refusal reason and shows the compat output', () => {
	const info = describeFailure(
		upg(
			'failed',
			{ id: 'u', event: 'rcv' },
			{ id: 'u', event: 'start' },
			{ id: 'u', event: 'compat', result: 'Image checksum verified' },
			{ id: 'u', event: 'apply', error: 'image incompatible or config cannot be preserved: the config is not compatible' }
		)
	)!;
	assert.match(info.headline, /refused the upgrade/);
	assert.match(info.headline, /config cannot be preserved/);
	const byTitle = Object.fromEntries(info.sections.map((s) => [s.title, s.lines]));
	assert.ok(byTitle['Error']);
	assert.ok(byTitle['Compatibility check (sysupgrade -T)']);
});

test('a system_upgrade without an explicit error gets a generic failure headline', () => {
	const info = describeFailure(upg('failed', { id: 'u', event: 'start' }))!;
	assert.equal(info.headline, 'The upgrade failed.');
});

test('a system_upgrade surfaces its pre-flight/verify/compat progress whatever the status', () => {
	const sections = describeUpgradeDetails(
		upg(
			'finished',
			{ id: 'u', event: 'preflight', result: 'ok' },
			{ id: 'u', event: 'verify', result: 'sha256=deadbeef' },
			{ id: 'u', event: 'compat', result: 'Image checksum verified' }
		)
	);
	assert.deepEqual(
		sections.map((s) => s.title),
		['Pre-flight', 'Verify', 'Compatibility check (sysupgrade -T)']
	);
	assert.deepEqual(describeUpgradeDetails(cfg('finished', { id: 'a', event: 'end' })), []);
});
