<script lang="ts">
	import { tick } from 'svelte';
	import * as api from '../lib/api';
	import { errorMessage } from '../lib/errors';
	import { hasLibraryFromSource, isMissingRequirement } from '../lib/libraryStatus';
	import { onOpen } from '../lib/onOpen.svelte';
	import { joinPath, libraryFolderName, pathDirname, pathsEqual } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import type { Library } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import IconButton from './IconButton.svelte';
	import InstallSourceConfirm from './InstallSourceConfirm.svelte';
	import LibraryListEditor, { nextLibraryDraftUid, type LibraryDraft } from './LibraryListEditor.svelte';
	import LibrarySourceIcon from './LibrarySourceIcon.svelte';
	import LibraryUpdateBadges from './LibraryUpdateBadges.svelte';
	import LibraryUpdateRow from './LibraryUpdateRow.svelte';
	import MissingRequires from './MissingRequires.svelte';
	import PathInput from './PathInput.svelte';
	import RowNotice from './RowNotice.svelte';
	import ToolbarButton from './ToolbarButton.svelte';
	import TablerCloudDownload from '~icons/tabler/cloud-download';
	import LucideFolderPlus from '~icons/lucide/folder-plus';
	import LucideRefreshCw from '~icons/lucide/refresh-cw';

	const formId = $props.id();

	function countModelsForLibrary(libId: string): number | undefined {
		if (!libId || Boolean(studio.libraryErrors[libId])) return undefined;
		return studio.models.filter((m) => m.library_id === libId).length;
	}

	let libraries = $state<LibraryDraft[]>([]);
	let saving = $state(false);
	let formError = $state('');

	// Rows report while they swap a library's files; closing or saving then would race the swap.
	let updatingRows = $state<string[]>([]);
	let busy = $derived(saving || updatingRows.length > 0);

	function setRowBusy(id: string, working: boolean): void {
		const without = updatingRows.filter((rowId) => rowId !== id);
		updatingRows = working ? [...without, id] : without;
	}
	let addLibraryContext = $state(true);

	// Libraries whose folders are missing AGENTS.md. Undefined means not yet
	// inspected, so those are left alone.
	let librariesNeedingContext = $derived(libraries.filter((l) => l.hasAgentsMD === false && !l.readOnly));

	// Guards against a slow inspect pass landing after the modal reopened.
	let inspectToken = 0;

	function initializeLibraries() {
		libraries = (studio.config.libraries ?? []).map((lib) => ({
			uid: nextLibraryDraftUid(),
			id: lib.id,
			name: lib.name,
			path: lib.path,
			modelCount: countModelsForLibrary(lib.id),
			readOnly: Boolean(lib.read_only),
		}));
		formError = '';
		addLibraryContext = true;
		void inspectConfiguredLibraries();
	}

	/**
	 * Fills in hasAgentsMD for libraries that came from config,
	 * which are built synchronously and so carry no inspection data.
	 */
	async function inspectConfiguredLibraries() {
		inspectToken += 1;
		const token = inspectToken;
		const paths = libraries.map((l) => l.path);
		const inspected = await Promise.all(paths.map((path) => api.inspectSetupDir(path).catch(() => null)));
		if (token !== inspectToken) return;
		libraries = libraries.map((lib) => {
			const idx = paths.indexOf(lib.path);
			const info = idx >= 0 ? inspected[idx] : null;
			if (!info?.ok) return lib;
			return {
				...lib,
				hasAgentsMD: info.info.has_agents_md,
			};
		});
	}

	// New library: the box is open, the name typed in it, and SliderCAD's folder for libraries.
	let createOpen = $state(false);
	let createName = $state('');
	let createParent = $state('');
	let createPath = $derived.by(() => {
		const folder = libraryFolderName(createName);
		return createParent && folder ? joinPath(createParent, folder) : '';
	});

	async function toggleCreate(): Promise<void> {
		createOpen = !createOpen;
		installOpen = false;
		if (!createOpen || createParent) return;
		try {
			createParent = pathDirname((await api.getSetupDefaults()).default_my_models_dir);
		} catch (err) {
			formError = errorMessage(err);
		}
	}

	/** Adds a library to the draft. Its folder is made on Save, so Cancel leaves nothing behind. */
	async function addNewLibrary(): Promise<void> {
		const path = createPath;
		if (!path) return;
		formError = '';
		const inspected = await api.inspectSetupDir(path).catch(() => null);
		// Enter again while the folder was being looked at has added it already.
		if (path !== createPath) return;
		const inList = libraries.some((l) => pathsEqual(l.path, path, studio.os));
		if (inList || (inspected?.ok && inspected.info.exists)) {
			formError = inList
				? 'That library is already added.'
				: `There already is a folder ${path}. Add it as a library folder, or pick another name.`;
			return;
		}
		libraries = [
			...libraries,
			{ uid: nextLibraryDraftUid(), id: '', name: createName.trim(), path, modelCount: 0, isNew: true },
		];
		createOpen = false;
		createName = '';
	}

	const STARTER_SOURCE = 'github.com/slidercad/models';

	// Download from GitHub: the box is open, and which repository is being confirmed.
	let installOpen = $state(false);
	let installInput = $state('');
	let installSource = $state('');
	// A library that requires the starter already offers it on its row, using a copy
	// already on disk when there is one, so the general offer would only duplicate it.
	let offerStarter = $derived(
		studio.hasDesktop
			&& !hasLibraryFromSource(studio.libraryStatuses, STARTER_SOURCE)
			&& !isMissingRequirement(studio.libraryStatuses, STARTER_SOURCE),
	);

	/**
	 * Installs act at once, while the list is a draft saved on Save. Add the new
	 * library to the draft too, so that Save keeps it alongside unsaved edits.
	 */
	function addInstalledToDraft(lib: Library): void {
		if (libraries.some((l) => pathsEqual(l.path, lib.path, studio.os))) return;
		libraries = [
			...libraries,
			{
				uid: nextLibraryDraftUid(),
				id: lib.id,
				name: lib.name,
				path: lib.path,
				readOnly: true,
			},
		];
		installOpen = false;
		installInput = '';
	}

	let checkingUpdates = $state(false);
	let checkError = $state('');

	async function checkForUpdates(): Promise<void> {
		checkingUpdates = true;
		checkError = '';
		try {
			await studio.checkLibraryUpdates();
			checkError = studio.libraryCheckError;
		} catch (err) {
			checkError = errorMessage(err);
		} finally {
			checkingUpdates = false;
		}
	}

	/** Brings the row the Explorer asked for into view once the dialog has rendered. */
	async function revealFocusedLibrary(): Promise<void> {
		const id = studio.librariesFocusId;
		studio.librariesFocusId = null;
		if (!id) return;
		await tick();
		const row = document.querySelector<HTMLElement>(`[data-library-id="${CSS.escape(id)}"]`);
		row?.scrollIntoView({ block: 'nearest' });
		row?.querySelector<HTMLElement>('[data-library-action]')?.focus();
	}

	onOpen(
		() => studio.librariesOpen,
		() => {
			initializeLibraries();
			checkError = '';
			createOpen = false;
			createName = '';
			installOpen = false;
			installInput = '';
			installSource = '';
			void studio.refreshLibraryStatus();
			void revealFocusedLibrary();
		},
	);

	function buildPayloadLibraries(): Library[] {
		return libraries
			.filter((l) => l.path.trim() !== '')
			.map((l) => ({
				id: l.id,
				name: l.name.trim(),
				path: l.path.trim(),
				read_only: Boolean(l.readOnly),
			}));
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		saving = true;
		formError = '';
		try {
			for (const lib of libraries) {
				if (!lib.isNew) continue;
				await api.createLibrary(lib.path);
				lib.isNew = false;
			}
			const payloadLibs = buildPayloadLibraries();
			const resp = await api.saveConfig(payloadLibs, studio.config.python_path ?? '', studio.config.export_dir);
			if (addLibraryContext && librariesNeedingContext.length > 0) {
				// Newly added drafts have no ID yet, so resolve IDs from the saved
				// config by path instead of trusting the drafts.
				const ids = (resp.config.libraries ?? [])
					.filter((lib) =>
						librariesNeedingContext.some((draft) => pathsEqual(lib.path, draft.path, studio.os)),
					)
					.map((lib) => lib.id)
					.filter(Boolean);
				if (ids.length > 0) {
					try {
						await api.initLibraryContext(ids);
					} catch {
						// Scaffolding is a convenience; never block saving libraries.
					}
				}
			}
			await studio.applySavedConfig(resp);
			studio.librariesOpen = false;
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			saving = false;
		}
	}

	function closeModal() {
		if (busy) return;
		studio.librariesOpen = false;
	}
</script>

<DialogShell
	bind:open={studio.librariesOpen}
	title="Manage Libraries"
	{busy}
	width="w-[36rem]"
	draggable
	resizable
	storageKey="manage-libraries"
	onclose={closeModal}
>
	<form id={formId} class="space-y-4" onsubmit={handleSubmit}>
		<LibraryListEditor
			bind:libraries
			title="Model Libraries"
			reorderable={true}
			libraryErrors={studio.libraryErrors}
			{busy}
			onError={(msg) => (formError = msg)}
		>
			{#snippet headerActions()}
				<IconButton
					label={checkingUpdates ? 'Checking for updates…' : 'Check for updates'}
					size="header"
					disabled={busy || checkingUpdates || libraries.length === 0}
					onclick={() => void checkForUpdates()}
				>
					<LucideRefreshCw class={checkingUpdates ? 'animate-spin' : ''} aria-hidden="true" />
				</IconButton>
				{#if studio.hasDesktop}
					<IconButton
						icon={TablerCloudDownload}
						label="Download a library from GitHub…"
						size="header"
						pressed={installOpen}
						disabled={busy}
						onclick={() => {
							installOpen = !installOpen;
							createOpen = false;
						}}
					/>
				{/if}
				<IconButton
					icon={LucideFolderPlus}
					label="New library…"
					size="header"
					pressed={createOpen}
					disabled={busy}
					onclick={() => void toggleCreate()}
				/>
			{/snippet}
			{#snippet headerPanel()}
				{#if createOpen}
					<div>
						<div class="join w-full">
							<!-- svelte-ignore a11y_autofocus -->
							<input
								type="text"
								bind:value={createName}
								autofocus
								disabled={busy}
								aria-label="Library name"
								placeholder="Library name"
								class="input-bordered input join-item min-w-0 flex-1 text-xs input-sm"
								onkeydown={(e) => {
									if (e.key !== 'Enter') return;
									// Not Save, which Enter is in the rest of the form.
									e.preventDefault();
									void addNewLibrary();
								}}
							/>
							<button
								type="button"
								class="btn join-item btn-sm"
								disabled={busy || !createPath}
								onclick={() => void addNewLibrary()}
							>
								Add
							</button>
						</div>
						<p class="hint mt-1 break-all">
							{#if createPath}
								Save creates <code>{createPath}</code>
							{:else}
								A folder of your own in <code>{createParent || '…'}</code>
							{/if}
						</p>
					</div>
				{/if}
				{#if installOpen || offerStarter || installSource}
					<div class="space-y-2">
						{#if installOpen}
							<PathInput
								bind:value={installInput}
								label="GitHub repository"
								placeholder="owner/repo or https://github.com/owner/repo"
								disabled={busy || installSource !== ''}
								actionLabel="Download…"
								actionDisabled={busy || installSource !== '' || installInput.trim() === ''}
								onaction={() => (installSource = installInput.trim())}
								onkeydown={(e) => {
									if (e.key !== 'Enter') return;
									// The download, not Save, which Enter is in the rest of the form.
									e.preventDefault();
									if (!busy && installSource === '') installSource = installInput.trim();
								}}
							/>
						{/if}
						{#if offerStarter && !installSource}
							<RowNotice>
								The SliderCAD Models starter library is not in your list.
								{#snippet actions()}
									<ToolbarButton
										icon={TablerCloudDownload}
										label="Download SliderCAD Models"
										disabled={busy}
										onclick={() => (installSource = STARTER_SOURCE)}
									/>
								{/snippet}
							</RowNotice>
						{/if}
						{#if installSource}
							{#key installSource}
								<InstallSourceConfirm
									source={installSource}
									disabled={saving}
									oninstalled={addInstalledToDraft}
									onbusychange={(working) => setRowBusy('install', working)}
									onclose={() => (installSource = '')}
								/>
							{/key}
						{/if}
					</div>
				{/if}
			{/snippet}
			{#snippet rowIcons(lib)}
				<!-- Sized like the padlock button beside it, so padlocks line up whether or not a row has an icon. -->
				<span class="inline-flex h-6 w-6 items-center justify-center">
					{#if lib.id}
						<LibrarySourceIcon status={studio.libraryStatuses[lib.id]} class="h-3.5 w-3.5 opacity-60" />
					{/if}
				</span>
			{/snippet}
			{#snippet rowBadges(lib)}
				{#if lib.id}
					<LibraryUpdateBadges libraryId={lib.id} />
				{/if}
			{/snippet}
			{#snippet rowFooter(lib)}
				{#if lib.id}
					<MissingRequires
						libraryId={lib.id}
						disabled={busy || checkingUpdates}
						oninstalled={addInstalledToDraft}
						onbusychange={(working) => setRowBusy(`requires:${lib.id}`, working)}
					/>
					<LibraryUpdateRow
						libraryId={lib.id}
						disabled={busy || checkingUpdates}
						onbusychange={(working) => setRowBusy(lib.id, working)}
					/>
				{/if}
			{/snippet}
			{#snippet emptyState()}
				<div class="rounded-box border border-dashed border-base-300 p-3 text-center text-xs opacity-70">
					No libraries configured yet. Create one with the button above, {studio.hasDesktop
						? 'add a folder you have with the one beside it'
						: 'enter a folder path below'}, or run the Setup Wizard to try the offline demo or starter
					library.
				</div>
			{/snippet}
		</LibraryListEditor>

		{#if librariesNeedingContext.length > 0}
			<label class="flex cursor-pointer items-start gap-2 border-t border-base-300/70 pt-2">
				<input
					type="checkbox"
					class="checkbox mt-0.5 shrink-0 checkbox-xs"
					disabled={busy}
					bind:checked={addLibraryContext}
				/>
				<span class="text-2xs">
					Add <code>AGENTS.md</code> to
					{librariesNeedingContext.length === 1
						? '1 library that is missing it'
						: `${librariesNeedingContext.length} libraries that are missing it`}, so a coding agent can
					author models there. Existing files are never overwritten.
				</span>
			</label>
		{/if}

		{#if checkError}
			<Alert variant="warning" compact>Could not check for updates: {checkError}</Alert>
		{/if}
		{#if formError}
			<Alert variant="error">{formError}</Alert>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={closeModal}> Cancel </button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={busy}>
				{saving ? 'Saving…' : 'Save'}
			</button>
		</div>
	{/snippet}
</DialogShell>
