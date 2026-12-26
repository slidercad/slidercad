/** Saves a blob as the browser's own download. */
export function downloadBlob(blob: Blob, filename: string): void {
	const url = URL.createObjectURL(blob);
	const a = document.createElement('a');
	a.href = url;
	a.download = filename;
	document.body.appendChild(a);
	a.click();
	a.remove();
	// Revoked at once, the address could be gone before the browser has read it.
	setTimeout(() => URL.revokeObjectURL(url), 60_000);
}
