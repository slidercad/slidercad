<script lang="ts">
	import type { RefactorDraft } from '../lib/refactorDraft.svelte';
	import Alert from './Alert.svelte';
	import FileRefList from './FileRefList.svelte';

	/** What a rename or move would do, as its dialog shows it before the user confirms. */
	interface Props {
		draft: RefactorDraft;
		/** The library that what moves is in. */
		libraryId: string;
	}

	let { draft, libraryId }: Props = $props();

	const MAX_COMPANIONS = 5;

	let preview = $derived(draft.preview);
	let otherLibrary = $derived(preview && preview.target_library_id !== libraryId ? preview.target_library_name : '');
	let unnamedCompanions = $derived(Math.max(0, (preview?.companion_files.length ?? 0) - MAX_COMPANIONS));

	const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`;
</script>

{#if draft.loading}
	<p class="hint" role="status">Checking imports…</p>
{:else if preview && !preview.changed}
	<p class="hint">It is already there.</p>
{:else if preview}
	<div class="space-y-3 text-xs">
		<p class="path-text break-all">
			{preview.source_path} → {otherLibrary ? `${otherLibrary}: ` : ''}{preview.target_path}
		</p>

		{#if preview.moved_models.length > 1}
			<p class="hint">{preview.moved_models.length} models move along.</p>
		{/if}
		{#if preview.companion_files.length > 0}
			<p class="hint break-words">
				Files that go along:
				<span class="font-mono">{preview.companion_files.slice(0, MAX_COMPANIONS).join(', ')}</span>
				{#if unnamedCompanions > 0}
					and {unnamedCompanions} more
				{/if}
			</p>
		{/if}
		{#if preview.user_presets_count > 0}
			<p class="hint">Your presets for {count(preview.user_presets_count, 'model')} go along.</p>
		{/if}

		{#if preview.rewrites.length > 0}
			<details open>
				<summary class="cursor-pointer font-semibold">
					Imports to update in {count(preview.rewrites.length, 'file')}
				</summary>
				<ul class="mt-1 max-h-40 space-y-2 overflow-y-auto">
					{#each preview.rewrites as file (`${file.library_id}/${file.path}`)}
						<li>
							<div class="font-mono break-all">
								{file.library_id === libraryId ? '' : `${file.library_name}: `}{file.path}
							</div>
							{#each file.changes as change (change.line)}
								<div class="refactor-change">
									<span class="refactor-change__line">{change.line}</span>
									<div>
										<del class="refactor-change__old">{change.old_text}</del>
										<ins class="refactor-change__new">{change.new_text}</ins>
									</div>
								</div>
							{/each}
						</li>
					{/each}
				</ul>
			</details>
		{/if}

		{#if preview.unrewritable.length > 0}
			<Alert variant="error" title="Some imports cannot be rewritten automatically">
				<FileRefList files={preview.unrewritable} homeLibraryId={libraryId} />
			</Alert>
		{/if}
		{#if preview.read_only_importers.length > 0}
			<Alert
				variant="warning"
				title="Files in read-only libraries import from this and won't be updated automatically"
			>
				<FileRefList files={preview.read_only_importers} />
			</Alert>
		{/if}
		{#if !preview.imports_checked}
			<Alert variant="warning" compact>Not every file could be checked for imports, so there may be more.</Alert>
		{/if}
	</div>
{/if}
{#if draft.error}
	<Alert variant="error" compact>{draft.error}</Alert>
{/if}
