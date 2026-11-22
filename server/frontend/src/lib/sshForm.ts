// The group's SSH (dropbear) settings as a form, in systemForm's shape: every
// setting is either inherited (shown as what it resolves to) or overridden
// here. Pure - unit-tested.

import type { Ovr } from './systemForm.ts';
import type { EffectiveSSHSettings, SSHSettings } from './types.ts';

export interface SSHForm {
	enabled: Ovr<boolean>;
	port: Ovr<number>;
	passwordAuth: Ovr<boolean>;
	rootPasswordAuth: Ovr<boolean>;
	authorizedKeys: Ovr<string>; // one key per line
}

const ovr = <T>(raw: unknown, value: T): Ovr<T> => ({ on: raw !== null && raw !== undefined, value });

export function sshFormFrom(raw: SSHSettings, eff: EffectiveSSHSettings): SSHForm {
	return {
		enabled: ovr(raw.enabled, eff.enabled),
		port: ovr(raw.port, eff.port),
		passwordAuth: ovr(raw.password_auth, eff.password_auth),
		rootPasswordAuth: ovr(raw.root_password_auth, eff.root_password_auth),
		authorizedKeys: ovr(raw.authorized_keys, (eff.authorized_keys ?? []).join('\n'))
	};
}

/** One key per non-empty line, trimmed. */
export function parseKeys(text: string): string[] {
	return text
		.split('\n')
		.map((s) => s.trim())
		.filter(Boolean);
}

/** The PUT body: an overridden setting carries its value, an inherited one is null. */
export function sshPayload(f: SSHForm): Omit<SSHSettings, 'group_id'> {
	const v = <T>(o: Ovr<T>): T | null => (o.on ? o.value : null);
	return {
		enabled: v(f.enabled),
		port: f.port.on ? Number(f.port.value) : null,
		password_auth: v(f.passwordAuth),
		root_password_auth: v(f.rootPasswordAuth),
		authorized_keys: f.authorizedKeys.on ? parseKeys(f.authorizedKeys.value) : null
	};
}

// Mirrors the server's authorizedKeyPattern (settings/device_ssh.go).
const KEY =
	/^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521)|sk-ssh-ed25519@openssh\.com|sk-ecdsa-sha2-nistp256@openssh\.com) [A-Za-z0-9+/]+={0,3}( [^\u0000-\u001f\u007f]*)?$/;
const MAX_KEYS = 100;
const MAX_KEY_LEN = 4096;

/** What the server would reject, in words - one message per problem, an empty list when fine. */
export function validateSSH(f: SSHForm, inheritedKeys: string[] | null): string[] {
	const errors: string[] = [];
	if (f.port.on && !(Number.isInteger(Number(f.port.value)) && f.port.value >= 1 && f.port.value <= 65535)) {
		errors.push('The SSH port must be 1 to 65535.');
	}
	if (f.authorizedKeys.on) {
		const keys = parseKeys(f.authorizedKeys.value);
		if (keys.length > MAX_KEYS) errors.push(`At most ${MAX_KEYS} keys.`);
		for (const k of keys) {
			if (k.length > MAX_KEY_LEN || !KEY.test(k)) {
				errors.push(`Not a public key ("ssh-ed25519 AAAA… comment"): ${k.length > 40 ? k.slice(0, 40) + '…' : k}`);
			}
		}
	}
	if (lockedOut(f, inheritedKeys)) {
		errors.push('Password logins are off and no keys are set - nobody could log in over SSH.');
	}
	return errors;
}

/** The keys the device ends up with: null when the file is not managed. */
export function effectiveKeys(f: SSHForm, inheritedKeys: string[] | null): string[] | null {
	return f.authorizedKeys.on ? parseKeys(f.authorizedKeys.value) : inheritedKeys;
}

/** The server refuses to apply this (deviceconfig.checkSSHSettings). */
function lockedOut(f: SSHForm, inheritedKeys: string[] | null): boolean {
	const keys = effectiveKeys(f, inheritedKeys);
	return f.enabled.value && !f.passwordAuth.value && keys !== null && keys.length === 0;
}

/** Key-only logins while the file is not managed: only keys added on the device by hand work. */
export function relyingOnUnmanagedKeys(f: SSHForm, inheritedKeys: string[] | null): boolean {
	return f.enabled.value && !f.passwordAuth.value && effectiveKeys(f, inheritedKeys) === null;
}
