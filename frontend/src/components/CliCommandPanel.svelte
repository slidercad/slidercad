<script lang="ts">
	/**
	 * Settings → Python: where the `slidercad-cli` command lives and whether a
	 * terminal finds it by name. On macOS it offers to link it into
	 * /usr/local/bin, as VS Code does for `code`.
	 */
	import * as api from '../lib/api';
	import { copyText } from '../lib/clipboard';
	import { cliStatusHint } from '../lib/cliCommand';
	import { studio } from '../lib/studioState.svelte';
	import type { CliStatus } from '../lib/types';
	import FormField from './FormField.svelte';
	import PathInput from './PathInput.svelte';

	interface Props {
		disabled?: boolean;
	}

	let { disabled = false }: Props = $props();

	let status = $state<CliStatus | null>(null);
	let installing = $state(false);
	let error = $state('');
	let copied = $state(false);
	let copiedTimer: ReturnType<typeof setTimeout> | undefined;

	export async function refresh(): Promise<void> {
		error = '';
		try {
			status = await api.getCliStatus();
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		}
	}

	async function install(): Promise<void> {
		installing = true;
		error = '';
		try {
			status = await api.installCli();
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		} finally {
			installing = false;
		}
	}

	async function copyPath(): Promise<void> {
		if (!status?.path) return;
		await copyText(status.path);
		copied = true;
		clearTimeout(copiedTimer);
		copiedTimer = setTimeout(() => (copied = false), 1500);
	}
</script>

{#if status}
	<FormField label="Command Line" for={status.path ? 'settings-cli-path' : undefined}>
		{#snippet help()}
			Checks, exports and previews models from a terminal; coding agents use it to check their work.
			{cliStatusHint(status!, studio.os)}
		{/snippet}
		{#if status.path}
			<PathInput
				id="settings-cli-path"
				value={status.path}
				readonly
				actionLabel={copied ? 'Copied' : 'Copy'}
				onaction={() => void copyPath()}
			/>
			{#if status.can_install}
				<button
					type="button"
					class="btn mt-2 btn-sm"
					disabled={disabled || installing}
					onclick={() => void install()}
				>
					{installing ? 'Installing…' : `Install ${status.command} Command`}
				</button>
			{/if}
		{/if}
	</FormField>
{/if}
{#if error}
	<p class="hint hint--error">{error}</p>
{/if}
