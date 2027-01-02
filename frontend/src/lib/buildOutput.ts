import * as api from './api';

/** How long a build has to go on before its output is asked for, and then how long between one answer and the next. */
export const OUTPUT_PAUSE_MS = 400;

/** A name for a build that no other has, in this window or another. */
export function newBuildId(): string {
	// Not crypto.randomUUID, which a page served over plain http to another computer does not have.
	const bytes = crypto.getRandomValues(new Uint8Array(16));
	return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

/**
 * Passes on what a build has printed so far, which began at `startedAt`, until the returned function is called. It asks
 * again only once it has an answer, so a slow server is never asked twice at a time.
 */
export function followBuildOutput(buildId: string, startedAt: number, onOutput: (output: string) => void): () => void {
	const abort = new AbortController();
	const { signal } = abort;
	let timer: ReturnType<typeof setTimeout>;
	const ask = async () => {
		try {
			const { output } = await api.getBuildOutput(buildId, signal);
			if (!signal.aborted) onOutput(output);
		} catch {
			// The next answer has it all again.
		}
		if (!signal.aborted) timer = setTimeout(ask, OUTPUT_PAUSE_MS);
	};
	timer = setTimeout(ask, Math.max(0, startedAt + OUTPUT_PAUSE_MS - Date.now()));
	return () => {
		clearTimeout(timer);
		abort.abort();
	};
}
