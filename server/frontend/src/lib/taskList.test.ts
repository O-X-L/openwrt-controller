import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
	DEFAULT_TASK_CATEGORY,
	TASK_CATEGORIES,
	TASK_PAGE_SIZE,
	currentBefore,
	newerPage,
	olderPage,
	pageNumber,
	taskListQuery
} from './taskList.ts';

test('the two tabs are management and monitoring, management first and selected by default', () => {
	assert.deepEqual(TASK_CATEGORIES.map((c) => c.id), ['management', 'monitoring']);
	assert.equal(DEFAULT_TASK_CATEGORY, 'management');
	assert.equal(TASK_PAGE_SIZE, 50);
});

test('a query always carries the page size and the category, and nothing that is empty', () => {
	assert.equal(taskListQuery({ category: 'management' }), 'limit=50&category=management');
	assert.equal(taskListQuery({ category: 'monitoring', types: [], statuses: [], q: '   ' }), 'limit=50&category=monitoring');
});

test('types and statuses go as comma lists, the search and the cursor follow', () => {
	assert.equal(
		taskListQuery({ category: 'management', types: ['config', 'generic'], statuses: ['failed', 'failed_rolled_back'], q: 'roll back', before: 123 }),
		'limit=50&category=management&type=config,generic&status=failed,failed_rolled_back&q=roll%20back&before=123'
	);
});

test('values are encoded so they cannot break out of the query', () => {
	const query = taskListQuery({ category: 'management', q: 'a&b=c#d%', types: ['x y'] });
	assert.equal(query, 'limit=50&category=management&type=x%20y&q=a%26b%3Dc%23d%25');
	assert.equal(new URLSearchParams(query).get('q'), 'a&b=c#d%');
});

test('no cursor, or a useless one, means the newest page', () => {
	assert.doesNotMatch(taskListQuery({ category: 'management' }), /before/);
	assert.doesNotMatch(taskListQuery({ category: 'management', before: 0 }), /before/);
	assert.doesNotMatch(taskListQuery({ category: 'management', before: undefined }), /before/);
});

test('a different page size can be asked for', () => {
	assert.match(taskListQuery({ category: 'management', limit: 20 }), /^limit=20&/);
});

test('paging walks forward by cursor and back by popping it', () => {
	let cursors: number[] = [];
	assert.equal(pageNumber(cursors), 1);
	assert.equal(currentBefore(cursors), undefined);

	cursors = olderPage(cursors, 950);
	cursors = olderPage(cursors, 900);
	assert.deepEqual(cursors, [950, 900]);
	assert.equal(pageNumber(cursors), 3);
	assert.equal(currentBefore(cursors), 900);

	cursors = newerPage(cursors);
	assert.deepEqual(cursors, [950]);
	assert.equal(currentBefore(cursors), 950);
	assert.deepEqual(newerPage(newerPage(cursors)), [], 'going newer from the first page stays on it');
});

test('paging does not modify the cursors it is given', () => {
	const cursors = [10, 5];
	olderPage(cursors, 1);
	newerPage(cursors);
	assert.deepEqual(cursors, [10, 5]);
});
