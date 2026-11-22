import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseKeys, relyingOnUnmanagedKeys, sshFormFrom, sshPayload, validateSSH } from './sshForm.ts';
import type { EffectiveSSHSettings, SSHSettings } from './types.ts';

const KEY = 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl admin@example';

const eff = (keys: string[] | null = null): EffectiveSSHSettings => ({
	enabled: true,
	port: 22,
	password_auth: true,
	root_password_auth: true,
	authorized_keys: keys
});
const nothing = (): SSHSettings => ({
	group_id: 1,
	enabled: null,
	port: null,
	password_auth: null,
	root_password_auth: null,
	authorized_keys: null
});

test('a group without overrides inherits everything and sends only nulls', () => {
	const form = sshFormFrom(nothing(), eff());
	assert.ok(Object.values(form).every((o) => !o.on));
	assert.deepEqual(sshPayload(form), {
		enabled: null,
		port: null,
		password_auth: null,
		root_password_auth: null,
		authorized_keys: null
	});
	assert.deepEqual(validateSSH(form, null), []);
});

test('overridden settings are sent, the key list one key per line', () => {
	const form = sshFormFrom({ ...nothing(), port: 2222, authorized_keys: [KEY] }, { ...eff([KEY]), port: 2222 });
	assert.ok(form.port.on && form.authorizedKeys.on);
	form.authorizedKeys.value = `${KEY}\n\n  ${KEY.replace('admin', 'other')}  \n`;
	const p = sshPayload(form);
	assert.equal(p.port, 2222);
	assert.deepEqual(p.authorized_keys, [KEY, KEY.replace('admin', 'other')]);
});

test('an overridden but empty key list is sent as [] (managed, no keys), not null', () => {
	const form = sshFormFrom(nothing(), eff());
	form.authorizedKeys.on = true;
	form.authorizedKeys.value = '';
	assert.deepEqual(sshPayload(form).authorized_keys, []);
});

test('validation: port range and key format', () => {
	const form = sshFormFrom(nothing(), eff());
	form.port.on = true;
	form.port.value = 0;
	form.authorizedKeys.on = true;
	form.authorizedKeys.value = `${KEY}\nnot-a-key`;
	const errors = validateSSH(form, null);
	assert.equal(errors.length, 2);
	assert.match(errors[0], /port/);
	assert.match(errors[1], /not-a-key/);
});

test('password logins off with a managed, empty key list is refused', () => {
	const form = sshFormFrom(nothing(), eff());
	form.passwordAuth.on = true;
	form.passwordAuth.value = false;
	form.authorizedKeys.on = true;
	form.authorizedKeys.value = '';
	assert.match(validateSSH(form, null).join(), /nobody could log in/);

	// inherited empty list: same
	const inherited = sshFormFrom(nothing(), eff([]));
	inherited.passwordAuth.on = true;
	inherited.passwordAuth.value = false;
	assert.match(validateSSH(inherited, []).join(), /nobody could log in/);

	// switched off entirely: fine
	form.enabled.on = true;
	form.enabled.value = false;
	assert.deepEqual(validateSSH(form, null), []);
});

test('password logins off without a managed key list is allowed but flagged', () => {
	const form = sshFormFrom(nothing(), eff());
	form.passwordAuth.on = true;
	form.passwordAuth.value = false;
	assert.deepEqual(validateSSH(form, null), []);
	assert.ok(relyingOnUnmanagedKeys(form, null));
	assert.ok(!relyingOnUnmanagedKeys(form, [KEY]));
});

test('parseKeys drops blank lines and surrounding spaces', () => {
	assert.deepEqual(parseKeys(`  ${KEY}\n\n\t\n`), [KEY]);
});
