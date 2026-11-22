// Common time zones with the POSIX TZ string OpenWrt wants next to the
// zone's name (system.@system[0].timezone / .zonename). Anything not in the
// list can still be entered by hand.

export interface TimeZone {
	name: string;
	posix: string;
}

export const TIME_ZONES: TimeZone[] = [
	{ name: 'UTC', posix: 'UTC' },
	{ name: 'Europe/London', posix: 'GMT0BST,M3.5.0/1,M10.5.0' },
	{ name: 'Europe/Dublin', posix: 'GMT0IST,M3.5.0/1,M10.5.0' },
	{ name: 'Europe/Lisbon', posix: 'WET0WEST,M3.5.0/1,M10.5.0' },
	{ name: 'Europe/Berlin', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Vienna', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Zurich', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Paris', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Madrid', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Rome', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Amsterdam', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Brussels', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Prague', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Warsaw', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Stockholm', posix: 'CET-1CEST,M3.5.0,M10.5.0/3' },
	{ name: 'Europe/Athens', posix: 'EET-2EEST,M3.5.0/3,M10.5.0/4' },
	{ name: 'Europe/Helsinki', posix: 'EET-2EEST,M3.5.0/3,M10.5.0/4' },
	{ name: 'Europe/Istanbul', posix: '<+03>-3' },
	{ name: 'Europe/Moscow', posix: 'MSK-3' },
	{ name: 'America/New_York', posix: 'EST5EDT,M3.2.0,M11.1.0' },
	{ name: 'America/Chicago', posix: 'CST6CDT,M3.2.0,M11.1.0' },
	{ name: 'America/Denver', posix: 'MST7MDT,M3.2.0,M11.1.0' },
	{ name: 'America/Los_Angeles', posix: 'PST8PDT,M3.2.0,M11.1.0' },
	{ name: 'Asia/Dubai', posix: '<+04>-4' },
	{ name: 'Asia/Kolkata', posix: 'IST-5:30' },
	{ name: 'Asia/Shanghai', posix: 'CST-8' },
	{ name: 'Asia/Tokyo', posix: 'JST-9' },
	{ name: 'Australia/Sydney', posix: 'AEST-10AEDT,M10.1.0,M4.1.0/3' }
];

/** The zone matching both name and POSIX string, or undefined (a custom one). */
export function findTimeZone(name: string, posix: string): TimeZone | undefined {
	return TIME_ZONES.find((z) => z.name === name && z.posix === posix);
}
