import { test } from 'node:test';
import assert from 'node:assert/strict';
import { countryCodeMissing, newWifi, usteerActive, parseChannels, parseMacs, validateWireless, wirelessFormFrom, wirelessPayload } from './wirelessForm.ts';
import type { EffectiveWirelessSettings, Wifi, WirelessSettings } from './types.ts';

const eff = (o: Partial<EffectiveWirelessSettings> = {}): EffectiveWirelessSettings => ({
	country_code: '',
	log_level: 2,
	wifi_2g_disabled: false,
	wifi_2g_ht_mode: '',
	wifi_2g_channels: null,
	wifi_5g_disabled: false,
	wifi_5g_ht_mode: '',
	wifi_5g_channels: null,
	wifi_6g_disabled: false,
	wifi_6g_ht_mode: '',
	wifi_6g_channels: null,
	usteer_enabled: false,
	usteer_load_balancing_threshold: 10,
	usteer_band_steering_threshold: 15,
	usteer_roam_scan_snr: -65,
	usteer_roam_trigger_snr: -75,
	usteer_signal_diff_threshold: 8,
	wifis: null,
	...o
});
const raw = (o: Partial<WirelessSettings> = {}): WirelessSettings => ({
	group_id: 1,
	country_code: null,
	log_level: null,
	wifi_2g_disabled: null,
	wifi_2g_ht_mode: null,
	wifi_2g_channels: null,
	wifi_5g_disabled: null,
	wifi_5g_ht_mode: null,
	wifi_5g_channels: null,
	wifi_6g_disabled: null,
	wifi_6g_ht_mode: null,
	wifi_6g_channels: null,
	usteer_enabled: null,
	usteer_load_balancing_threshold: null,
	usteer_band_steering_threshold: null,
	usteer_roam_scan_snr: null,
	usteer_roam_trigger_snr: null,
	usteer_signal_diff_threshold: null,
	wifis: null,
	...o
});
const stored = (o: Partial<Wifi> = {}): Wifi => ({
	uid: 'a1',
	wifi_2g: null,
	wifi_5g: null,
	wifi_6g: null,
	network_untagged: true,
	network_vlan_uid: null,
	isolate: null,
	usteer: null,
	ssid: 'office',
	hidden: null,
	encryption: null,
	key: 'secret-key',
	mac_filter_type: null,
	mac_filter_list: null,
	...o
});

test('nothing overridden: all inherited, everything is sent as null', () => {
	const f = wirelessFormFrom(raw(), eff());
	assert.equal(f.countryCode.on, false);
	assert.equal(f.overrideWifis, false);
	assert.ok(Object.values(wirelessPayload(f)).every((v) => v === null));
});

test('a stored SSID shows its fallbacks: all bands, isolated, recommended encryption, no MAC filter', () => {
	const f = wirelessFormFrom(raw({ wifis: [stored()] }), eff({ wifis: [stored()] }));
	const w = f.wifis[0];
	assert.deepEqual(w.bands, { '2g': true, '5g': true, '6g': true });
	assert.equal(w.isolate, true);
	assert.equal(w.hidden, false);
	assert.equal(w.encryption, 'sae-mixed');
	assert.equal(w.macFilterType, 'disable');
});

test('the legacy psk3 encryption is shown as the default', () => {
	const f = wirelessFormFrom(raw({ wifis: [stored({ encryption: 'psk3' })] }), eff({ wifis: [stored({ encryption: 'psk3' })] }));
	assert.equal(f.wifis[0].encryption, 'sae-mixed');
});

test('the payload sends explicit values for an SSID and parses lists', () => {
	const f = wirelessFormFrom(raw({ country_code: 'DE', wifi_5g_channels: [36] }), eff({ country_code: 'DE', wifi_5g_channels: [36] }));
	f.bands['5g'].channels.value = '36, 40  44';
	f.overrideWifis = true;
	f.wifis = [{ ...newWifi(), ssid: 'guest', key: 'guest-pass-1', macFilterType: 'deny', macList: 'AA:BB:CC:DD:EE:01\naa:bb:cc:dd:ee:02' }];
	const p = wirelessPayload(f);
	assert.equal(p.country_code, 'DE');
	assert.deepEqual(p.wifi_5g_channels, [36, 40, 44]);
	assert.equal(p.wifi_2g_channels, null);
	const w = p.wifis![0];
	assert.equal(w.ssid, 'guest');
	assert.equal(w.network_untagged, true);
	assert.equal(w.network_vlan_uid, null);
	assert.deepEqual(w.mac_filter_list, ['aa:bb:cc:dd:ee:01', 'aa:bb:cc:dd:ee:02']);
});

test('an open network sends no key; a tagged one sends its VLAN', () => {
	const f = wirelessFormFrom(raw(), eff());
	f.overrideWifis = true;
	f.wifis = [{ ...newWifi(), ssid: 'open', encryption: 'none', key: 'leftover', untagged: false, vlanUid: 'ab12cd' }];
	const w = wirelessPayload(f).wifis![0];
	assert.equal(w.key, '');
	assert.equal(w.network_vlan_uid, 'ab12cd');
	assert.equal(w.network_untagged, false);
});

test('overriding with an empty SSID list is "no networks", not inherit', () => {
	const f = wirelessFormFrom(raw({ wifis: [] }), eff({ wifis: [] }));
	assert.equal(f.overrideWifis, true);
	assert.deepEqual(wirelessPayload(f).wifis, []);
});

test('parsers', () => {
	assert.deepEqual(parseChannels('1, 6,11 '), [1, 6, 11]);
	assert.deepEqual(parseChannels(''), []);
	assert.deepEqual(parseMacs('AA:BB:CC:DD:EE:FF, 11:22:33:44:55:66\n'), ['aa:bb:cc:dd:ee:ff', '11:22:33:44:55:66']);
});

const base = () => {
	const f = wirelessFormFrom(raw({ country_code: 'DE', wifis: [] }), eff({ country_code: 'DE', wifis: [] }));
	f.wifis = [{ ...newWifi(), ssid: 'office', key: 'long-enough-key' }];
	return f;
};

test('validation: a valid form has no errors', () => {
	assert.deepEqual(validateWireless(base(), []), []);
});

test('validation: country code', () => {
	const f = base();
	f.countryCode.value = 'de';
	assert.match(validateWireless(f, []).join(), /two capital letters/);
	const g = wirelessFormFrom(raw({ wifis: [] }), eff({ wifis: [] }));
	g.wifis = [{ ...newWifi(), ssid: 'x', key: 'long-enough-key' }];
	assert.match(validateWireless(g, []).join(), /need a country code/);
});

test('validation: SSID and password', () => {
	const f = base();
	f.wifis[0].ssid = '';
	assert.match(validateWireless(f, []).join(), /1 to 32 bytes/);
	f.wifis[0].ssid = 'ä'.repeat(17); // 34 bytes
	assert.match(validateWireless(f, []).join(), /1 to 32 bytes/);
	f.wifis[0].ssid = "Bob's WiFi";
	f.wifis[0].key = 'short';
	assert.match(validateWireless(f, []).join(), /8 to 63/);
	f.wifis[0].encryption = 'none';
	assert.deepEqual(validateWireless(f, []), []);
});

test('validation: VLAN, bands, MAC filter and channels', () => {
	const f = base();
	f.wifis[0].untagged = false;
	assert.match(validateWireless(f, ['ab12cd']).join(), /pick the VLAN/);
	f.wifis[0].vlanUid = 'ab12cd';
	assert.deepEqual(validateWireless(f, ['ab12cd']), []);
	f.wifis[0].bands = { '2g': false, '5g': false, '6g': false };
	assert.match(validateWireless(f, ['ab12cd']).join(), /at least one band/);
	f.wifis[0].bands['5g'] = true;
	f.wifis[0].macFilterType = 'allow';
	assert.match(validateWireless(f, ['ab12cd']).join(), /keep every device out/);
	f.wifis[0].macList = 'nope';
	assert.match(validateWireless(f, ['ab12cd']).join(), /not a MAC address/);
	f.wifis[0].macList = 'aa:bb:cc:dd:ee:ff';
	assert.deepEqual(validateWireless(f, ['ab12cd']), []);

	f.bands['2g'].channels = { on: true, value: '1, 15' };
	f.bands['5g'].channels = { on: true, value: '36, 20' };
	const msgs = validateWireless(f, ['ab12cd']).join('|');
	assert.match(msgs, /2\.4 GHz channels/);
	assert.match(msgs, /5 GHz channels/);
});

test('validation: the same SSID id twice', () => {
	const f = base();
	f.wifis.push({ ...f.wifis[0] });
	assert.match(validateWireless(f, []).join(), /ID is used twice/);
});

test('validation: the global group must override the country code with a valid one', () => {
	const f = wirelessFormFrom(raw(), eff());
	assert.match(validateWireless(f, [], { isGlobal: true }).join(), /global group needs a country code/);
	assert.deepEqual(validateWireless(f, []), []); // any other group may inherit
	f.countryCode = { on: true, value: 'AT' };
	assert.deepEqual(validateWireless(f, [], { isGlobal: true }), []);
	f.countryCode.on = false; // inherited is not enough at the root, even if it resolves to something
	assert.match(validateWireless(f, [], { isGlobal: true }).join(), /global group needs a country code/);
});

test('countryCodeMissing follows what the form resolves to', () => {
	assert.equal(countryCodeMissing(wirelessFormFrom(raw(), eff())), true);
	assert.equal(countryCodeMissing(wirelessFormFrom(raw(), eff({ country_code: 'DE' }))), false);
	const f = wirelessFormFrom(raw({ country_code: 'DE' }), eff({ country_code: 'DE' }));
	f.countryCode.value = 'd';
	assert.equal(countryCodeMissing(f), true);
});

test('usteer: inherited by default, shows the resolved values, sends nulls', () => {
	const f = wirelessFormFrom(raw(), eff());
	assert.equal(f.usteerEnabled.on, false);
	assert.equal(f.usteer.roamScan.value, -65);
	assert.ok(Object.values(f.usteer).every((o) => !o.on));
	const p = wirelessPayload(f);
	assert.equal(p.usteer_enabled, null);
	assert.equal(p.usteer_roam_scan_snr, null);
});

test('usteer: overridden values are sent as numbers, a network takes part unless switched off', () => {
	const wifis = [stored(), stored({ uid: 'b2', ssid: 'guest', usteer: false })];
	const f = wirelessFormFrom(
		raw({ usteer_enabled: true, usteer_roam_scan_snr: -60, wifis }),
		eff({ usteer_enabled: true, usteer_roam_scan_snr: -60, wifis })
	);
	assert.equal(f.usteerEnabled.on, true);
	assert.deepEqual(f.wifis.map((w) => w.usteer), [true, false]);
	f.usteer.roamScan.value = '-61' as unknown as number;
	f.overrideWifis = true;
	const p = wirelessPayload(f);
	assert.equal(p.usteer_enabled, true);
	assert.equal(p.usteer_roam_scan_snr, -61);
	assert.equal(p.usteer_signal_diff_threshold, null);
	assert.deepEqual(p.wifis!.map((w) => w.usteer), [true, false]);
});

test('usteerActive needs it enabled and a participating network', () => {
	const f = wirelessFormFrom(raw({ usteer_enabled: true, wifis: [stored()] }), eff({ usteer_enabled: true, wifis: [stored()] }));
	assert.equal(usteerActive(f), true);
	f.wifis[0].usteer = false;
	assert.equal(usteerActive(f), false);
	f.wifis[0].usteer = true;
	f.usteerEnabled.value = false;
	assert.equal(usteerActive(f), false);
});

test('validation: usteer values must be whole numbers in range', () => {
	const f = wirelessFormFrom(raw(), eff());
	f.usteer.loadBalancing = { on: true, value: 101 };
	f.usteer.roamTrigger = { on: true, value: -121 };
	f.usteer.signalDiff = { on: true, value: 1.5 };
	const msgs = validateWireless(f, []).join('|');
	assert.match(msgs, /Load balancing threshold/);
	assert.match(msgs, /Roam trigger signal/);
	assert.match(msgs, /Signal difference/);
	f.usteer.loadBalancing.value = 0;
	f.usteer.roamTrigger.value = -80;
	f.usteer.signalDiff.value = 8;
	assert.deepEqual(validateWireless(f, []), []);
});
