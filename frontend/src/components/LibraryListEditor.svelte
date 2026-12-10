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
	import LucidePlus from '~icons/lucide/plus';
	import LucideLock from '~icons/lucide/lock';
	import LucideLockOpen from '~icons/lucide/lock-open';
	import CountPill from './CountPill.svelte';
	import IconButton from './IconButton.svelte';
	import PathInput from './PathInput.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	interface Props {
		libraries: LibraryDraft[];
		title: string;
		subtitle?: Snippet;
		emptyState?: Snippet;
		busy?: boolean;
		os?: string;
		reorderable?: boolean;
		libraryErrors?: Record<string, string>;
		/** Extra buttons beside Add Library. */
		headerActions?: Snippet;
		/** Extra content under a row, such as its update state. */
		rowFooter?: Snippet<[LibraryDraft]>;
		/** Status icons shown just before a row's padlock, such as where it came from. */
		rowIcons?: Snippet<[LibraryDraft]>;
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
		rowFooter,
		rowIcons,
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
				<ToolbarButton icon={LucidePlus} label="Add Library" disabled={busy} onclick={handleAddFolder} />
			{/if}
		</div>
	</div>

	{#if libraries.length === 0}
		{#if emptyState}
			{@render emptyState()}
		{/if}
	{:else}
		<div class="space-y-1.5">
			{#each libraries as lib, idx (lib.uid)}
				{@const libErr = lib.id ? libraryErrors[lib.id] : ''}
				<div
					class="space-y-1 rounded-field border border-base-300 bg-base-200/40 px-2.5 py-1.5"
					data-library-id={lib.id || undefined}
				>
					<div class="flex min-w-0 items-center gap-2">
						<input
							type="text"
							bind:value={lib.name}
							disabled={busy}
							oninput={() => onChange?.()}
							placeholder={pathBasename(lib.path) || 'Library name'}
							aria-label="Library display name"
							class="input-bordered input w-36 shrink-0 text-xs font-medium input-xs"
						/>
						<span class="path-text min-w-0 flex-1 truncate" title={lib.path}>
							{lib.path}
						</span>
						{#if lib.modelCount !== undefined && !libErr}
							<CountPill
								count={lib.modelCount}
								title="{lib.modelCount} model{lib.modelCount === 1 ? '' : 's'}"
							/>
						{/if}
						<div class="flex shrink-0 items-center gap-0.5">
							{#if rowIcons}
								{@render rowIcons(lib)}
							{/if}
							<button
								type="button"
								class="btn btn-square h-6 min-h-0 w-6 btn-ghost btn-xs hover:opacity-100 {lib.readOnly
									? 'opacity-80'
									: 'opacity-35'}"
								title={lib.readOnly
									? 'Read-only: SliderCAD will not change files here. Presets you save go to your settings. Click to allow editing.'
									: 'Editable. Click to make read-only, so SliderCAD will not change files here.'}
								aria-label={lib.readOnly ? 'Allow editing this library' : 'Make this library read-only'}
								aria-pressed={Boolean(lib.readOnly)}
								disabled={busy}
								onclick={() => toggleReadOnly(lib)}
							>
								{#if lib.readOnly}
									<LucideLock class="h-3.5 w-3.5" aria-hidden="true" />
								{:else}
									<LucideLockOpen class="h-3.5 w-3.5" aria-hidden="true" />
								{/if}
							</button>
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
