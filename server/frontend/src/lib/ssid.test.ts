import { test } from 'node:test';
import assert from 'node:assert/strict';
import { bandsLabel, describeSsid, vlanLabel } from './ssid.ts';

test('bands read as GHz values', () => {
	assert.equal(bandsLabel(['2g']), '2.4 GHz');
	assert.equal(bandsLabel(['2g', '5g', '6g']), '2.4 / 5 / 6 GHz');
});

test('no VLAN id means untagged', () => {
	assert.equal(vlanLabel({}), 'untagged');
	assert.equal(vlanLabel({ vlan_id: 20 }), 'VLAN 20');
});

test('describeSsid says bands, VLAN and hidden', () => {
	assert.equal(describeSsid({ ssid: 'office', bands: ['2g', '5g'] }), 'office - 2.4 / 5 GHz, untagged');
	assert.equal(describeSsid({ ssid: 'guest', bands: ['5g'], vlan_id: 20, hidden: true }), 'guest - 5 GHz, VLAN 20, hidden');
});
