<script lang="ts">
	import { compareBlocked } from '../lib/comparison';
	import { comparison } from '../lib/comparisonState.svelte';
	import { pathBasename } from '../lib/paths';
	import { hasConflict, RESOLVE_CONFLICT_FIRST, statusMeta } from '../lib/sourceControl';
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import { studio } from '../lib/studioState.svelte';
	import type { GitFileChange, GitLibraryStatus } from '../lib/types';
	import LucideFiles from '~icons/lucide/files';
	import LucideGitCompare from '~icons/lucide/git-compare';
	import IconButton from './IconButton.svelte';
	import ModelRoleIcon from './ModelRoleIcon.svelte';
	import RowActionButton from './RowActionButton.svelte';
	import RowBadge from './RowBadge.svelte';
	import SourceControlCommitForm from './SourceControlCommitForm.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/** The library's changed files by the model they belong to. A click on one shows what changed in it. */
	interface Props {
		status: GitLibraryStatus;
	}

	let { status }: Props = $props();

	let editable = $derived(!status.read_only);
	let selected = $derived(new Set(sourceControl.selectedPaths));
	let selectable = $derived(selectablePaths(status.changes));
	let allSelected = $derived(selected.size === selectable.length);

	/** A conflict has to be resolved before it can be committed. */
	function selectablePaths(changes: GitFileChange[]): string[] {
		return changes.filter((change) => change.status !== 'conflicted').map(({ path }) => path);
	}

	/** Where a file is, after its name. A renamed one says what it was. */
	function origin({ path, orig_path }: GitFileChange): string {
		return orig_path ? `${orig_path} → ${path}` : path.slice(0, Math.max(0, path.lastIndexOf('/')));
	}
</script>

{#snippet compareButton(modelId: string, label: string, changes: GitFileChange[])}
	{@const compared = comparison.modelId === modelId}
	{@const blocked = compareBlocked(
		studio.models.find(({ id }) => id === modelId),
		changes,
	)}
	<IconButton
		icon={LucideGitCompare}
		label="Compare {label} with the last commit"
		title={compared ? 'Close the comparison' : blocked || undefined}
		pressed={compared}
		quiet={!compared}
		class={compared ? 'text-primary-text' : ''}
		disabled={Boolean(blocked) && !compared}
		onclick={() => comparison.toggle(modelId)}
	/>
{/snippet}

{#snippet checkbox(label: string, paths: string[])}
	{@const included = paths.filter((path) => selected.has(path)).length}
	<span class="flex shrink-0 items-center" title={paths.length === 0 ? RESOLVE_CONFLICT_FIRST : undefined}>
		<input
			type="checkbox"
			class="checkbox checkbox-xs"
			aria-label={label}
			checked={included > 0 && included === paths.length}
			indeterminate={included > 0 && included < paths.length}
			disabled={paths.length === 0}
			onchange={(e) => sourceControl.selectPaths(paths, e.currentTarget.checked)}
		/>
	</span>
{/snippet}

<section class="nav-pane__section" aria-label="Changes">
	<div class="nav-pane__band source-control__heading">
		<h3>
			Changes
			{#if editable && status.changes.length > 0}
				<span class="source-control__count">{selected.size} of {status.changes.length} selected</span>
			{:else if status.changes.length > 0}
				<span class="source-control__count">{status.changes.length}</span>
			{/if}
		</h3>
		{#if editable && selectable.length > 0}
			<ToolbarButton
				label={allSelected ? 'Select None' : 'Select All'}
				onclick={() => sourceControl.selectPaths(selectable, !allSelected)}
			/>
		{/if}
	</div>
	<div class="nav-pane__section-body">
		{#if editable && status.changes.length > 0}
			<SourceControlCommitForm />
		{/if}
		{#each sourceControl.groups as group (group.modelId ?? '')}
			<div class="source-control__row source-control__row--group">
				{#if editable}
					{@render checkbox(`Commit all of ${group.label}`, selectablePaths(group.changes))}
				{/if}
				{#if group.role}
					<ModelRoleIcon role={group.role} />
				{:else}
					<LucideFiles class="h-3.5 w-3.5 shrink-0 opacity-70" aria-hidden="true" />
				{/if}
				<span class="min-w-0 flex-1 truncate" title={group.label}>{group.label}</span>
				{#if group.modelId}
					{@render compareButton(group.modelId, group.label, group.changes)}
				{/if}
				{#if editable && group.modelId}
					<RowActionButton
						kind="discard"
						label="Discard the changes to {group.label}"
						title={hasConflict(group.changes) ? RESOLVE_CONFLICT_FIRST : undefined}
						disabled={hasConflict(group.changes) || sourceControl.busyAction !== null}
						onclick={() => sourceControl.askToDiscard(group)}
					/>
				{/if}
			</div>
			{#each group.changes as change (change.path)}
				{@const meta = statusMeta(change.status)}
				<div class="source-control__row source-control__row--file">
					{#if editable}
						{@render checkbox(`Commit ${change.path}`, selectablePaths([change]))}
					{/if}
					<button
						type="button"
						class="source-control__file"
						title="{change.orig_path ? origin(change) : change.path} ({meta.label})"
						onclick={() => void sourceControl.openDiff(change)}
					>
						<span class="max-w-full shrink-0 truncate" class:line-through={change.status === 'deleted'}>
							{pathBasename(change.path)}
						</span>
						<span class="path-text min-w-0 flex-1 truncate">{origin(change)}</span>
						<RowBadge tone={meta.tone} title={meta.label}>{meta.letter}</RowBadge>
					</button>
				</div>
			{/each}
		{:else}
			<p class="nav-tree__message hint">Working tree clean</p>
		{/each}
	</div>
</section>
