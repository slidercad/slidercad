<script lang="ts">
	import { loadTerminal } from '../lib/terminalLoader.svelte';
	import { terminalSession } from '../lib/terminalSession.svelte';
	import LucidePower from '~icons/lucide/power';
	import LucideTerminal from '~icons/lucide/terminal';
	import Alert from './Alert.svelte';
	import IconButton from './IconButton.svelte';
	import Pane from './Pane.svelte';
	import TerminalStart from './TerminalStart.svelte';
	import TerminalToolbar from './TerminalToolbar.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The user's own shell, for the odd job without leaving the app. It starts when the user opens the pane, not
	 * when that is on screen as SliderCAD starts, and then runs until they end it or quit. It has no part in the
	 * AI agent's work. Only the desktop app has this pane.
	 */

	let session = $derived(terminalSession.session);
	const terminal = loadTerminal(terminalSession, () => import('./PtyTerminal.svelte'));
</script>

{#snippet newTerminalButton()}
	<ToolbarButton
		icon={LucideTerminal}
		label="New Terminal"
		tone="primary"
		onclick={() => void terminalSession.start(session?.library_id)}
	/>
{/snippet}

<Pane pane="terminal" id="terminal-pane">
	{#snippet actions()}
		{#if session?.running}
			<IconButton label="End session" icon={LucidePower} onclick={() => terminalSession.stop()} />
		{/if}
	{/snippet}
	{#snippet toolbar()}
		{#if session || terminalSession.starting}
			<TerminalToolbar />
		{/if}
	{/snippet}
	{#if terminalSession.error || terminal.error}
		<div class="nav-pane__notice">
			<Alert variant="error">{terminalSession.error || terminal.error}</Alert>
		</div>
	{/if}
	{#if session && terminalSession.failed}
		<div class="nav-pane__notice">
			<Alert variant="warning" title="{session.shell_label} ended with an error (code {session.exit_code}).">
				{@render newTerminalButton()}
			</Alert>
		</div>
	{/if}
	<div
		class="pty-terminal"
		class:pty-terminal--idle={terminalSession.idle}
		class:pty-terminal--failed={terminalSession.failed}
	>
		{#if terminal.Terminal}
			<terminal.Terminal session={terminalSession} />
		{/if}
		{#if !session}
			<TerminalStart />
		{:else if terminalSession.idle}
			<div class="terminal-start">
				<p role="status">{session.shell_label} has ended.</p>
				{@render newTerminalButton()}
			</div>
		{/if}
	</div>
</Pane>
