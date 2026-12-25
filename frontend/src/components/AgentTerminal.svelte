<script lang="ts">
	import '@xterm/xterm/css/xterm.css';
	import { FitAddon } from '@xterm/addon-fit';
	import { Unicode11Addon } from '@xterm/addon-unicode11';
	import { WebLinksAddon } from '@xterm/addon-web-links';
	import { WebglAddon } from '@xterm/addon-webgl';
	import { Terminal } from '@xterm/xterm';
	import { onMount } from 'svelte';
	import { safeText } from '../lib/agentRequests';
	import { agentSession } from '../lib/agentSession.svelte';
	import * as api from '../lib/api';
	import { copyText } from '../lib/clipboard';
	import { studio } from '../lib/studioState.svelte';
	import { endTerminal } from '../lib/terminalEnd';
	import { terminalKey } from '../lib/terminalKeys';
	import { submit } from '../lib/terminalSubmit';
	import { readTerminalTheme } from '../lib/terminalTheme';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';

	/**
	 * The terminal the AI agent runs in. It is mounted once, when the pane is first shown, and stays, so what
	 * the agent prints while the pane is collapsed is there afterwards. Loaded only then, as xterm is large.
	 */

	const SCROLLBACK_LINES = 5000;
	/** How long a size must last before the agent hears of it: each one makes it draw everything again. */
	const RESIZE_DELAY_MS = 80;
	/** The least contrast text gets on whatever the agent puts behind it, which it chose without knowing the theme. */
	const MIN_CONTRAST = 4.5;

	/** A reset leaves the cursor hidden if it was. */
	const FULL_RESET = '\x1bc\x1b[?25h';

	let host: HTMLDivElement;
	const fit = new FitAddon();
	let onScreen = $derived(workspaceLayout.isOpen('agent'));
	/** Whether the terminal takes the size of the pane. During a drag that changes with every place passed. */
	let fits = $derived(onScreen && workspaceLayout.drag === null);
	let usable = $derived(onScreen && agentSession.running && !agentSession.choosing);
	let terminal = $state.raw<Terminal>();

	// Showing the pane, or starting an agent in it, puts the user in the terminal. One that is hidden must
	// not get what they type.
	$effect(() => {
		const shown = terminal;
		if (!usable) shown?.blur();
		if (!shown || !usable) return;
		// After whatever opened the pane has moved the focus itself.
		const frame = requestAnimationFrame(() => shown.focus());
		return () => cancelAnimationFrame(frame);
	});

	$effect(() => {
		if (terminal && fits) fit.fit();
	});

	// Panes drawn as cards have their own background. The rest of the theme is watched for below.
	$effect(() => {
		void studio.sectionStyle;
		if (terminal) terminal.options.theme = readTerminalTheme(host);
	});

	/** Text goes in as a paste, which agents take whole. One that does not know pastes would run each line. */
	function paste(shown: Terminal, text: string) {
		shown.paste(safeText(text, { lines: shown.modes.bracketedPasteMode }));
	}

	function handleKey(shown: Terminal, event: KeyboardEvent): boolean {
		const action = terminalKey(event, { mac: studio.os === 'darwin', hasSelection: shown.hasSelection() });
		// Nothing to type into: the app has all its shortcuts.
		if (!agentSession.running && action !== 'copy') return false;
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
			// Alt+Enter, by which agents know a new line from sending.
			agentSession.input('\x1b\r');
		}
		// The webview answers a paste key with a paste event, and the window hears those for the app.
		return false;
	}

	function handlePaste(shown: Terminal, event: ClipboardEvent) {
		event.preventDefault();
		event.stopPropagation();
		const text = event.clipboardData?.getData('text/plain');
		if (text) paste(shown, text);
		// An agent reads a copied picture from the clipboard itself, when it gets the key for that.
		else if (event.clipboardData?.files.length) {
			const altV = studio.os === 'windows' && agentSession.session?.agent_id === 'claude';
			agentSession.input(altV ? '\x1bv' : '\x16');
		}
	}

	function openLink(url: string) {
		if (url.startsWith('https://'))
			api.openExternalUrl(url).catch((err) => console.warn('Could not open link', err));
	}

	onMount(() => {
		const { fontFamily, fontSize } = getComputedStyle(host);
		const shown = new Terminal({
			allowProposedApi: true, // for the width of emoji, below
			cursorBlink: true,
			fontFamily,
			fontSize: parseFloat(fontSize),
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
		try {
			const webgl = new WebglAddon();
			// Without it the terminal draws with plain elements, only slower.
			webgl.onContextLoss(() => webgl.dispose());
			shown.loadAddon(webgl);
		} catch (err) {
			console.warn('The terminal draws without WebGL', err);
		}
		fit.fit();

		shown.attachCustomKeyEventHandler((event) => handleKey(shown, event));
		// While it shows old output, the terminal also answers what that asked it, such as its colours, and rings.
		let replaying = false;
		shown.onData((data) => {
			if (!replaying) agentSession.input(data);
		});
		shown.onBinary((data) => agentSession.input(Uint8Array.from(data, (char) => char.charCodeAt(0))));
		shown.onBell(() => {
			if (!replaying) agentSession.notice();
		});
		const onPaste = (event: ClipboardEvent) => handlePaste(shown, event);
		host.addEventListener('paste', onPaste, true);

		let resizeTimer: ReturnType<typeof setTimeout> | undefined;
		shown.onResize(() => {
			clearTimeout(resizeTimer);
			resizeTimer = setTimeout(() => void agentSession.resize(), RESIZE_DELAY_MS);
		});
		// Out of sight it has a size of its own, for which the agent need not draw.
		const sizes = new ResizeObserver(() => {
			if (fits) fit.fit();
		});
		sizes.observe(host);
		// The theme and the user's own colours are both set on the root element.
		const colors = new MutationObserver(() => (shown.options.theme = readTerminalTheme(host)));
		colors.observe(document.documentElement, { attributeFilter: ['data-theme', 'style'] });

		const detach = agentSession.attach({
			size: () => {
				fit.fit();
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
			submit: (text, wanted) =>
				submit(
					shown,
					text,
					() => paste(shown, text),
					() => agentSession.input('\r'),
					wanted,
				),
			focus: () => shown.focus(),
		});
		terminal = shown;
		return () => {
			detach();
			clearTimeout(resizeTimer);
			sizes.disconnect();
			colors.disconnect();
			host.removeEventListener('paste', onPaste, true);
			shown.dispose();
		};
	});
</script>

<div bind:this={host} class="agent-terminal__screen"></div>
