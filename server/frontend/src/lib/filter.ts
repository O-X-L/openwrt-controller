/**
 * Case-insensitive: every whitespace-separated word must appear in at least
 * one field ("ap office" finds a device "ap-1" in group "Office").
 */
export function matchesSearch(query: string, fields: (string | number | null | undefined)[]): boolean {
	const words = query.toLowerCase().split(/\s+/).filter(Boolean);
	if (words.length === 0) return true;
	const haystack = fields
		.filter((f) => f !== null && f !== undefined)
		.map((f) => String(f).toLowerCase());
	return words.every((w) => haystack.some((h) => h.includes(w)));
}

/** An empty selection means "no filter". */
export function matchesSelection(selected: string[], value: string): boolean {
	return selected.length === 0 || selected.includes(value);
}
