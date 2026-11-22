// The group's wireless settings as a form: radio settings are each inherited
// or overridden (like the system settings), the SSID list is inherited as a
// whole or replaced as a whole. Pure - unit-tested.

import type { Ovr } from './systemForm.ts';
import type { EffectiveWirelessSettings, Wifi, WirelessSettings } from './types.ts';

export type Band = '2g' | '5g' | '6g';
export const BANDS: Band[] = ['2g', '5g', '6g'];
export const BAND_LABELS: Record<Band, string> = {
	'2g': '2.4 GHz',
	'5g': '5 GHz',
	'6g': '6 GHz'
};

/** The channel numbers the controller accepts per band. */
export const CHANNEL_RANGE: Record<Band, [number, number]> = {
	'2g': [1, 14],
	'5g': [32, 177],
	'6g': [1, 233]
};

/** Channel width / standard choices per band; '' leaves it to the device. */
export const HT_MODES: Record<Band, string[]> = {
	'2g': ['', 'HT20', 'HT40'],
	'5g': ['', 'HT20', 'HT40', 'VHT20', 'VHT40', 'VHT80', 'VHT160', 'HE20', 'HE40', 'HE80', 'HE160'],
	'6g': ['', 'HE20', 'HE40', 'HE80', 'HE160']
};

export const ENCRYPTIONS: { value: string; label: string }[] = [
	{ value: 'sae-mixed', label: 'WPA2/WPA3 (mixed, recommended)' },
	{ value: 'sae', label: 'WPA3 only' },
	{ value: 'psk2', label: 'WPA2 only' },
	{ value: 'psk-mixed', label: 'WPA/WPA2 (mixed, legacy)' },
	{ value: 'psk', label: 'WPA only (legacy)' },
	{ value: 'none', label: 'Open (no encryption)' }
];

/** Usteer's tuning values (the controller's limits; 0 switches that kind of steering off where noted). */
export type UsteerKey = 'loadBalancing' | 'bandSteering' | 'roamScan' | 'roamTrigger' | 'signalDiff';
export const USTEER_FIELDS: {
	key: UsteerKey;
	api:
		| 'usteer_load_balancing_threshold'
		| 'usteer_band_steering_threshold'
		| 'usteer_roam_scan_snr'
		| 'usteer_roam_trigger_snr'
		| 'usteer_signal_diff_threshold';
	label: string;
	hint: string;
	min: number;
	max: number;
}[] = [
	{
		key: 'loadBalancing',
		api: 'usteer_load_balancing_threshold',
		label: 'Load balancing threshold',
		min: 0,
		max: 100,
		hint: 'Clients more on this access point than on another before clients are moved over. 0 = off.'
	},
	{
		key: 'bandSteering',
		api: 'usteer_band_steering_threshold',
		label: 'Band steering threshold',
		min: 0,
		max: 100,
		hint: 'Clients more on 2.4 GHz than on 5 GHz before capable clients are moved to 5 GHz. 0 = off.'
	},
	{
		key: 'roamScan',
		api: 'usteer_roam_scan_snr',
		label: 'Roam scan signal (dBm)',
		min: -120,
		max: 100,
		hint: 'Below this signal a client is asked to look for a better access point (e.g. -65). 0 = off.'
	},
	{
		key: 'roamTrigger',
		api: 'usteer_roam_trigger_snr',
		label: 'Roam trigger signal (dBm)',
		min: -120,
		max: 100,
		hint: 'Below this signal a client is moved to a better access point (e.g. -75). 0 = off.'
	},
	{
		key: 'signalDiff',
		api: 'usteer_signal_diff_threshold',
		label: 'Signal difference (dB)',
		min: 0,
		max: 100,
		hint: 'How much better another access point must be heard before a client is moved there. 0 = off.'
	}
];

export interface BandForm {
	disabled: Ovr<boolean>;
	htMode: Ovr<string>;
	channels: Ovr<string>; // "1, 6, 11"; empty = automatic
}

export interface WifiForm {
	uid: string;
	ssid: string;
	encryption: string;
	key: string;
	hidden: boolean;
	isolate: boolean;
	usteer: boolean; // takes part in client steering between access points
	bands: Record<Band, boolean>;
	untagged: boolean;
	vlanUid: string;
	macFilterType: 'disable' | 'allow' | 'deny';
	macList: string; // one address per line
}

export interface WirelessForm {
	countryCode: Ovr<string>;
	logLevel: Ovr<number>;
	bands: Record<Band, BandForm>;
	usteerEnabled: Ovr<boolean>;
	usteer: Record<UsteerKey, Ovr<number>>;
	overrideWifis: boolean;
	wifis: WifiForm[];
}

const ovr = <T>(raw: unknown, value: T): Ovr<T> => ({
	on: raw !== null && raw !== undefined,
	value
});

export function newUid(): string {
	const b = new Uint8Array(3);
	crypto.getRandomValues(b);
	return Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
}

export function newWifi(): WifiForm {
	return {
		uid: newUid(),
		ssid: '',
		encryption: 'sae-mixed',
		key: '',
		hidden: false,
		isolate: true,
		usteer: true,
		bands: { '2g': true, '5g': true, '6g': true },
		untagged: true,
		vlanUid: '',
		macFilterType: 'disable',
		macList: ''
	};
}

/** A stored SSID with every unset field at its documented fallback. */
export function wifiFormFrom(w: Wifi): WifiForm {
	const type = w.mac_filter_type === 'allow' || w.mac_filter_type === 'deny' ? w.mac_filter_type : 'disable';
	return {
		uid: w.uid,
		ssid: w.ssid,
		// "psk3" is what an earlier version stored; the server treats it as the default
		encryption: !w.encryption || w.encryption === 'psk3' ? 'sae-mixed' : w.encryption,
		key: w.key ?? '',
		hidden: w.hidden ?? false,
		isolate: w.isolate ?? true,
		usteer: w.usteer ?? true,
		bands: {
			'2g': w.wifi_2g ?? true,
			'5g': w.wifi_5g ?? true,
			'6g': w.wifi_6g ?? true
		},
		untagged: w.network_untagged ?? false,
		vlanUid: w.network_vlan_uid ?? '',
		macFilterType: type,
		macList: (w.mac_filter_list ?? []).join('\n')
	};
}

type BandKey = 'wifi_2g' | 'wifi_5g' | 'wifi_6g';

export function wirelessFormFrom(raw: WirelessSettings, eff: EffectiveWirelessSettings): WirelessForm {
	const band = (b: Band): BandForm => {
		const k = `wifi_${b}` as BandKey;
		return {
			disabled: ovr(raw[`${k}_disabled`], eff[`${k}_disabled`]),
			htMode: ovr(raw[`${k}_ht_mode`], eff[`${k}_ht_mode`]),
			channels: ovr(raw[`${k}_channels`], (eff[`${k}_channels`] ?? []).join(', '))
		};
	};
	return {
		countryCode: ovr(raw.country_code, eff.country_code),
		logLevel: ovr(raw.log_level, eff.log_level),
		bands: { '2g': band('2g'), '5g': band('5g'), '6g': band('6g') },
		usteerEnabled: ovr(raw.usteer_enabled, eff.usteer_enabled),
		usteer: Object.fromEntries(USTEER_FIELDS.map((u) => [u.key, ovr(raw[u.api], eff[u.api])])) as Record<
			UsteerKey,
			Ovr<number>
		>,
		overrideWifis: raw.wifis != null,
		wifis: (eff.wifis ?? []).map(wifiFormFrom)
	};
}

export function parseChannels(text: string): number[] {
	return text
		.split(/[\s,]+/)
		.filter(Boolean)
		.map(Number);
}

export function parseMacs(text: string): string[] {
	return text
		.split(/[\s,]+/)
		.map((s) => s.trim().toLowerCase())
		.filter(Boolean);
}

function wifiPayload(w: WifiForm): Wifi {
	return {
		uid: w.uid,
		wifi_2g: w.bands['2g'],
		wifi_5g: w.bands['5g'],
		wifi_6g: w.bands['6g'],
		network_untagged: w.untagged,
		network_vlan_uid: w.untagged ? null : w.vlanUid,
		isolate: w.isolate,
		usteer: w.usteer,
		ssid: w.ssid,
		hidden: w.hidden,
		encryption: w.encryption,
		key: w.encryption === 'none' ? '' : w.key,
		mac_filter_type: w.macFilterType,
		mac_filter_list: w.macFilterType === 'disable' ? null : parseMacs(w.macList)
	};
}

/** The PUT body: an overridden setting carries its value, an inherited one is null. */
export function wirelessPayload(f: WirelessForm): Omit<WirelessSettings, 'group_id'> {
	const v = <T>(o: Ovr<T>): T | null => (o.on ? o.value : null);
	const b = (band: Band) => f.bands[band];
	return {
		country_code: v(f.countryCode),
		log_level: f.logLevel.on ? Number(f.logLevel.value) : null,
		wifi_2g_disabled: v(b('2g').disabled),
		wifi_2g_ht_mode: v(b('2g').htMode),
		wifi_2g_channels: b('2g').channels.on ? parseChannels(b('2g').channels.value) : null,
		wifi_5g_disabled: v(b('5g').disabled),
		wifi_5g_ht_mode: v(b('5g').htMode),
		wifi_5g_channels: b('5g').channels.on ? parseChannels(b('5g').channels.value) : null,
		wifi_6g_disabled: v(b('6g').disabled),
		wifi_6g_ht_mode: v(b('6g').htMode),
		wifi_6g_channels: b('6g').channels.on ? parseChannels(b('6g').channels.value) : null,
		usteer_enabled: v(f.usteerEnabled),
		usteer_load_balancing_threshold: f.usteer.loadBalancing.on ? Number(f.usteer.loadBalancing.value) : null,
		usteer_band_steering_threshold: f.usteer.bandSteering.on ? Number(f.usteer.bandSteering.value) : null,
		usteer_roam_scan_snr: f.usteer.roamScan.on ? Number(f.usteer.roamScan.value) : null,
		usteer_roam_trigger_snr: f.usteer.roamTrigger.on ? Number(f.usteer.roamTrigger.value) : null,
		usteer_signal_diff_threshold: f.usteer.signalDiff.on ? Number(f.usteer.signalDiff.value) : null,
		wifis: f.overrideWifis ? f.wifis.map(wifiPayload) : null
	};
}

const MAC = /^([0-9a-f]{2}:){5}[0-9a-f]{2}$/;
const utf8Length = (s: string) => new TextEncoder().encode(s).length;
const hasControl = (s: string) => /[\u0000-\u001f\u007f]/.test(s);

/**
 * Whether usteer would run with this form: enabled AND at least one Wi-Fi
 * network takes part (an empty network list would make it steer every network,
 * so the controller treats that as off).
 */
export function usteerActive(f: WirelessForm): boolean {
	return f.usteerEnabled.value && f.wifis.some((w) => w.usteer);
}

/**
 * True while the form resolves to no usable country code - the thing to warn
 * about: without one no Wi-Fi network can be applied to a device.
 */
export function countryCodeMissing(f: WirelessForm): boolean {
	return !/^[A-Z]{2}$/.test(f.countryCode.value.trim());
}

/**
 * What the server would reject, in words. `vlanUids` are the VLANs the
 * group's network settings define (an SSID on a VLAN must name one of them).
 */
export function validateWireless(f: WirelessForm, vlanUids: string[], opts: { isGlobal?: boolean } = {}): string[] {
	const errors: string[] = [];

	const country = f.countryCode.value.trim();
	if (opts.isGlobal && !(f.countryCode.on && /^[A-Z]{2}$/.test(country))) {
		errors.push('The global group needs a country code - every other group inherits it.');
	}
	if (f.countryCode.on && !/^[A-Z]{2}$/.test(country)) {
		errors.push('The country code must be two capital letters, e.g. DE.');
	}
	if (f.overrideWifis && f.wifis.length > 0 && !/^[A-Z]{2}$/.test(country)) {
		errors.push('Wi-Fi networks need a country code (it sets the allowed channels and power).');
	}
	if (
		f.logLevel.on &&
		!(Number.isInteger(Number(f.logLevel.value)) && Number(f.logLevel.value) >= 0 && Number(f.logLevel.value) <= 4)
	) {
		errors.push('The log level must be 0 to 4.');
	}

	for (const band of BANDS) {
		const c = f.bands[band].channels;
		if (!c.on) continue;
		const [min, max] = CHANNEL_RANGE[band];
		const list = parseChannels(c.value);
		if (list.some((n) => !Number.isInteger(n) || n < min || n > max)) {
			errors.push(`${BAND_LABELS[band]} channels must be whole numbers from ${min} to ${max}.`);
		}
	}

	for (const u of USTEER_FIELDS) {
		const o = f.usteer[u.key];
		const n = Number(o.value);
		if (o.on && !(Number.isInteger(n) && n >= u.min && n <= u.max)) {
			errors.push(`${u.label} must be a whole number from ${u.min} to ${u.max}.`);
		}
	}

	if (f.overrideWifis) {
		const seen = new Set<string>();
		f.wifis.forEach((w, i) => {
			const name = w.ssid ? `"${w.ssid}"` : `network ${i + 1}`;
			if (seen.has(w.uid)) errors.push(`${name}: the ID is used twice.`);
			seen.add(w.uid);
			const n = utf8Length(w.ssid);
			if (n < 1 || n > 32) errors.push(`${name}: the network name must be 1 to 32 bytes long.`);
			if (hasControl(w.ssid) || hasControl(w.key)) errors.push(`${name}: no line breaks or control characters.`);
			if (w.encryption !== 'none') {
				const len = [...w.key].length;
				if (len < 8 || len > 63) errors.push(`${name}: the password must be 8 to 63 characters long.`);
			}
			if (!w.bands['2g'] && !w.bands['5g'] && !w.bands['6g']) errors.push(`${name}: pick at least one band.`);
			if (!w.untagged && !vlanUids.includes(w.vlanUid)) errors.push(`${name}: pick the VLAN it belongs to.`);
			if (w.macFilterType !== 'disable') {
				const macs = parseMacs(w.macList);
				const bad = macs.find((m) => !MAC.test(m));
				if (bad) errors.push(`${name}: "${bad}" is not a MAC address (aa:bb:cc:dd:ee:ff).`);
				if (macs.length === 0 && w.macFilterType === 'allow')
					errors.push(`${name}: an allow list without addresses would keep every device out.`);
			}
		});
	}
	return errors;
}
