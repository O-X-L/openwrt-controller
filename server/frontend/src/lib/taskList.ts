// Pure logic of the device page's task history: the two categories shown as
// tabs, the query for GET /api/devices/{id}/tasks, and paging by cursor.

export type TaskCategory = 'management' | 'monitoring';

export const TASK_CATEGORIES: { id: TaskCategory; label: string; hint: string }[] = [
	{ id: 'management', label: 'Management', hint: 'Config updates and the commands you triggered' },
	{ id: 'monitoring', label: 'Monitoring', hint: 'The checks the controller runs on a schedule' }
];

/** The tab shown first: what a person did to the device is what they look for. */
export const DEFAULT_TASK_CATEGORY: TaskCategory = 'management';

export const TASK_PAGE_SIZE = 50;

export interface TaskListParams {
	category: TaskCategory;
	types?: string[];
	statuses?: string[];
	q?: string;
	/** The cursor of the page to show (the id of the last task of the previous one); none = the newest. */
	before?: number;
	limit?: number;
}

/** The query string of a task list request: empty filters are left out, values are encoded. */
export function taskListQuery(p: TaskListParams): string {
	const parts = [`limit=${p.limit ?? TASK_PAGE_SIZE}`, `category=${encodeURIComponent(p.category)}`];
	if (p.types && p.types.length > 0) parts.push(`type=${p.types.map(encodeURIComponent).join(',')}`);
	if (p.statuses && p.statuses.length > 0) parts.push(`status=${p.statuses.map(encodeURIComponent).join(',')}`);
	const q = (p.q ?? '').trim();
	if (q !== '') parts.push(`q=${encodeURIComponent(q)}`);
	if (p.before && p.before > 0) parts.push(`before=${p.before}`);
	return parts.join('&');
}

// Paging keeps the cursors of the pages walked so far: [] is the newest page,
// [c1] the page after c1, ... Going "newer" is just popping the last one.

export const currentBefore = (cursors: number[]): number | undefined => cursors[cursors.length - 1];
export const pageNumber = (cursors: number[]): number => cursors.length + 1;
export const olderPage = (cursors: number[], nextBefore: number): number[] => [...cursors, nextBefore];
export const newerPage = (cursors: number[]): number[] => cursors.slice(0, -1);
