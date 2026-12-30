import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// In the app Wails serves this module.
vi.mock('./desktopWindow', () => ({
	WAILS_RUNTIME_URL: 'data:text/javascript,export const Stream = (name) => globalThis.openTestStream(name)',
}));

import { commandMessage, connectToStream, inputMessage, readMessage, type StreamConnection } from './terminalStream';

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
		expect(() => readMessage(new ArrayBuffer(0), listener)).toThrow();
	});
});

class FakeSocket {
	static readonly CONNECTING = 0;
	static readonly OPEN = 1;
	static readonly CLOSED = 3;
	binaryType = '';
	readyState: number = FakeSocket.CONNECTING;
	sent: Uint8Array[] = [];
	onopen?: () => void;
	onmessage?: (event: { data: unknown }) => void;
	onerror?: (event: Event) => void;
	onclose?: () => void;

	send(data: Uint8Array) {
		this.sent.push(data);
	}
	close() {
		this.readyState = FakeSocket.CLOSED;
		this.onclose?.();
	}
	open() {
		this.readyState = FakeSocket.OPEN;
		this.onopen?.();
	}
}

describe('connectToStream', () => {
	const bytes = (message: string) => new TextEncoder().encode(message);
	const listener = { onState: vi.fn(), onHistory: vi.fn(), onOutput: vi.fn(), onOpen: vi.fn(), onError: vi.fn() };
	const openStream = vi.fn<(name: string) => FakeSocket>();
	let sockets: FakeSocket[];
	let connection: StreamConnection<{ type: 'look' }>;
	const warn = vi.spyOn(console, 'warn');

	const connect = async () => {
		connection = connectToStream('agent', listener);
		await vi.waitFor(() => expect(openStream).toHaveBeenCalledTimes(1));
	};

	beforeEach(() => {
		vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
		warn.mockReset().mockImplementation(() => {});
		Object.values(listener).forEach((each) => each.mockReset());
		sockets = [];
		openStream.mockReset().mockImplementation(() => {
			sockets.push(new FakeSocket());
			return sockets[sockets.length - 1];
		});
		vi.stubGlobal('openTestStream', openStream);
		vi.stubGlobal('WebSocket', FakeSocket);
	});
	afterEach(() => {
		connection.close();
		vi.useRealTimers();
		vi.unstubAllGlobals();
	});

	it('says whether what it is given was sent', async () => {
		await connect();
		expect(sockets[0].binaryType).toBe('arraybuffer');
		expect([connection.input('a'), connection.command({ type: 'look' })]).toEqual([false, false]);
		sockets[0].open();
		expect(listener.onOpen).toHaveBeenCalledTimes(1);
		expect([connection.input('a'), connection.command({ type: 'look' })]).toEqual([true, true]);
		expect(sockets[0].sent.map(text)).toEqual(['ia', 'c{"type":"look"}']);
	});

	it('says that it cannot connect, or lost the connection, and tries again', async () => {
		await connect();
		sockets[0].onerror!(new Event('error'));
		expect(warn).toHaveBeenCalledTimes(1);
		expect(listener.onError).toHaveBeenLastCalledWith(expect.stringContaining('Could not connect'));
		sockets[0].close();
		vi.advanceTimersByTime(1000);
		await vi.waitFor(() => expect(sockets).toHaveLength(2));
		sockets[1].open();
		sockets[1].close();
		expect(listener.onError).toHaveBeenLastCalledWith(expect.stringContaining('Lost the connection'));
		vi.advanceTimersByTime(1000);
		await vi.waitFor(() => expect(sockets).toHaveLength(3));
	});

	it('tries again when there is no stream at all', async () => {
		openStream.mockImplementationOnce(() => {
			throw new Error('no runtime');
		});
		await connect();
		await vi.waitFor(() => expect(listener.onError).toHaveBeenCalledTimes(1));
		expect(warn).toHaveBeenCalledTimes(1);
		vi.advanceTimersByTime(1000);
		await vi.waitFor(() => expect(sockets).toHaveLength(1));
	});

	it('says nothing of a connection the page closed itself', async () => {
		await connect();
		sockets[0].open();
		connection.close();
		vi.advanceTimersByTime(5000);
		expect(listener.onError).not.toHaveBeenCalled();
		expect(openStream).toHaveBeenCalledTimes(1);
	});

	it.each([
		['bad JSON', bytes('s{"looking":').buffer],
		['an unknown kind', bytes('?').buffer],
		['text', 'o'],
		['a blob of bad JSON', new Blob(['s{'])],
	])('reports %s, and goes on', async (_name, data) => {
		await connect();
		sockets[0].open();
		sockets[0].onmessage!({ data });
		await vi.waitFor(() => expect(listener.onError).toHaveBeenCalledTimes(1));
		expect(warn).toHaveBeenCalledTimes(1);
		sockets[0].onmessage!({ data: bytes('ohi').buffer });
		expect(text(listener.onOutput.mock.calls[0][0] as Uint8Array)).toBe('hi');
	});

	it('reads blobs in the order they came', async () => {
		await connect();
		sockets[0].open();
		const slow = new Blob(['ofirst']);
		const data = await slow.arrayBuffer();
		let arrive = () => {};
		slow.arrayBuffer = () => new Promise((resolve) => (arrive = () => resolve(data)));
		sockets[0].onmessage!({ data: slow });
		sockets[0].onmessage!({ data: new Blob(['osecond']) });
		await Promise.resolve();
		arrive();
		await vi.waitFor(() => expect(listener.onOutput).toHaveBeenCalledTimes(2));
		expect(listener.onOutput.mock.calls.map(([output]) => text(output as Uint8Array))).toEqual(['first', 'second']);
	});
});
