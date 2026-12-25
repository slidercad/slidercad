<script lang="ts">
	/**
	 * Settings → Python: where the `slidercad-cli` command lives and whether a
	 * terminal finds it by name. On macOS it offers to link it into
	 * /usr/local/bin, as VS Code does for `code`.
	 */
	import * as api from '../lib/api';
	import { cliStatusHint } from '../lib/cliCommand';
	import { Copier } from '../lib/copier.svelte';
	import { errorMessage } from '../lib/errors';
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
	const copier = new Copier();

	export async function refresh(): Promise<void> {
		error = '';
		try {
			status = await api.getCliStatus();
		} catch (err) {
			error = errorMessage(err);
		}
	}

	async function install(): Promise<void> {
		installing = true;
		error = '';
		try {
			status = await api.installCli();
		} catch (err) {
			error = errorMessage(err);
		} finally {
			installing = false;
		}
	}
</script>

{#if status}
	<FormField label="Command Line" for={status.path ? 'settings-cli-path' : undefined}>
		{#snippet help()}
			Checks, exports and previews models from a terminal; coding agents use it to check their work.
			{cliStatusHint(status!, studio.os)}
		{/snippet}
		{#if status.path}
			{@const path = status.path}
			<PathInput
				id="settings-cli-path"
				value={path}
				readonly
				actionLabel={copier.copied ? 'Copied' : 'Copy'}
				onaction={() => void copier.copy(path)}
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
