/**
 * One CSV field (RFC 4180): quoted when it contains a comma, quote or line
 * break, quotes doubled. A text starting with = + - @ (or a tab / CR) gets a
 * leading apostrophe so a spreadsheet never evaluates it as a formula - device
 * names are user-controlled. Numbers are written as they are.
 */
export function csvField(value: string | number | boolean | null | undefined): string {
	if (value === null || value === undefined) return '';
	if (typeof value === 'number') return Number.isFinite(value) ? String(value) : '';
	let s = String(value);
	if (/^[=+\-@\t\r]/.test(s)) s = `'${s}`;
	return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

/** Header and rows as CSV text, CRLF line breaks, no trailing newline. */
export function toCsv(header: string[], rows: (string | number | boolean | null | undefined)[][]): string {
	return [header, ...rows].map((r) => r.map(csvField).join(',')).join('\r\n');
}

/** Hands the text to the browser as a file download (UTF-8 with BOM, which Excel needs for umlauts). */
export function downloadText(filename: string, text: string, mime = 'text/csv'): void {
	const url = URL.createObjectURL(new Blob(['﻿', text], { type: `${mime};charset=utf-8` }));
	const a = document.createElement('a');
	a.href = url;
	a.download = filename;
	document.body.appendChild(a);
	a.click();
	a.remove();
	URL.revokeObjectURL(url);
}
