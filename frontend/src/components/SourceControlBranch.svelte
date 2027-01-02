<script lang="ts">
	import { formatLastFetched, type GitAction } from '../lib/sourceControl';
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import type { GitLibraryStatus } from '../lib/types';
	import LucideArrowDown from '~icons/lucide/arrow-down';
	import LucideArrowUp from '~icons/lucide/arrow-up';
	import LucideCloudDownload from '~icons/lucide/cloud-download';
	import LucideGitPullRequest from '~icons/lucide/git-pull-request';
	import LucideRefreshCw from '~icons/lucide/refresh-cw';
	import ToolbarButton from './ToolbarButton.svelte';

	/** What brings the current branch and its upstream together, how far apart they are, and how that went. */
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
		discard: 'Discarding…',
	};

	let busy = $derived(sourceControl.busyAction !== null);
	let message = $derived(sourceControl.busyAction ? PROGRESS[sourceControl.busyAction] : sourceControl.actionNotice);
	let pullRequestsUrl = $derived(status.pull_requests_url);
	let fetchedAt = $derived(status.last_fetched_at ? new Date(status.last_fetched_at).toLocaleString() : undefined);
</script>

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
	{#if pullRequestsUrl}
		<ToolbarButton
			icon={LucideGitPullRequest}
			label="Pull Requests"
			title="See the repository's pull requests on GitHub"
			external
			onclick={() => void sourceControl.openPage(pullRequestsUrl)}
		/>
	{/if}
</div>
<p class="hint">
	<span role="status">{message}</span>
	{#if !message}
		<span title={fetchedAt}>{formatLastFetched(status.last_fetched_at, now)}</span>
	{/if}
</p>
