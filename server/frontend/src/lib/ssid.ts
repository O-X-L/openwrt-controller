// How a device's Wi-Fi networks (types.DeviceSSID) are shown. Pure - unit-tested.

import type { DeviceSSID } from './types.ts';

const BAND_NAMES: Record<string, string> = {
	'2g': '2.4',
	'5g': '5',
	'6g': '6'
};

/** "2.4 / 5 GHz" */
export function bandsLabel(bands: string[]): string {
	return bands.map((b) => BAND_NAMES[b] ?? b).join(' / ') + ' GHz';
}

/** "VLAN 20" or "untagged". */
export function vlanLabel(s: Pick<DeviceSSID, 'vlan_id'>): string {
	return s.vlan_id ? `VLAN ${s.vlan_id}` : 'untagged';
}

/** One line with everything: "guest - 2.4 GHz, VLAN 20, hidden". */
export function describeSsid(s: DeviceSSID): string {
	return `${s.ssid} - ${[bandsLabel(s.bands), vlanLabel(s), ...(s.hidden ? ['hidden'] : [])].join(', ')}`;
}
