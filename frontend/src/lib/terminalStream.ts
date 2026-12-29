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
}

export function readMessage<State>(data: ArrayBuffer, listener: StreamListener<State>): void {
	const bytes = new Uint8Array(data);
	if (bytes[0] === OUTPUT) listener.onOutput(bytes.subarray(1));
	else if (bytes[0] === HISTORY) listener.onHistory(bytes.subarray(1));
	else if (bytes[0] === STATE) listener.onState(JSON.parse(decoder.decode(bytes.subarray(1))) as State);
}

export interface StreamConnection<Command> {
	/** Sends what the user typed. Lost while there is no connection, like the command. */
	input(data: string | Uint8Array): void;
	command(command: SharedCommand | Command): void;
	close(): void;
}

const RETRY_MS = 1000;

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
		socket = Stream(name);
		socket.onmessage = (event) => readMessage(event.data as ArrayBuffer, listener);
		socket.onclose = tryAgain;
	}

	function tryAgain(): void {
		if (!closed) retry = setTimeout(connect, RETRY_MS);
	}

	function connect(): void {
		open().catch(tryAgain);
	}

	function send(data: Uint8Array<ArrayBuffer>): void {
		if (socket?.readyState === WebSocket.OPEN) socket.send(data);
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
