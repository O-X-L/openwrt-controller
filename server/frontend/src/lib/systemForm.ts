// The group's system settings as a form: every setting is either inherited
// (shown as what it resolves to) or overridden here. Pure - unit-tested.

import type { EffectiveSystemSettings, SystemSettings } from './types.ts';

/** One setting: `on` = overridden in this group, `value` = what is shown/edited. */
export interface Ovr<T> {
	on: boolean;
	value: T;
}

export interface SystemForm {
	timezone: Ovr<{ name: string; posix: string }>; // zonename + POSIX string go together
	timeservers: Ovr<string>; // one server per line
	requireConsoleLogin: Ovr<boolean>;
	syslogForwarding: Ovr<boolean>;
	syslogServer: Ovr<string>;
	syslogPort: Ovr<number>;
	syslogProtocol: Ovr<string>;
	syslogPrefix: Ovr<string>;
	syslogTcpTrailerNull: Ovr<boolean>;
	logLevelKernel: Ovr<number>;
	logLevelCron: Ovr<number>;
	urandomSeedFile: Ovr<string>;
}

const ovr = <T>(raw: unknown, effective: T, map: (v: T) => T = (v) => v): Ovr<T> => ({
	on: raw !== null && raw !== undefined,
	value: map(effective)
});

export function parseList(text: string): string[] {
	return text
		.split(/[\s,]+/)
		.map((s) => s.trim())
		.filter(Boolean);
}

export function systemFormFrom(raw: SystemSettings, eff: EffectiveSystemSettings): SystemForm {
	return {
		timezone: {
			on: raw.timezone != null || raw.timezone_name != null,
			value: { name: eff.timezone_name, posix: eff.timezone }
		},
		timeservers: ovr(raw.timeservers, eff.timeservers.join('\n')),
		requireConsoleLogin: ovr(raw.require_console_login, eff.require_console_login),
		syslogForwarding: ovr(raw.syslog_forwarding, eff.syslog_forwarding),
		syslogServer: ovr(raw.syslog_server_ip, eff.syslog_server_ip),
		syslogPort: ovr(raw.syslog_server_port, eff.syslog_server_port),
		syslogProtocol: ovr(raw.syslog_protocol, eff.syslog_protocol),
		syslogPrefix: ovr(raw.syslog_prefix, eff.syslog_prefix),
		syslogTcpTrailerNull: ovr(raw.syslog_tcp_trailer_null, eff.syslog_tcp_trailer_null),
		logLevelKernel: ovr(raw.log_level_kernel, eff.log_level_kernel),
		logLevelCron: ovr(raw.log_level_cron, eff.log_level_cron),
		urandomSeedFile: ovr(raw.urandom_seed_file, eff.urandom_seed_file)
	};
}

/** The PUT body: an overridden setting carries its value, an inherited one is null. */
export function systemPayload(f: SystemForm): Omit<SystemSettings, 'group_id'> {
	const v = <T>(o: Ovr<T>): T | null => (o.on ? o.value : null);
	return {
		timezone: f.timezone.on ? f.timezone.value.posix : null,
		timezone_name: f.timezone.on ? f.timezone.value.name : null,
		urandom_seed_file: v(f.urandomSeedFile),
		require_console_login: v(f.requireConsoleLogin),
		syslog_forwarding: v(f.syslogForwarding),
		syslog_protocol: v(f.syslogProtocol),
		syslog_server_ip: v(f.syslogServer),
		syslog_server_port: f.syslogPort.on ? Number(f.syslogPort.value) : null,
		syslog_prefix: v(f.syslogPrefix),
		syslog_tcp_trailer_null: v(f.syslogTcpTrailerNull),
		log_level_kernel: f.logLevelKernel.on ? Number(f.logLevelKernel.value) : null,
		log_level_cron: f.logLevelCron.on ? Number(f.logLevelCron.value) : null,
		timeservers: f.timeservers.on ? parseList(f.timeservers.value) : null
	};
}

const HOSTNAME = /^(?=.{1,253}$)([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$/;
const IPV6 = /^[0-9a-fA-F:]+$/;

function validHost(s: string): boolean {
	return HOSTNAME.test(s) || (s.includes(':') && IPV6.test(s));
}

const whole = (n: number, min: number, max: number) => Number.isInteger(Number(n)) && Number(n) >= min && Number(n) <= max;

/** What the server would reject, in words - one message per problem, '' list when fine. */
export function validateSystem(f: SystemForm): string[] {
	const errors: string[] = [];
	if (f.timezone.on && (!f.timezone.value.name.trim() || !f.timezone.value.posix.trim())) {
		errors.push('The time zone needs a name and a POSIX string.');
	}
	if (f.timeservers.on) {
		for (const s of parseList(f.timeservers.value)) {
			if (!HOSTNAME.test(s)) errors.push(`"${s}" is not a valid time server host name.`);
		}
	}
	if (f.syslogForwarding.value) {
		if (!f.syslogServer.value.trim()) errors.push('Syslog forwarding needs a server.');
	}
	if (f.syslogServer.on && f.syslogServer.value.trim() && !validHost(f.syslogServer.value.trim())) {
		errors.push('The syslog server must be an IP address or a host name.');
	}
	if (f.syslogPort.on && !whole(f.syslogPort.value, 1, 65535)) errors.push('The syslog port must be 1 to 65535.');
	if (f.logLevelKernel.on && !whole(f.logLevelKernel.value, 1, 8)) errors.push('The kernel log level must be 1 to 8.');
	if (f.logLevelCron.on && !whole(f.logLevelCron.value, 4, 9)) errors.push('The cron log level must be 4 to 9.');
	for (const o of [f.timezone.value.name, f.timezone.value.posix, f.syslogPrefix.value, f.urandomSeedFile.value]) {
		if (/[\u0000-\u001f\u007f]/.test(o)) {
			errors.push('Text values must not contain line breaks or control characters.');
			break;
		}
	}
	return errors;
}
