/**
 * Small things the page keeps on this computer, in localStorage. That can be full or switched off, and
 * nothing here is worth an error: what cannot be read is null, and what cannot be written is dropped.
 */
export function readStored(key: string): string | null {
	try {
		return localStorage.getItem(key);
	} catch {
		return null;
	}
}

/** Stores a text under `key`, or with null removes what is there. */
export function writeStored(key: string, value: string | null): void {
	try {
		if (value === null) localStorage.removeItem(key);
		else localStorage.setItem(key, value);
	} catch {
		// See above.
	}
}
