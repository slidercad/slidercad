<script lang="ts">
	import * as api from '../lib/api';
	import { BUG_REPORT_URL } from '../lib/diagnostics';
	import { errorMessage } from '../lib/errors';
	import { studio } from '../lib/studioState.svelte';
	import DiagnosticsButton from './DiagnosticsButton.svelte';
	import DocLink from './DocLink.svelte';

	let error = $state('');

	async function openLogFolder(): Promise<void> {
		error = '';
		try {
			await api.openLogFolder();
		} catch (err) {
			error = errorMessage(err);
		}
	}
</script>

<p class="text-xs opacity-75">
	If something goes wrong, save a diagnostics file and attach it to a bug report. Nothing is sent anywhere.
</p>
<div class="flex flex-wrap items-center gap-2">
	<DiagnosticsButton class="btn-primary btn-sm" />
	{#if studio.hasDesktop}
		<button type="button" class="btn btn-ghost btn-sm" onclick={() => void openLogFolder()}>
			Open Log Folder
		</button>
	{/if}
</div>
{#if error}
	<p class="hint hint--error">{error}</p>
{/if}
<p><DocLink href={BUG_REPORT_URL}>Report a Bug</DocLink></p>
