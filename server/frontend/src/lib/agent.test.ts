import { test } from 'node:test';
import assert from 'node:assert/strict';
import { agentStatusText } from './agent.ts';

test('agentStatusText describes each status with the expected version', () => {
	assert.equal(agentStatusText('up-to-date', '1.2.0'), 'Agent is up-to-date');
	assert.equal(agentStatusText('update-available', '1.2.0'), 'Update available - latest: 1.2.0');
	assert.equal(agentStatusText('outdated', '1.2.0'), 'Outdated - latest: 1.2.0');
	assert.equal(agentStatusText('very-old', '1.2.0'), 'Very Outdated - latest: 1.2.0');
});

test('agentStatusText falls back to a placeholder without an expected version', () => {
	assert.equal(agentStatusText('update-available'), 'Update available - latest: ?');
	assert.equal(agentStatusText('outdated'), 'Outdated - latest: ?');
	assert.equal(agentStatusText('very-old'), 'Very Outdated - latest: ?');
	assert.equal(agentStatusText(undefined), '');
});
