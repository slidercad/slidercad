import { describe, expect, it, vi } from 'vitest';
import { commandMessage, inputMessage, readMessage } from './terminalStream';

const text = (bytes: Uint8Array) => new TextDecoder().decode(bytes);

describe('stream messages', () => {
	it('say what they are in their first byte, as Go reads them', () => {
		expect(text(inputMessage('é\r'))).toBe('ié\r');
		expect([...inputMessage(Uint8Array.of(27, 200))]).toEqual([105, 27, 200]);
		expect(text(commandMessage({ type: 'resize', cols: 80, rows: 24 }))).toBe(
			'c{"type":"resize","cols":80,"rows":24}',
		);
	});

	it('go to whoever they are for', () => {
		const listener = { onState: vi.fn(), onHistory: vi.fn(), onOutput: vi.fn() };
		readMessage(Uint8Array.of(111, 27, 99).buffer, listener);
		expect([...(listener.onOutput.mock.calls[0][0] as Uint8Array)]).toEqual([27, 99]);
		readMessage(Uint8Array.of(104).buffer, listener);
		expect(listener.onHistory).toHaveBeenCalledExactlyOnceWith(new Uint8Array());
		readMessage(new TextEncoder().encode('s{"looking":true}').buffer, listener);
		expect(listener.onState).toHaveBeenCalledExactlyOnceWith({ looking: true });
	});
});
