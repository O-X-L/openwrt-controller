import { test } from 'node:test';
import assert from 'node:assert/strict';
import { bootstrapStatusText } from './bootstrap.ts';

test('bootstrapStatusText shows the core status with the discovered latest version', () => {
	assert.equal(bootstrapStatusText('up-to-date', '1.3.6'), 'Core is up-to-date');
	assert.equal(bootstrapStatusText('update-available', '1.3.6'), 'Update available - latest: 1.3.6');
});

test('bootstrapStatusText falls back to a placeholder without a discovered latest', () => {
	assert.equal(bootstrapStatusText('update-available'), 'Update available - latest: ?');
	assert.equal(bootstrapStatusText(undefined), '');
});
