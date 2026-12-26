import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { reportPageError } from './api';
import { describePageError, reportPageErrors } from './diagnostics';

vi.mock('./api', () => ({ reportPageError: vi.fn() }));

const send = vi.mocked(reportPageError);

function reject(reason: unknown): void {
	window.dispatchEvent(Object.assign(new Event('unhandledrejection'), { reason }));
}

describe('describePageError', () => {
	it('names an error and keeps its stack', () => {
		const error = new TypeError('no such thing');
		error.stack = 'at render';
		expect(describePageError(error)).toEqual({ message: 'TypeError: no such thing', stack: 'at render' });
		expect(describePageError('plain text')).toEqual({ message: 'plain text', stack: '' });
		expect(describePageError(undefined, 'Script error.')).toEqual({ message: 'Script error.', stack: '' });
	});

	it('ignores aborted requests and late resize notices', () => {
		expect(describePageError(new DOMException('aborted', 'AbortError'))).toBeNull();
		expect(describePageError(null, 'ResizeObserver loop completed with undelivered notifications.')).toBeNull();
	});

	it('cuts long text', () => {
		const error = new Error('m'.repeat(5000));
		error.stack = 's'.repeat(20000);
		const described = describePageError(error);
		expect(described?.message).toHaveLength(1024);
		expect(described?.stack).toHaveLength(8192);
	});
});

describe('reportPageErrors', () => {
	let stop: () => void;

	beforeEach(() => {
		send.mockReset();
		send.mockResolvedValue({ ok: true });
		stop = reportPageErrors();
	});

	afterEach(() => stop());

	it('sends errors and rejections', () => {
		window.dispatchEvent(new ErrorEvent('error', { message: 'Uncaught Error: a', error: new Error('a') }));
		reject(new Error('b'));
		expect(send.mock.calls.map(([e]) => e.message)).toEqual(['Uncaught Error: a', 'Error: b']);
	});

	it('neither throws nor loops when sending fails, and stops after a limit', () => {
		send.mockRejectedValue(new Error('server gone'));
		reject(Object.create(null));
		for (let i = 0; i < 80; i++) reject(new Error('again'));
		expect(send).toHaveBeenCalledTimes(50);
		send.mockImplementation(() => {
			throw new Error('broken');
		});
		expect(() => reject(new Error('c'))).not.toThrow();
	});
});
