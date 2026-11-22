import { test } from 'node:test';
import assert from 'node:assert/strict';
import { firmwareStatusText } from './firmware.ts';

test('firmwareStatusText describes each status with the latest stable release', () => {
	assert.equal(firmwareStatusText('up-to-date', '25.12.6'), 'Firmware is up-to-date');
	assert.equal(firmwareStatusText('update-available', '25.12.6'), 'Update available - latest stable: 25.12.6');
	assert.equal(firmwareStatusText('outdated', '25.12.6'), 'Outdated - latest stable: 25.12.6');
	assert.equal(firmwareStatusText('very-old', '25.12.6'), 'Very Outdated - latest stable: 25.12.6');
});

test('firmwareStatusText falls back to a placeholder without a latest stable release', () => {
	assert.equal(firmwareStatusText('update-available'), 'Update available - latest stable: ?');
	assert.equal(firmwareStatusText('outdated'), 'Outdated - latest stable: ?');
	assert.equal(firmwareStatusText('very-old'), 'Very Outdated - latest stable: ?');
	assert.equal(firmwareStatusText(undefined), '');
});
