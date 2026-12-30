import { WAILS_RUNTIME_URL } from './desktopWindow';

/**
 * The connection to the program SliderCAD runs in a pane's terminal, over a Wails stream. Only the desktop
 * window has one: it does not go through the HTTP API. internal/agent/pane.go is the other end.
 */

/** The stream of each pane that has a terminal. */
export type StreamName = 'agent' | 'terminal';

/** A terminal's size, in characters. */
export interface TerminalSize {
	cols: number;
	rows: number;
}

/** The commands every such pane has besides its own. */
export type SharedCommand = { type: 'stop' } | ({ type: 'resize' } & TerminalSize);

// The first byte of every message says what the rest is.
const INPUT = 'i'.charCodeAt(0);
const COMMAND = 'c'.charCodeAt(0);
const OUTPUT = 'o'.charCodeAt(0);
const STATE = 's'.charCodeAt(0);
const HISTORY = 'h'.charCodeAt(0);

const encoder = new TextEncoder();
const decoder = new TextDecoder();

function message(kind: number, data: Uint8Array): Uint8Array<ArrayBuffer> {
	const bytes = new Uint8Array(data.length + 1);
	bytes[0] = kind;
	bytes.set(data, 1);
	return bytes;
}

export const inputMessage = (data: string | Uint8Array) =>
	message(INPUT, typeof data === 'string' ? encoder.encode(data) : data);

export const commandMessage = (command: object) => message(COMMAND, encoder.encode(JSON.stringify(command)));

export interface StreamListener<State> {
	onState(state: State): void;
	/** What the program printed before this connection. It comes once, after the first state. */
	onHistory(output: Uint8Array): void;
	onOutput(output: Uint8Array): void;
	/** The connection is there, also after it was lost. */
	onOpen?(): void;
	/** A sentence for the user about a connection that failed, or a message that cannot be read. */
	onError?(message: string): void;
}

/** Passes a message on to whoever it is for. Throws when it is not one. */
export function readMessage<State>(data: ArrayBuffer, listener: StreamListener<State>): void {
	const bytes = new Uint8Array(data);
	if (bytes[0] === OUTPUT) listener.onOutput(bytes.subarray(1));
	else if (bytes[0] === HISTORY) listener.onHistory(bytes.subarray(1));
	else if (bytes[0] === STATE) listener.onState(JSON.parse(decoder.decode(bytes.subarray(1))) as State);
	else throw new Error(`Unknown kind of message: ${bytes[0]}`);
}

export interface StreamConnection<Command> {
	/** Sends what the user typed. False while there is no connection, when it is lost, like the command. */
	input(data: string | Uint8Array): boolean;
	command(command: SharedCommand | Command): boolean;
	close(): void;
}

const RETRY_MS = 1000;

const NOT_CONNECTED = 'Could not connect to the terminal. Trying again… If this stays, restart SliderCAD.';
const CONNECTION_LOST = 'Lost the connection to the terminal. Reconnecting…';
const UNREADABLE = 'Could not read a message from the terminal. If text is missing, restart SliderCAD.';

/** Connects to a pane's program, and again whenever the connection is lost. */
export function connectToStream<State, Command extends { type: string }>(
	name: StreamName,
	listener: StreamListener<State>,
): StreamConnection<Command> {
	let socket: WebSocket | undefined;
	let retry: ReturnType<typeof setTimeout> | undefined;
	let closed = false;

	async function open(): Promise<void> {
		// Served by Wails, not part of the bundle.
		const { Stream } = (await import(/* @vite-ignore */ WAILS_RUNTIME_URL)) as {
			Stream: (name: string) => WebSocket;
		};
		if (closed) return;
		const opening = Stream(name);
		socket = opening;
		opening.binaryType = 'arraybuffer';
		let problem = NOT_CONNECTED;
		opening.onopen = () => {
			if (closed) return;
			problem = CONNECTION_LOST;
			listener.onOpen?.();
		};
		opening.onmessage = ({ data }: MessageEvent<unknown>) => {
			if (data instanceof Blob) readBlob(opening, data);
			else read(data);
		};
		opening.onerror = (event) => {
			if (closed) return;
			console.warn(`The ${name} stream failed`, event);
			listener.onError?.(problem);
		};
		opening.onclose = () => tryAgain(problem);
	}

	function read(data: unknown): void {
		try {
			if (!(data instanceof ArrayBuffer)) throw new Error('Not a binary message');
			readMessage(data, listener);
		} catch (err) {
			reportUnreadable(err);
		}
	}

	/** Blobs are read one after the other, as a short one could overtake a long one. */
	let blobs = Promise.resolve();
	function readBlob(from: WebSocket, blob: Blob): void {
		blobs = blobs
			.then(() => blob.arrayBuffer())
			.then((data) => {
				if (!closed && from === socket) read(data);
			})
			.catch(reportUnreadable);
	}

	function reportUnreadable(err: unknown): void {
		console.warn(`Could not read a message of the ${name} stream`, err);
		listener.onError?.(UNREADABLE);
	}

	function tryAgain(problem: string): void {
		if (closed) return;
		retry = setTimeout(connect, RETRY_MS);
		listener.onError?.(problem);
	}

	function connect(): void {
		open().catch((err) => {
			console.warn(`Could not open the ${name} stream`, err);
			tryAgain(NOT_CONNECTED);
		});
	}

	function send(data: Uint8Array<ArrayBuffer>): boolean {
		if (socket?.readyState !== WebSocket.OPEN) return false;
		socket.send(data);
		return true;
	}

	connect();
	return {
		input: (data) => send(inputMessage(data)),
		command: (command) => send(commandMessage(command)),
		close: () => {
			closed = true;
			clearTimeout(retry);
			socket?.close();
		},
	};
}
