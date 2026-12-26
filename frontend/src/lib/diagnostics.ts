import { reportPageError } from './api';

export const BUG_REPORT_URL = 'https://github.com/slidercad/slidercad/issues/new?template=bug_report.yml';

/** Sent per load: the server stops logging after as many, so more would only be noise. */
const MAX_PAGE_ERRORS = 50;
const MAX_MESSAGE_CHARS = 1024;
const MAX_STACK_CHARS = 8192;

export interface PageError {
	message: string;
	stack: string;
}

/**
 * What to log for something that was thrown and not caught, or null when it is not a fault: a
 * request the app aborted itself, or WebKit's notice about a resize it delivers a frame late.
 */
export function describePageError(thrown: unknown, message = ''): PageError | null {
	const error = (thrown ?? {}) as { name?: unknown; message?: unknown; stack?: unknown };
	if (error.name === 'AbortError' || message.startsWith('ResizeObserver loop')) return null;
	const text = message || (thrown instanceof Error ? `${thrown.name}: ${thrown.message}` : String(thrown));
	return {
		message: text.slice(0, MAX_MESSAGE_CHARS),
		stack: typeof error.stack === 'string' ? error.stack.slice(0, MAX_STACK_CHARS) : '',
	};
}

/**
 * Sends errors nothing in the page caught to SliderCAD's log. Returns a function that stops.
 * Nothing here may throw or leave a rejection uncaught, which would report itself for ever.
 */
export function reportPageErrors(target: Window = window): () => void {
	let sent = 0;
	const report = (describe: () => PageError | null): void => {
		try {
			const error = describe();
			if (!error || sent >= MAX_PAGE_ERRORS) return;
			sent++;
			reportPageError(error).catch(() => {});
		} catch {
			// What was thrown cannot even be described.
		}
	};
	const onError = (e: ErrorEvent) => report(() => describePageError(e.error, e.message));
	const onRejection = (e: PromiseRejectionEvent) => report(() => describePageError(e.reason));
	target.addEventListener('error', onError);
	target.addEventListener('unhandledrejection', onRejection);
	return () => {
		target.removeEventListener('error', onError);
		target.removeEventListener('unhandledrejection', onRejection);
	};
}
