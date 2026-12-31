<script lang="ts">
	import { formatRelativeTime } from '../lib/sourceControl';
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import Badge from './Badge.svelte';

	/** The latest commits that touched the library, and which of them the remote does not have. */
	interface Props {
		now: number;
	}

	let { now }: Props = $props();

	/** Only the full state has the commits. */
	let detail = $derived(sourceControl.detail?.library_id === sourceControl.libraryId ? sourceControl.detail : null);
</script>

<section class="nav-pane__section" aria-label="Recent commits">
	<div class="nav-pane__band source-control__heading">
		<h3>Recent commits</h3>
	</div>
	<div class="nav-pane__section-body">
		{#if !detail}
			<p class="nav-tree__message hint">Loading commits…</p>
		{:else}
			<ul>
				{#each detail.commits as commit (commit.sha)}
					<li class="source-control__commit">
						<div class="source-control__line">
							<span class="min-w-0 flex-1 truncate" title={commit.subject}>{commit.subject}</span>
							{#if commit.unpushed}
								<Badge tone="info" size="compact" title="The remote does not have this commit yet">
									Unpushed
								</Badge>
							{/if}
						</div>
						<div class="source-control__line">
							<span class="path-text shrink-0">{commit.short_sha}</span>
							<span class="hint min-w-0 truncate" title={new Date(commit.date).toLocaleString()}>
								{commit.author}, {formatRelativeTime(commit.date, now)}
							</span>
						</div>
					</li>
				{:else}
					<li class="nav-tree__message hint">No commits yet</li>
				{/each}
			</ul>
		{/if}
	</div>
</section>
