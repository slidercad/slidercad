<script lang="ts">
	import '@xterm/xterm/css/xterm.css';
	import '../assets/fonts/symbols-nerd-font.css';
	import { FitAddon } from '@xterm/addon-fit';
	import { Unicode11Addon } from '@xterm/addon-unicode11';
	import { WebLinksAddon } from '@xterm/addon-web-links';
	import { Terminal } from '@xterm/xterm';
	import { onMount } from 'svelte';
	import { safeText } from '../lib/agentRequests';
	import * as api from '../lib/api';
	import { copyText } from '../lib/clipboard';
	import type { PageTerminal, PaneSession } from '../lib/paneSession.svelte';
	import { studio } from '../lib/studioState.svelte';
	import { endTerminal } from '../lib/terminalEnd';
	import { terminalKey } from '../lib/terminalKeys';
	import { readTerminalTheme } from '../lib/terminalTheme';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';

	/**
	 * The terminal of a pane, in which its session's program runs. It is mounted once, when the pane is first
	 * shown, and stays, so what the program prints while the pane is collapsed is there afterwards. Loaded only
	 * then, as xterm is large. As it is, it suits a shell; the props are for what an AI agent wants otherwise.
	 */
	interface Props {
		session: Pick<PaneSession<never, never>, 'pane' | 'running' | 'attach' | 'input' | 'resize' | 'notice'>;
		/** Shift+Enter starts a new line in the prompt, rather than being Enter. */
		shiftEnterNewline?: boolean;
		/** Puts text in as a paste, without anything in it that could end the paste early. */
		paste?: (shown: Terminal, text: string) => void;
		/** A paste of a picture or file, with no text. */
		onPasteImage?: () => void;
		/** Types text for the user and sends it. */
		submit?: (shown: Terminal, ...request: Parameters<NonNullable<PageTerminal['submit']>>) => Promise<boolean>;
	}

	let {
		session,
		shiftEnterNewline = false,
		paste = (shown, text) => shown.paste(safeText(text, { lines: true })),
		onPasteImage,
		submit,
	}: Props = $props();

	const SCROLLBACK_LINES = 5000;
	/** How long a size must last before the program hears of it: each one makes it draw everything again. */
	const RESIZE_DELAY_MS = 80;
	/** The least contrast text gets on whatever the program puts behind it, which it chose without knowing the theme. */
	const MIN_CONTRAST = 4.5;

	/** For when the style of a pane that is not on screen yet does not say. */
	const DEFAULT_FONT_SIZE = 12;

	/** The symbols at the end of --terminal-font-family, and one of them, without which nothing is loaded. */
	const SYMBOLS_FONT = [`${DEFAULT_FONT_SIZE}px "Symbols Nerd Font Mono"`, '\ue0b0'] as const;

	/** A reset leaves the cursor hidden if it was. */
	const FULL_RESET = '\x1bc\x1b[?25h';

	let host: HTMLDivElement;
	const fit = new FitAddon();
	let onScreen = $derived(workspaceLayout.isOnScreen(session.pane));
	let usable = $derived(onScreen && session.running);
	let terminal = $state.raw<Terminal>();

	// Showing the pane, or starting a program in it, puts the user in the terminal. One that is hidden must
	// not get what they type.
	$effect(() => {
		const shown = terminal;
		if (!usable) shown?.blur();
		if (!shown || !usable) return;
		// After whatever opened the pane has moved the focus itself.
		const frame = requestAnimationFrame(() => shown.focus());
		return () => cancelAnimationFrame(frame);
	});

	// What was printed out of sight may not have been drawn.
	$effect(() => {
		void session.running;
		if (!terminal || !onScreen) return;
		fitTerminal();
		redraw(terminal);
	});

	// Panes drawn as cards have their own background. The rest of the theme is watched for below.
	$effect(() => {
		void studio.sectionStyle;
		if (terminal) terminal.options.theme = readTerminalTheme(host);
	});

	/** Without a size of its own, the pane would make the terminal 2 by 1 characters. */
	function fitTerminal() {
		if (host.clientWidth > 0 && host.clientHeight > 0) fit.fit();
	}

	function redraw(shown: Terminal) {
		shown.refresh(0, shown.rows - 1);
	}

	/**
	 * Draws again with a font that has just loaded. xterm keeps the width of each character it has drawn, also
	 * of the empty boxes there were before, until an option of its font changes: 700 is the bold it has already.
	 */
	function useLoadedFont(shown: Terminal) {
		shown.options.fontWeightBold = 700;
		if (!onScreen) return;
		fitTerminal();
		redraw(shown);
	}

	function handleKey(shown: Terminal, event: KeyboardEvent): boolean {
		const action = terminalKey(event, {
			mac: studio.os === 'darwin',
			hasSelection: shown.hasSelection(),
			shiftEnterNewline,
		});
		// Nothing to type into: the app has all its shortcuts.
		if (!session.running && action !== 'copy') return false;
		if (action === 'terminal') {
			// The terminal lets go of keys it has no use for, such as Ctrl+Shift+S, and the app would act on them.
			event.stopPropagation();
			return true;
		}
		if (event.type !== 'keydown') return false;
		if (action === 'copy') {
			event.preventDefault();
			if (!shown.hasSelection()) return false;
			void copyText(shown.getSelection()).then(() => shown.focus());
			shown.clearSelection();
		} else if (action === 'newline') {
			event.preventDefault();
			// Alt+Enter, by which programs know a new line from sending.
			session.input('\x1b\r');
		}
		// The webview answers a paste key with a paste event, and the window hears those for the app.
		return false;
	}

	function handlePaste(shown: Terminal, event: ClipboardEvent) {
		event.preventDefault();
		event.stopPropagation();
		const text = event.clipboardData?.getData('text/plain');
		if (text) paste(shown, text);
		else if (event.clipboardData?.files.length) onPasteImage?.();
	}

	function openLink(url: string) {
		if (url.startsWith('https://'))
			api.openExternalUrl(url).catch((err) => console.warn('Could not open link', err));
	}

	onMount(() => {
		const { fontFamily, fontSize } = getComputedStyle(host);
		const parsedFontSize = parseFloat(fontSize);
		const shown = new Terminal({
			allowProposedApi: true, // for the width of emoji, below
			cursorBlink: true,
			fontFamily,
			fontSize: parsedFontSize > 0 && Number.isFinite(parsedFontSize) ? parsedFontSize : DEFAULT_FONT_SIZE,
			linkHandler: {
				activate: (_event, url) => openLink(url),
				// The text of these links can be anything, so the tooltip says where they go.
				hover: (_event, url) => (host.title = url),
				leave: () => (host.title = ''),
			},
			minimumContrastRatio: MIN_CONTRAST,
			scrollback: SCROLLBACK_LINES,
			theme: readTerminalTheme(host),
			windowsPty: studio.os === 'windows' ? { backend: 'conpty' } : undefined,
		});
		shown.loadAddon(fit);
		shown.loadAddon(new WebLinksAddon((_event, url) => openLink(url)));
		shown.loadAddon(new Unicode11Addon());
		shown.unicode.activeVersion = '11';
		shown.open(host);
		fitTerminal();

		shown.attachCustomKeyEventHandler((event) => handleKey(shown, event));
		// While it shows old output, the terminal also answers what that asked it, such as its colours, and rings.
		let replaying = false;
		shown.onData((data) => {
			if (!replaying) session.input(data);
		});
		shown.onBinary((data) => session.input(Uint8Array.from(data, (char) => char.charCodeAt(0))));
		shown.onBell(() => {
			if (!replaying) session.notice();
		});
		const onPaste = (event: ClipboardEvent) => handlePaste(shown, event);
		host.addEventListener('paste', onPaste, true);

		let resizeTimer: ReturnType<typeof setTimeout> | undefined;
		shown.onResize(() => {
			clearTimeout(resizeTimer);
			resizeTimer = setTimeout(() => void session.resize(), RESIZE_DELAY_MS);
		});
		// Out of sight it has a size of its own, for which the agent need not draw.
		const sizes = new ResizeObserver(() => {
			if (onScreen) fitTerminal();
		});
		sizes.observe(host);
		let mounted = true;
		void document.fonts?.ready?.then(() => {
			if (mounted && onScreen) fitTerminal();
		});
		document.fonts?.load?.(...SYMBOLS_FONT).then(
			() => mounted && useLoadedFont(shown),
			(err) => console.warn('Could not load the terminal symbols', err),
		);
		// The theme and the user's own colours are both set on the root element.
		const colors = new MutationObserver(() => (shown.options.theme = readTerminalTheme(host)));
		colors.observe(document.documentElement, { attributeFilter: ['data-theme', 'style'] });

		const detach = session.attach({
			size: () => {
				fitTerminal();
				return { cols: shown.cols, rows: shown.rows };
			},
			write: (output) => shown.write(output),
			// In its turn among the output, unlike reset().
			clear: () => shown.write(FULL_RESET),
			replay: (output) => {
				shown.write('', () => (replaying = true));
				shown.write(output, () => (replaying = false));
			},
			end: () => endTerminal(shown),
			submit: submit && ((...request) => submit(shown, ...request)),
			focus: () => shown.focus(),
		});
		terminal = shown;
		return () => {
			mounted = false;
			detach();
			clearTimeout(resizeTimer);
			sizes.disconnect();
			colors.disconnect();
			host.removeEventListener('paste', onPaste, true);
			shown.dispose();
		};
	});
</script>

<div bind:this={host} class="pty-terminal__screen"></div>
