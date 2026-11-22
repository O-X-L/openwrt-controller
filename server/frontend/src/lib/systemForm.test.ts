import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseList, systemFormFrom, systemPayload, validateSystem } from './systemForm.ts';
import type { EffectiveSystemSettings, SystemSettings } from './types.ts';

const eff: EffectiveSystemSettings = {
	timezone: 'UTC',
	timezone_name: 'UTC',
	urandom_seed_file: '0',
	require_console_login: false,
	syslog_forwarding: false,
	syslog_protocol: 'udp',
	syslog_server_ip: '',
	syslog_server_port: 514,
	syslog_prefix: '',
	syslog_tcp_trailer_null: false,
	log_level_kernel: 8,
	log_level_cron: 7,
	timeservers: ['0.openwrt.pool.ntp.org', '1.openwrt.pool.ntp.org']
};
const nothing = (): SystemSettings => ({
	group_id: 1,
	timezone: null,
	timezone_name: null,
	urandom_seed_file: null,
	require_console_login: null,
	syslog_forwarding: null,
	syslog_protocol: null,
	syslog_server_ip: null,
	syslog_server_port: null,
	syslog_prefix: null,
	syslog_tcp_trailer_null: null,
	log_level_kernel: null,
	log_level_cron: null,
	timeservers: null
});

test('a group without overrides inherits everything and sends only nulls', () => {
	const form = systemFormFrom(nothing(), eff);
	assert.ok(Object.values(form).every((o) => !o.on));
	assert.equal(form.syslogPort.value, 514); // shows what it resolves to
	assert.ok(Object.values(systemPayload(form)).every((v) => v === null));
});

test('an overridden setting is sent with its value, the others stay null', () => {
	const raw = { ...nothing(), timezone: 'CET-1CEST,M3.5.0,M10.5.0/3', timezone_name: 'Europe/Berlin', timeservers: ['a.example'] };
	const form = systemFormFrom(raw, { ...eff, timezone: raw.timezone!, timezone_name: raw.timezone_name!, timeservers: ['a.example'] });
	assert.ok(form.timezone.on && form.timeservers.on && !form.syslogPort.on);
	form.timeservers.value = 'ntp1.example.com\nntp2.example.com, ntp3.example.com';
	const p = systemPayload(form);
	assert.equal(p.timezone_name, 'Europe/Berlin');
	assert.deepEqual(p.timeservers, ['ntp1.example.com', 'ntp2.example.com', 'ntp3.example.com']);
	assert.equal(p.syslog_server_port, null);
});

test('an overridden empty time server list is an override, not an inherit', () => {
	const form = systemFormFrom({ ...nothing(), timeservers: [] }, { ...eff, timeservers: [] });
	assert.equal(form.timeservers.on, true);
	assert.deepEqual(systemPayload(form).timeservers, []);
});

test('numbers typed into inputs are sent as numbers', () => {
	const form = systemFormFrom(nothing(), eff);
	form.syslogPort = { on: true, value: '1514' as unknown as number };
	assert.equal(systemPayload(form).syslog_server_port, 1514);
});

test('parseList splits on lines, commas and spaces', () => {
	assert.deepEqual(parseList(' a\nb,c  d,, '), ['a', 'b', 'c', 'd']);
	assert.deepEqual(parseList(''), []);
});

test('validation: syslog forwarding needs a server, ranges and hosts are checked', () => {
	const form = systemFormFrom(nothing(), eff);
	assert.deepEqual(validateSystem(form), []);

	form.syslogForwarding = { on: true, value: true };
	assert.match(validateSystem(form).join(), /needs a server/);
	form.syslogServer = { on: true, value: '10.0.0.5' };
	assert.deepEqual(validateSystem(form), []);
	form.syslogServer.value = 'logs.example.com';
	assert.deepEqual(validateSystem(form), []);
	form.syslogServer.value = 'not a host!';
	assert.match(validateSystem(form).join(), /IP address or a host name/);
	form.syslogServer.value = 'fe80::1';
	assert.deepEqual(validateSystem(form), []);

	form.syslogPort = { on: true, value: 70000 };
	form.logLevelKernel = { on: true, value: 9 };
	form.logLevelCron = { on: true, value: 3 };
	const msgs = validateSystem(form).join('|');
	assert.match(msgs, /port/);
	assert.match(msgs, /kernel/);
	assert.match(msgs, /cron/);
});

test('validation: bad time servers and control characters', () => {
	const form = systemFormFrom(nothing(), eff);
	form.timeservers = { on: true, value: 'good.example.com\nbad_host!' };
	assert.match(validateSystem(form).join(), /bad_host!/);
	const f2 = systemFormFrom(nothing(), eff);
	f2.syslogPrefix = { on: true, value: 'a\nb' };
	assert.match(validateSystem(f2).join(), /control characters/);
});
