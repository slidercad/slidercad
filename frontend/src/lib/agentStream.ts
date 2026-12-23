import { WAILS_RUNTIME_URL } from './desktopWindow';

/**
 * The connection to the AI agent SliderCAD runs, over a Wails stream. Only the desktop window has one:
 * it does not go through the HTTP API. internal/agent/manager.go is the other end.
 */

export interface AgentInfo {
	id: string;
	label: string;
	/** Whether it can reopen its last conversation. */
	can_continue: boolean;
	/** Whether a running session notices a changed skill. The others need a new one. */
	reloads_skills: boolean;
}

export interface AgentSessionInfo {
	/** Tells sessions apart. */
	id: number;
	agent_id: string;
	agent_label: string;
	can_continue: boolean;
	library_id: string;
	library_name: string;
	/** Where the agent started: the library's folder. */
	folder: string;
	/** In Unix milliseconds. */
	started_at: number;
	running: boolean;
	/** How it ended: stopped by SliderCAD, or by itself with an exit code. */
	stopped: boolean;
	exit_code: number;
}

export interface AgentState {
	/** Set until the agents on this computer are known. */
	looking: boolean;
	agents: AgentInfo[];
	/** The IDs of the agents the user has run, the latest first. */
	recent: string[];
	/** The one that runs, or the last one until another starts. */
	session: AgentSessionInfo | null;
	/** Why the last start failed. */
	error?: string;
}

/** A terminal's size, in characters. */
export interface TerminalSize {
	cols: number;
	rows: number;
}

export type AgentCommand =
	| { type: 'look' }
	| { type: 'stop' }
	| ({ type: 'resize' } & TerminalSize)
	| ({ type: 'start'; agent: string; library: string; continue: boolean } & TerminalSize);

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

export const commandMessage = (command: AgentCommand) => message(COMMAND, encoder.encode(JSON.stringify(command)));

export interface AgentListener {
	onState(state: AgentState): void;
	/** What the agent printed before this connection. It comes once, after the first state. */
	onHistory(output: Uint8Array): void;
	onOutput(output: Uint8Array): void;
}

export function readMessage(data: ArrayBuffer, listener: AgentListener): void {
	const bytes = new Uint8Array(data);
	if (bytes[0] === OUTPUT) listener.onOutput(bytes.subarray(1));
	else if (bytes[0] === HISTORY) listener.onHistory(bytes.subarray(1));
	else if (bytes[0] === STATE) listener.onState(JSON.parse(decoder.decode(bytes.subarray(1))) as AgentState);
}

export interface AgentConnection {
	/** Sends what the user typed. Lost while there is no connection, like the command. */
	input(data: string | Uint8Array): void;
	command(command: AgentCommand): void;
	close(): void;
}

const RETRY_MS = 1000;

/** Connects to SliderCAD's agent, and again whenever the connection is lost. */
export function connectToAgent(listener: AgentListener): AgentConnection {
	let socket: WebSocket | undefined;
	let retry: ReturnType<typeof setTimeout> | undefined;
	let closed = false;

	async function open(): Promise<void> {
		// Served by Wails, not part of the bundle.
		const { Stream } = (await import(/* @vite-ignore */ WAILS_RUNTIME_URL)) as {
			Stream: (name: string) => WebSocket;
		};
		if (closed) return;
		socket = Stream('agent');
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
