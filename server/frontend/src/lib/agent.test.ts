import { test } from 'node:test';
import assert from 'node:assert/strict';
import { agentStatusText } from './agent.ts';

test('agentStatusText shows the compatibility line as <line>.* without a discovered latest', () => {
	assert.equal(agentStatusText('up-to-date', '1.2'), 'Agent is up-to-date');
	assert.equal(agentStatusText('update-available', '1.2'), 'Update available - latest: 1.2.*');
	assert.equal(agentStatusText('outdated', '1.2'), 'Outdated - latest: 1.2.*');
	assert.equal(agentStatusText('very-old', '1.2'), 'Very Outdated - latest: 1.2.*');
	assert.equal(agentStatusText('unsupported', '1.2'), 'Unsupported by controller');
});

test('agentStatusText prefers the discovered latest version over the line', () => {
	assert.equal(agentStatusText('update-available', '1.3', '1.3.6'), 'Update available - latest: 1.3.6');
	assert.equal(agentStatusText('outdated', '1.3', '1.3.6'), 'Outdated - latest: 1.3.6');
	assert.equal(agentStatusText('very-old', '1.3', '1.3.6'), 'Very Outdated - latest: 1.3.6');
});

test('agentStatusText falls back to a placeholder without an expected version', () => {
	assert.equal(agentStatusText('update-available'), 'Update available - latest: ?');
	assert.equal(agentStatusText('outdated'), 'Outdated - latest: ?');
	assert.equal(agentStatusText('very-old'), 'Very Outdated - latest: ?');
	assert.equal(agentStatusText(undefined), '');
});
