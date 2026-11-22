/**
 * Case-insensitive match of a search string against several fields: every
 * whitespace-separated word has to appear in at least one of them (so
 * "ap office" finds a device named "ap-1" in the group "Office").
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
