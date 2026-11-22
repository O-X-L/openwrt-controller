import { test } from 'node:test';
import assert from 'node:assert/strict';
import { csvField, toCsv } from './csv.ts';

test('plain values are written as they are, empty for unknown', () => {
	assert.equal(csvField('ap-1'), 'ap-1');
	assert.equal(csvField(42), '42');
	assert.equal(csvField(true), 'true');
	assert.equal(csvField(undefined), '');
	assert.equal(csvField(null), '');
	assert.equal(csvField(NaN), '');
});

test('commas, quotes and line breaks are quoted', () => {
	assert.equal(csvField('a,b'), '"a,b"');
	assert.equal(csvField('say "hi"'), '"say ""hi"""');
	assert.equal(csvField('a\nb'), '"a\nb"');
});

test('formula-looking text is neutralised, negative numbers are not', () => {
	assert.equal(csvField('=1+1'), "'=1+1");
	assert.equal(csvField('@x'), "'@x");
	assert.equal(csvField('-cmd'), "'-cmd");
	assert.equal(csvField(-5), '-5');
});

test('toCsv joins header and rows with CRLF', () => {
	assert.equal(toCsv(['a', 'b'], [[1, 'x,y'], [2, undefined]]), 'a,b\r\n1,"x,y"\r\n2,');
});
