<script module lang="ts">
	export interface LibraryDraft {
		uid: string;
		id: string;
		name: string;
		path: string;
		modelCount?: number;
		/** Undefined when the folder has not been inspected yet. */
		hasAgentsMD?: boolean;
		readOnly?: boolean;
		/** Its folder does not exist yet. Whoever saves the list creates it. */
		isNew?: boolean;
	}

	let uidCounter = 0;

	export function nextLibraryDraftUid(): string {
		uidCounter += 1;
		return `lib-draft-${uidCounter}`;
	}
</script>

<script lang="ts">
	import RowActionButton from './RowActionButton.svelte';
	import type { Snippet } from 'svelte';
	import * as api from '../lib/api';
	import { pathBasename, pathDirname, pathsEqual, suggestLibraryName } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideChevronUp from '~icons/lucide/chevron-up';
	import LucideFolderInput from '~icons/lucide/folder-input';
	import LucideLock from '~icons/lucide/lock';
	import LucideLockOpen from '~icons/lucide/lock-open';
	import RowBadge from './RowBadge.svelte';
	import IconButton from './IconButton.svelte';
	import PathInput from './PathInput.svelte';

	interface Props {
		libraries: LibraryDraft[];
		title: string;
		subtitle?: Snippet;
		emptyState?: Snippet;
		busy?: boolean;
		os?: string;
		reorderable?: boolean;
		libraryErrors?: Record<string, string>;
		/** Extra buttons before the add-folder button, which stays last. */
		headerActions?: Snippet;
		/** Content between the header and the rows, such as a form a header button opened. */
		headerPanel?: Snippet;
		/** Extra content under a row, such as its update state. */
		rowFooter?: Snippet<[LibraryDraft]>;
		/** Status icons shown just before a row's padlock, such as where it came from. */
		rowIcons?: Snippet<[LibraryDraft]>;
		/** Badges on the right of a row, just before its model count, such as its update state. */
		rowBadges?: Snippet<[LibraryDraft]>;
		onChange?: () => void;
		onError?: (message: string) => void;
	}

	let {
		libraries = $bindable<LibraryDraft[]>([]),
		title,
		subtitle,
		emptyState,
		busy = false,
		os = studio.os,
		reorderable = false,
		libraryErrors = {},
		headerActions,
		headerPanel,
		rowFooter,
		rowIcons,
		rowBadges,
		onChange,
		onError,
	}: Props = $props();

	let manualPathInput = $state('');

	async function appendLibraryPath(rawPath: string): Promise<boolean> {
		const clean = rawPath.trim();
		if (!clean) return false;
		onError?.('');
		const inspect = await api.inspectSetupDir(clean).catch(() => null);
		const resolvedPath = inspect?.ok && inspect.info.path ? inspect.info.path : clean;
		if (libraries.some((l) => pathsEqual(l.path, clean, os) || pathsEqual(l.path, resolvedPath, os))) {
			onError?.('That library is already added.');
			return false;
		}
		libraries = [
			...libraries,
			{
				uid: nextLibraryDraftUid(),
				id: '',
				name: suggestLibraryName(
					resolvedPath,
					libraries.map((l) => l.name),
				),
				path: resolvedPath,
				modelCount: inspect?.ok ? inspect.info.model_count : undefined,
				hasAgentsMD: inspect?.ok ? inspect.info.has_agents_md : undefined,
				// A folder that says where it is published was most likely downloaded, not written here.
				readOnly: Boolean(inspect?.ok && inspect.info.source),
			},
		];
		onChange?.();
		return true;
	}

	const LAST_BROWSE_DIR_KEY = 'slidercad-last-library-browse-dir';

	function getLastBrowseDir(): string {
		try {
			return localStorage.getItem(LAST_BROWSE_DIR_KEY) ?? '';
		} catch {
			return '';
		}
	}

	function setLastBrowseDir(dir: string): void {
		if (!dir) return;
		try {
			localStorage.setItem(LAST_BROWSE_DIR_KEY, dir);
		} catch {
			// ignore storage errors
		}
	}

	async function handleAddFolder() {
		onError?.('');
		try {
			const startDir = getLastBrowseDir() || (libraries[0]?.path ? pathDirname(libraries[0].path) : '');
			const resp = await api.browseProject(startDir);
			if (!resp.cancelled && resp.path) {
				setLastBrowseDir(pathDirname(resp.path));
				await appendLibraryPath(resp.path);
			}
		} catch (err) {
			onError?.(err instanceof Error ? err.message : String(err));
		}
	}

	async function handleAddManualPath() {
		try {
			if (await appendLibraryPath(manualPathInput)) {
				manualPathInput = '';
			}
		} catch (err) {
			onError?.(err instanceof Error ? err.message : String(err));
		}
	}

	function moveLibrary(index: number, delta: -1 | 1) {
		const target = index + delta;
		if (target < 0 || target >= libraries.length) return;
		const next = [...libraries];
		const [item] = next.splice(index, 1);
		next.splice(target, 0, item);
		libraries = next;
		onChange?.();
	}

	function toggleReadOnly(lib: LibraryDraft) {
		lib.readOnly = !lib.readOnly;
		onChange?.();
	}

	function removeLibrary(uid: string) {
		libraries = libraries.filter((l) => l.uid !== uid);
		onChange?.();
	}
</script>

<div class="space-y-2">
	<div class="flex items-start justify-between gap-2">
		<div>
			<span class="form-field__label">
				{title} ({libraries.length})
			</span>
			{#if subtitle}
				{@render subtitle()}
			{/if}
		</div>
		<div class="flex shrink-0 items-center gap-1">
			{#if headerActions}
				{@render headerActions()}
			{/if}
			{#if studio.hasDesktop}
				<IconButton
					icon={LucideFolderInput}
					label="Add a library folder…"
					size="header"
					disabled={busy}
					onclick={handleAddFolder}
				/>
			{/if}
		</div>
	</div>

	{#if headerPanel}
		{@render headerPanel()}
	{/if}

	{#if libraries.length === 0}
		{#if emptyState}
			{@render emptyState()}
		{/if}
	{:else}
		<!-- Rows share the list's columns (subgrid), so names line up whatever badges a row shows. -->
		<div class="library-list">
			{#each libraries as lib, idx (lib.uid)}
				{@const libErr = lib.id ? libraryErrors[lib.id] : ''}
				<div class="library-list__row" data-library-id={lib.id || undefined}>
					<div class="library-list__line">
						<input
							type="text"
							bind:value={lib.name}
							disabled={busy}
							oninput={() => onChange?.()}
							placeholder={pathBasename(lib.path) || 'Library name'}
							aria-label="Library display name"
							class="input-bordered input min-w-0 text-xs font-medium input-xs"
						/>
						<!-- State badges sit on the right, as in Agent Skills, but before the count, so the
						     count stays beside the buttons on every row whether or not it has a badge. -->
						<div class="library-list__badges">
							{#if rowBadges}
								{@render rowBadges(lib)}
							{/if}
						</div>
						<div class="library-list__count">
							{#if lib.modelCount !== undefined && !libErr}
								<RowBadge title="{lib.modelCount} model{lib.modelCount === 1 ? '' : 's'}">
									{lib.modelCount}
								</RowBadge>
							{/if}
						</div>
						<div class="flex shrink-0 items-center gap-0.5">
							{#if rowIcons}
								{@render rowIcons(lib)}
							{/if}
							<!-- Locked reads strongly and unlocked dimmed: most libraries are downloaded and locked. -->
							<IconButton
								label={lib.readOnly ? 'Allow editing this library' : 'Make this library read-only'}
								title={lib.readOnly
									? 'Read-only: SliderCAD will not change files here. Presets you save go to your settings. Click to allow editing.'
									: 'Editable. Click to make read-only, so SliderCAD will not change files here.'}
								pressed={Boolean(lib.readOnly)}
								disabled={busy}
								class="hover:opacity-100 {lib.readOnly ? 'opacity-80' : 'opacity-35'}"
								onclick={() => toggleReadOnly(lib)}
							>
								{#if lib.readOnly}
									<LucideLock aria-hidden="true" />
								{:else}
									<LucideLockOpen aria-hidden="true" />
								{/if}
							</IconButton>
							{#if reorderable && libraries.length > 1}
								<IconButton
									icon={LucideChevronUp}
									label="Move library up"
									title="Move up"
									disabled={busy || idx === 0}
									quiet
									onclick={() => moveLibrary(idx, -1)}
								/>
								<IconButton
									icon={LucideChevronDown}
									label="Move library down"
									title="Move down"
									disabled={busy || idx === libraries.length - 1}
									quiet
									onclick={() => moveLibrary(idx, 1)}
								/>
							{/if}
							<RowActionButton
								kind="remove"
								label="Remove library"
								disabled={busy}
								onclick={() => removeLibrary(lib.uid)}
							/>
						</div>
					</div>
					<div class="path-text truncate" title={lib.path}>{lib.path}</div>
					{#if libErr}
						<div class="hint hint--warning">{libErr}</div>
					{/if}
					{#if rowFooter}
						{@render rowFooter(lib)}
					{/if}
				</div>
			{/each}
		</div>
	{/if}

	{#if !studio.hasDesktop}
		<!-- Fallback text entry for standalone browser mode without native folder dialogs -->
		<PathInput
			bind:value={manualPathInput}
			label="Library folder path"
			placeholder="Enter library folder path (e.g. ~/Documents/my-cad-models)..."
			size="xs"
			disabled={busy}
			onkeydown={(e) => {
				if (e.key === 'Enter') {
					e.preventDefault();
					void handleAddManualPath();
				}
			}}
			actionLabel="Add"
			actionDisabled={!manualPathInput.trim()}
			onaction={() => void handleAddManualPath()}
		/>
	{/if}
</div>
