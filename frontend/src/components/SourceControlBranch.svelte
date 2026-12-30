<script lang="ts">
	import { formatLastFetched, type GitAction } from '../lib/sourceControl';
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import type { GitLibraryStatus } from '../lib/types';
	import LucideArrowDown from '~icons/lucide/arrow-down';
	import LucideArrowUp from '~icons/lucide/arrow-up';
	import LucideCloudDownload from '~icons/lucide/cloud-download';
	import LucideGitBranch from '~icons/lucide/git-branch';
	import LucideRefreshCw from '~icons/lucide/refresh-cw';
	import Badge from './Badge.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/** The current branch, how far it is from its upstream, and what brings the two together. */
	interface Props {
		status: GitLibraryStatus;
		now: number;
	}

	let { status, now }: Props = $props();

	const PROGRESS: Record<GitAction, string> = {
		fetch: 'Fetching…',
		pull: 'Pulling…',
		push: 'Pushing…',
		sync: 'Syncing…',
		commit: 'Committing…',
	};

	let busy = $derived(sourceControl.busyAction !== null);
	let message = $derived(sourceControl.busyAction ? PROGRESS[sourceControl.busyAction] : sourceControl.actionNotice);
	let fetchedAt = $derived(status.last_fetched_at ? new Date(status.last_fetched_at).toLocaleString() : undefined);
</script>

<div class="source-control__line">
	<LucideGitBranch class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
	<span class="source-control__branch" title={status.branch}>{status.branch}</span>
	{#if status.detached}
		<Badge tone="warning" title="No branch is checked out">Detached</Badge>
	{/if}
	{#if status.unborn}
		<Badge title="This branch has no commits yet">Initial</Badge>
	{/if}
	<span class="path-text min-w-0 truncate" title={status.remote}>
		{status.upstream ?? 'No upstream branch'}
	</span>
	{#if status.ahead > 0}
		<span class="shrink-0" title="Commits to push">↑{status.ahead}</span>
	{/if}
	{#if status.behind > 0}
		<span class="shrink-0" title="Commits to pull">↓{status.behind}</span>
	{/if}
</div>
{#if status.nested_in_repo}
	<p
		class="hint"
		title="The library is a folder in a larger repository. Fetch, Pull and Push act on the whole branch."
	>
		Scoped to this library folder
	</p>
{/if}
<div class="source-control__buttons">
	<ToolbarButton
		icon={LucideCloudDownload}
		label="Fetch"
		title="Ask the remote for new commits, without changing any file"
		disabled={busy}
		onclick={() => void sourceControl.fetch()}
	/>
	<ToolbarButton
		icon={LucideArrowDown}
		label={status.behind > 0 ? `Pull (${status.behind})` : 'Pull'}
		title="Bring in the remote's commits, unless that needs a merge"
		disabled={busy}
		onclick={() => void sourceControl.pull()}
	/>
	{#if !status.read_only}
		<ToolbarButton
			icon={LucideArrowUp}
			label={status.ahead > 0 ? `Push (${status.ahead})` : 'Push'}
			title="Send your commits to the remote"
			disabled={busy}
			onclick={() => void sourceControl.push()}
		/>
		<ToolbarButton
			icon={LucideRefreshCw}
			label="Sync"
			title="Pull, then push"
			disabled={busy}
			onclick={() => void sourceControl.sync()}
		/>
	{/if}
</div>
<div class="hint source-control__line justify-between">
	<span title={fetchedAt}>{formatLastFetched(status.last_fetched_at, now)}</span>
	<span role="status">{message}</span>
</div>
