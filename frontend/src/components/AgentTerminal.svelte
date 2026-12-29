<script lang="ts">
	import type { Terminal } from '@xterm/xterm';
	import { safeText } from '../lib/agentRequests';
	import { agentSession } from '../lib/agentSession.svelte';
	import { studio } from '../lib/studioState.svelte';
	import { submit } from '../lib/terminalSubmit';
	import PtyTerminal from './PtyTerminal.svelte';

	/** The terminal the AI agent runs in, with what agents take that a shell does not. */

	/** Agents take a paste whole. One that does not know pastes would run each line. */
	function paste(shown: Terminal, text: string) {
		shown.paste(safeText(text, { lines: shown.modes.bracketedPasteMode }));
	}

	/** An agent reads a copied picture from the clipboard itself, when it gets the key for that. */
	function pasteImage() {
		const altV = studio.os === 'windows' && agentSession.session?.agent_id === 'claude';
		agentSession.input(altV ? '\x1bv' : '\x16');
	}
</script>

<PtyTerminal
	session={agentSession}
	shiftEnterNewline
	{paste}
	onPasteImage={pasteImage}
	submit={(shown, text, wanted) =>
		submit(
			shown,
			text,
			() => paste(shown, text),
			() => agentSession.input('\r'),
			wanted,
		)}
/>
