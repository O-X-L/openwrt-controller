import { test } from 'node:test';
import assert from 'node:assert/strict';
import { nextChoice, parseChoice, resolveTheme } from './theme.ts';

test('an unknown or missing stored value means "system"', () => {
	assert.equal(parseChoice(null), 'system');
	assert.equal(parseChoice('blue'), 'system');
	assert.equal(parseChoice('light'), 'light');
	assert.equal(parseChoice('dark'), 'dark');
});

test('"system" follows the OS, an explicit choice ignores it', () => {
	assert.equal(resolveTheme('system', true), 'dark');
	assert.equal(resolveTheme('system', false), 'light');
	assert.equal(resolveTheme('light', true), 'light');
	assert.equal(resolveTheme('dark', false), 'dark');
});

test('the toggle cycles system -> light -> dark -> system', () => {
	assert.equal(nextChoice('system'), 'light');
	assert.equal(nextChoice('light'), 'dark');
	assert.equal(nextChoice('dark'), 'system');
});
