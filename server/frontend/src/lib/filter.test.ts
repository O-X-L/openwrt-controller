import { test } from 'node:test';
import assert from 'node:assert/strict';
import { matchesSearch, matchesSelection } from './filter.ts';

test('an empty search matches everything', () => {
	assert.equal(matchesSearch('', ['x']), true);
	assert.equal(matchesSearch('   ', []), true);
});

test('the search is case-insensitive and matches substrings', () => {
	assert.equal(matchesSearch('OFF', ['ap-office-1']), true);
	assert.equal(matchesSearch('xyz', ['ap-office-1']), false);
});

test('every word must match, each in any field', () => {
	const fields = ['ap-1', 'Office', 'Ubiquiti UniFi AP Pro'];
	assert.equal(matchesSearch('ap office', fields), true);
	assert.equal(matchesSearch('unifi pro', fields), true);
	assert.equal(matchesSearch('office garage', fields), false);
});

test('numbers match, null and undefined fields are ignored', () => {
	assert.equal(matchesSearch('42', [42, null, undefined]), true);
	assert.equal(matchesSearch('null', [null, undefined]), false);
	assert.equal(matchesSearch('undefined', [undefined]), false);
});

test('an empty selection means no filter, otherwise the value has to be selected', () => {
	assert.equal(matchesSelection([], 'anything'), true);
	assert.equal(matchesSelection(['a', 'b'], 'a'), true);
	assert.equal(matchesSelection(['a', 'b'], 'c'), false);
});
