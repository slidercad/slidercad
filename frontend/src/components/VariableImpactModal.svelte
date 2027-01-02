<script lang="ts">
	import type { VariableImpact } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import ParamDiffTable from './ParamDiffTable.svelte';
	let {
		impact,
		title,
		busy,
		stale,
		error,
		onclose,
		apply,
	}: {
		impact: VariableImpact;
		title: string;
		busy: boolean;
		stale: boolean;
		error: string;
		onclose: () => void;
		apply: () => void;
	} = $props();
</script>

<DialogShell open title="Review Library Changes" subtitle={title} {busy} {onclose}>
	<div class="space-y-3 text-xs">
		{#if stale}<Alert variant="warning">The library changed. Review the new changes before applying.</Alert>{/if}
		{#if impact.problems.length}
			<Alert variant="error" title="Cannot apply these changes">
				{#each impact.problems as problem}<p>{problem}</p>{/each}
			</Alert>
		{/if}
		{#if impact.unchecked.length}
			<Alert variant="warning" title="Could not check or update">
				{#each impact.unchecked as item}<p>{item.model_name || item.model_id} — {item.reason}</p>{/each}
			</Alert>
		{/if}
		{#if impact.presets.length}
			<h3 class="font-semibold">Affected presets</h3>
			{#if impact.presets.some((p) => p.resets_verification)}
				<p class="hint">Marked presets become unverified. Verification notes are kept.</p>
			{/if}
			<ul class="space-y-1">
				{#each impact.presets as preset}
					<li title={preset.model_id}>
						{preset.model_name} · {preset.preset_label} · <code>{preset.field_paths.join(', ')}</code>
						{#if preset.resets_verification}<strong> — Resets verification</strong>{/if}
					</li>
				{/each}
			</ul>
		{/if}
		{#if impact.source_changes.length}
			<h3 class="font-semibold">Source changes</h3>
			<ParamDiffTable rows={impact.source_changes.map((ch) => ({ ...ch, path: ch.file + ' · ' + ch.path }))} />
		{/if}
		{#if error}<Alert variant="error">{error}</Alert>{/if}
	</div>
	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={onclose}>Cancel</button>
			<button
				type="button"
				class="btn btn-primary btn-sm"
				disabled={busy || impact.problems.length > 0}
				onclick={apply}
			>
				Apply Changes
			</button>
		</div>
	{/snippet}
</DialogShell>
