<script lang="ts">
	import { untrack } from 'svelte';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideExternalLink from '~icons/lucide/external-link';
	import LucidePenLine from '~icons/lucide/pen-line';
	import LucidePlus from '~icons/lucide/plus';
	import { errorMessage } from '../lib/errors';
	import { evaluateNumericInput } from '../lib/numberInput';
	import { studio } from '../lib/studioState.svelte';
	import type { VariableEntry, VariableUsage } from '../lib/types';
	import { findLiveIntConflicts, formatVariableValue, validateVariableName } from '../lib/variables';
	import Alert from './Alert.svelte';
	import Badge from './Badge.svelte';
	import IconButton from './IconButton.svelte';
	import RowActionButton from './RowActionButton.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	interface Props {
		mode?: 'modal' | 'pane';
		/** Called after jumping to a model/preset from a "Used by" link (e.g. to close the modal). */
		onNavigate?: () => void;
		/** Keeps a wrapping dialog informed while a request is in flight. */
		onBusyChange?: (busy: boolean) => void;
	}

	let { mode = 'modal', onNavigate, onBusyChange }: Props = $props();

	let searchQuery = $state('');
	let busy = $state(false);
	let actionSuccess = $state('');

	// Inline create form state
	let creating = $state(false);
	let createName = $state('');
	let createValue = $state('');
	let createUnit = $state('');
	let createDesc = $state('');
	let createError = $state('');
	let createNameEl: HTMLInputElement | undefined = $state();

	// Inline edit state (value, unit, description)
	let editingName = $state<string | null>(null);
	let editValue = $state('');
	let editUnit = $state('');
	let editDesc = $state('');
	let editError = $state('');
	let editValueEl: HTMLInputElement | undefined = $state();

	// Inline rename state
	let renamingName = $state<string | null>(null);
	let renameDraft = $state('');
	let renameError = $state('');
	let renameInputEl: HTMLInputElement | undefined = $state();

	// Inline delete confirmation state
	let deletingName = $state<string | null>(null);
	let deleteError = $state('');

	// Expanded "Used by" lists by variable name
	let expandedUsages = $state<Record<string, boolean>>({});

	let variables = $derived(studio.variables.variables);
	let filteredVariables = $derived.by(() => {
		const q = searchQuery.trim().toLowerCase();
		if (!q) return variables;
		return variables.filter(
			(v) =>
				v.name.toLowerCase().includes(q)
				|| (v.description ?? '').toLowerCase().includes(q)
				|| (v.unit ?? '').toLowerCase().includes(q),
		);
	});

	$effect(() => {
		onBusyChange?.(busy);
	});

	// When opened with a focused variable (e.g. from "Edit in Variables…"), expand its usage list.
	$effect(() => {
		const focused = studio.variables.focusedVariable;
		if (!focused) return;
		const match = variables.find((v) => v.name === focused);
		if (!match) return;
		if (untrack(() => expandedUsages[focused])) return;
		expandedUsages = { ...untrack(() => expandedUsages), [focused]: true };
	});

	/** Closes any open inline form or confirmation. Returns true if one was closed. */
	export function cancelActiveInline(): boolean {
		if (busy) return true;
		if (creating) {
			creating = false;
			createError = '';
			return true;
		}
		if (editingName !== null) {
			editingName = null;
			editError = '';
			return true;
		}
		if (renamingName !== null) {
			renamingName = null;
			renameError = '';
			return true;
		}
		if (deletingName !== null) {
			deletingName = null;
			deleteError = '';
			return true;
		}
		return false;
	}

	function clearRowModes() {
		creating = false;
		createError = '';
		editingName = null;
		editError = '';
		renamingName = null;
		renameError = '';
		deletingName = null;
		deleteError = '';
		actionSuccess = '';
	}

	function startCreate() {
		clearRowModes();
		creating = true;
		createName = '';
		createValue = '';
		createUnit = '';
		createDesc = '';
		queueMicrotask(() => createNameEl?.focus());
	}

	function startEdit(v: VariableEntry) {
		clearRowModes();
		editingName = v.name;
		editValue = String(v.value);
		editUnit = v.unit ?? '';
		editDesc = v.description ?? '';
		queueMicrotask(() => {
			editValueEl?.focus();
			editValueEl?.select();
		});
	}

	function startRename(v: VariableEntry) {
		clearRowModes();
		renamingName = v.name;
		renameDraft = v.name;
		queueMicrotask(() => {
			renameInputEl?.focus();
			renameInputEl?.select();
		});
	}

	function startDelete(v: VariableEntry) {
		clearRowModes();
		deletingName = v.name;
	}

	function toggleUsages(name: string) {
		expandedUsages = { ...expandedUsages, [name]: !expandedUsages[name] };
	}

	async function submitCreate(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		const trimmedName = createName.trim();
		const nameErr = validateVariableName(trimmedName);
		if (nameErr) {
			createError = nameErr;
			createNameEl?.focus();
			return;
		}
		if (variables.some((v) => v.name === trimmedName)) {
			createError = `Variable "${trimmedName}" already exists`;
			createNameEl?.focus();
			return;
		}
		const valRes = evaluateNumericInput(createValue, { isInt: false, allowLengthUnits: false });
		if (!valRes.ok) {
			createError = valRes.error;
			return;
		}
		busy = true;
		createError = '';
		try {
			await studio.variables.create({
				name: trimmedName,
				value: valRes.value,
				unit: createUnit.trim() || undefined,
				description: createDesc.trim() || undefined,
			});
			creating = false;
			actionSuccess = `Created "${trimmedName}".`;
		} catch (err) {
			createError = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	async function submitEdit(e: SubmitEvent, v: VariableEntry) {
		e.preventDefault();
		if (busy) return;
		const valRes = evaluateNumericInput(editValue, { isInt: false, allowLengthUnits: false });
		if (!valRes.ok) {
			editError = valRes.error;
			editValueEl?.focus();
			return;
		}
		const liveConflict = findLiveIntConflicts(v.name, valRes.value, studio.paramLinks, studio.fields);
		if (liveConflict) {
			editError = liveConflict;
			editValueEl?.focus();
			return;
		}
		busy = true;
		editError = '';
		try {
			await studio.variables.update(v.name, {
				value: valRes.value,
				unit: editUnit.trim(),
				description: editDesc.trim(),
			});
			editingName = null;
			actionSuccess = `Updated "${v.name}".`;
		} catch (err) {
			editError = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	async function submitRename(e: SubmitEvent, v: VariableEntry) {
		e.preventDefault();
		if (busy) return;
		const nextName = renameDraft.trim();
		const nameErr = validateVariableName(nextName);
		if (nameErr) {
			renameError = nameErr;
			renameInputEl?.focus();
			return;
		}
		if (nextName === v.name) {
			renamingName = null;
			return;
		}
		if (variables.some((other) => other.name === nextName)) {
			renameError = `Variable "${nextName}" already exists`;
			renameInputEl?.focus();
			return;
		}
		busy = true;
		renameError = '';
		try {
			await studio.variables.rename(v.name, nextName);
			renamingName = null;
			actionSuccess = `Renamed "${v.name}" to "${nextName}".`;
		} catch (err) {
			renameError = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	async function confirmDelete(v: VariableEntry) {
		if (busy) return;
		busy = true;
		deleteError = '';
		try {
			await studio.variables.remove(v.name);
			deletingName = null;
			actionSuccess = `Deleted "${v.name}".`;
		} catch (err) {
			deleteError = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	async function handleOpenUsage(usage: VariableUsage) {
		await studio.openVariableUsage(usage);
		onNavigate?.();
	}

	function handleInputEscape(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			e.stopPropagation();
			cancelActiveInline();
		}
	}
</script>

<div class="space-y-2.5 {mode === 'pane' ? 'p-2.5' : ''}">
	{#if studio.variables.loadError}
		<Alert variant="warning" title="Could not load variables cleanly">
			<p>{studio.variables.loadError}</p>
			{#if studio.variables.corruptBackupPath}
				<p class="path-text break-all">Backup saved at {studio.variables.corruptBackupPath}</p>
			{/if}
		</Alert>
	{/if}

	<!-- Header toolbar: search + New Variable -->
	<div class="flex items-center gap-1.5">
		{#if variables.length > 0}
			<input
				type="search"
				bind:value={searchQuery}
				placeholder="Filter variables…"
				aria-label="Filter variables"
				class="input-bordered input min-w-0 flex-1 input-xs"
			/>
		{:else}
			<span class="hint min-w-0 flex-1">Shared numeric values for your models.</span>
		{/if}
		<ToolbarButton icon={LucidePlus} label="New Variable" tone="primary" disabled={busy} onclick={startCreate} />
	</div>

	{#if creating}
		<form
			class="space-y-2 rounded-box border border-base-300 bg-base-200/60 p-2.5"
			aria-label="New Variable"
			onsubmit={submitCreate}
			novalidate
		>
			<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
				<label class="space-y-0.5">
					<span class="block text-2xs font-medium opacity-75">Name</span>
					<input
						bind:this={createNameEl}
						type="text"
						autocomplete="off"
						spellcheck={false}
						bind:value={createName}
						oninput={() => (createError = '')}
						onkeydown={handleInputEscape}
						placeholder="magnet_clearance"
						aria-label="Variable name"
						disabled={busy}
						class="input-bordered input w-full font-mono text-xs input-xs"
					/>
				</label>
				<div class="flex gap-1.5">
					<label class="min-w-0 flex-1 space-y-0.5">
						<span class="block text-2xs font-medium opacity-75">Value</span>
						<input
							type="text"
							autocomplete="off"
							spellcheck={false}
							bind:value={createValue}
							oninput={() => (createError = '')}
							onkeydown={handleInputEscape}
							placeholder="0.15"
							aria-label="Variable value"
							disabled={busy}
							class="input-bordered input w-full font-mono text-xs input-xs"
						/>
					</label>
					<label class="w-16 shrink-0 space-y-0.5">
						<span class="block text-2xs font-medium opacity-75">Unit</span>
						<input
							type="text"
							autocomplete="off"
							bind:value={createUnit}
							onkeydown={handleInputEscape}
							placeholder="mm"
							aria-label="Variable unit"
							disabled={busy}
							class="input-bordered input w-full text-xs input-xs"
						/>
					</label>
				</div>
			</div>
			<label class="block space-y-0.5">
				<span class="block text-2xs font-medium opacity-75">Description (optional)</span>
				<input
					type="text"
					bind:value={createDesc}
					onkeydown={handleInputEscape}
					placeholder="e.g. Press-fit clearance for 6×2 mm magnets"
					aria-label="Variable description"
					disabled={busy}
					class="input-bordered input w-full text-xs input-xs"
				/>
			</label>
			{#if createError}
				<div role="alert" class="hint hint--error">{createError}</div>
			{/if}
			<div class="flex items-center justify-end gap-1.5">
				<button
					type="button"
					class="btn btn-ghost btn-xs"
					disabled={busy}
					onclick={() => {
						creating = false;
						createError = '';
					}}
				>
					Cancel
				</button>
				<button type="submit" class="btn btn-primary btn-xs" disabled={busy}>
					{#if busy}
						<span class="loading loading-xs loading-spinner"></span>
					{:else}
						Create
					{/if}
				</button>
			</div>
		</form>
	{/if}

	{#if variables.length === 0 && !creating}
		<div class="space-y-1 rounded-box border border-base-300/70 bg-base-200/40 p-3 text-center text-xs opacity-75">
			<p class="font-medium">No user variables yet.</p>
			<p class="hint">
				Create a variable here, then link any numeric parameter by typing <code class="font-mono">=name</code>
				or opening the link menu beside the field.
			</p>
		</div>
	{:else if filteredVariables.length === 0}
		<div class="rounded-box border border-base-300/70 bg-base-200/40 p-3 text-center text-xs opacity-65">
			No variables match "{searchQuery.trim()}".
		</div>
	{:else}
		<div class="space-y-1.5">
			{#each filteredVariables as variable (variable.name)}
				{@const usages = studio.liveVariableUsages(variable.name)}
				{@const isFocused = studio.variables.focusedVariable === variable.name}
				{@const isExpanded = Boolean(expandedUsages[variable.name])}
				<div
					class="space-y-1.5 rounded-box border bg-base-200/40 px-2.5 py-2 {isFocused
						? 'border-primary/60'
						: 'border-base-300'}"
				>
					{#if editingName === variable.name}
						<form
							class="space-y-2"
							aria-label="Edit {variable.name}"
							onsubmit={(e) => void submitEdit(e, variable)}
							novalidate
						>
							<div class="flex items-center justify-between gap-2">
								<span class="truncate font-mono text-xs font-semibold">{variable.name}</span>
								<span class="hint">Edit value</span>
							</div>
							<div class="flex gap-1.5">
								<label class="min-w-0 flex-1 space-y-0.5">
									<span class="block text-2xs font-medium opacity-75">Value</span>
									<input
										bind:this={editValueEl}
										type="text"
										autocomplete="off"
										spellcheck={false}
										bind:value={editValue}
										oninput={() => (editError = '')}
										onkeydown={handleInputEscape}
										aria-label="Edit value for {variable.name}"
										disabled={busy}
										class="input-bordered input w-full font-mono text-xs input-xs"
									/>
								</label>
								<label class="w-16 shrink-0 space-y-0.5">
									<span class="block text-2xs font-medium opacity-75">Unit</span>
									<input
										type="text"
										autocomplete="off"
										bind:value={editUnit}
										onkeydown={handleInputEscape}
										aria-label="Edit unit for {variable.name}"
										disabled={busy}
										class="input-bordered input w-full text-xs input-xs"
									/>
								</label>
							</div>
							<label class="block space-y-0.5">
								<span class="block text-2xs font-medium opacity-75">Description</span>
								<input
									type="text"
									bind:value={editDesc}
									onkeydown={handleInputEscape}
									aria-label="Edit description for {variable.name}"
									disabled={busy}
									class="input-bordered input w-full text-xs input-xs"
								/>
							</label>
							{#if editError}
								<div role="alert" class="hint hint--error">{editError}</div>
							{/if}
							<div class="flex items-center justify-end gap-1.5">
								<button
									type="button"
									class="btn btn-ghost btn-xs"
									disabled={busy}
									onclick={() => {
										editingName = null;
										editError = '';
									}}
								>
									Cancel
								</button>
								<button type="submit" class="btn btn-primary btn-xs" disabled={busy}>
									{#if busy}
										<span class="loading loading-xs loading-spinner"></span>
									{:else}
										Save
									{/if}
								</button>
							</div>
						</form>
					{:else if renamingName === variable.name}
						<form
							class="space-y-2"
							aria-label="Rename {variable.name}"
							onsubmit={(e) => void submitRename(e, variable)}
							novalidate
						>
							<label class="block space-y-0.5">
								<span class="block text-2xs font-medium opacity-75">New name</span>
								<input
									bind:this={renameInputEl}
									type="text"
									autocomplete="off"
									spellcheck={false}
									bind:value={renameDraft}
									oninput={() => (renameError = '')}
									onkeydown={handleInputEscape}
									aria-label="New name for {variable.name}"
									disabled={busy}
									class="input-bordered input w-full font-mono text-xs input-xs"
								/>
							</label>
							{#if usages.length > 0}
								<p class="hint">
									Updates {usages.length} linked {usages.length === 1 ? 'field' : 'fields'} across your
									presets.
								</p>
							{/if}
							{#if renameError}
								<div role="alert" class="hint hint--error">{renameError}</div>
							{/if}
							<div class="flex items-center justify-end gap-1.5">
								<button
									type="button"
									class="btn btn-ghost btn-xs"
									disabled={busy}
									onclick={() => {
										renamingName = null;
										renameError = '';
									}}
								>
									Cancel
								</button>
								<button type="submit" class="btn btn-primary btn-xs" disabled={busy}>
									{#if busy}
										<span class="loading loading-xs loading-spinner"></span>
									{:else}
										Rename
									{/if}
								</button>
							</div>
						</form>
					{:else}
						<div class="flex items-start justify-between gap-2">
							<div class="min-w-0 flex-1 space-y-0.5">
								<div class="flex flex-wrap items-center gap-1.5">
									<span class="truncate font-mono text-xs font-semibold">{variable.name}</span>
									<Badge variant="soft" class="font-mono">{formatVariableValue(variable)}</Badge>
								</div>
								{#if variable.description}
									<p class="hint truncate" title={variable.description}>{variable.description}</p>
								{/if}
							</div>

							<div class="flex shrink-0 items-center gap-0.5">
								{#if deletingName !== variable.name}
									<IconButton
										icon={LucidePenLine}
										label="Edit {variable.name}"
										title="Edit value, unit, and description"
										disabled={busy}
										quiet
										onclick={() => startEdit(variable)}
									/>
									<ToolbarButton
										label="Rename"
										ariaLabel="Rename {variable.name}"
										title="Rename variable"
										disabled={busy}
										quiet
										onclick={() => startRename(variable)}
									/>
									<RowActionButton
										kind="delete"
										label="Delete {variable.name}"
										title="Delete variable"
										disabled={busy}
										onclick={() => startDelete(variable)}
									/>
								{/if}
							</div>
						</div>

						{#if deletingName === variable.name}
							<div class="space-y-1.5 border-t border-base-300/60 pt-1.5">
								<p class="hint">
									Delete <code class="font-mono">{variable.name}</code>?
									{#if usages.length > 0}
										This bakes <code class="font-mono">{formatVariableValue(variable)}</code> into
										{usages.length} linked {usages.length === 1 ? 'field' : 'fields'} so no model breaks.
									{:else}
										No presets currently link to this variable.
									{/if}
								</p>
								{#if deleteError}
									<div role="alert" class="hint hint--error">{deleteError}</div>
								{/if}
								<div class="flex items-center justify-end gap-1.5">
									<button
										type="button"
										class="btn btn-ghost btn-xs"
										disabled={busy}
										onclick={() => {
											deletingName = null;
											deleteError = '';
										}}
									>
										Cancel
									</button>
									<button
										type="button"
										class="btn btn-error btn-xs"
										disabled={busy}
										onclick={() => void confirmDelete(variable)}
									>
										{#if busy}
											<span class="loading loading-xs loading-spinner"></span>
										{:else}
											Delete
										{/if}
									</button>
								</div>
							</div>
						{:else}
							<div>
								<button
									type="button"
									class="hint inline-flex cursor-pointer items-center gap-1 transition-opacity hover:opacity-100"
									aria-expanded={isExpanded}
									onclick={() => toggleUsages(variable.name)}
								>
									<LucideChevronDown
										class="h-3 w-3 shrink-0 transition-transform duration-150 motion-reduce:transition-none {isExpanded
											? 'rotate-0'
											: '-rotate-90'}"
										aria-hidden="true"
									/>
									<span>{usages.length} {usages.length === 1 ? 'use' : 'uses'}</span>
								</button>
								{#if isExpanded}
									{#if usages.length === 0}
										<p class="hint pt-0.5 pl-4">Not linked to any field yet.</p>
									{:else}
										<ul class="mt-1 space-y-0.5 border-l border-base-300 pl-2">
											{#each usages as usage (`${usage.model_id}:${usage.preset_key}:${usage.field_path}:${usage.scope}`)}
												<li>
													<button
														type="button"
														class="flex w-full cursor-pointer items-center justify-between gap-2 rounded px-1.5 py-1 text-left text-2xs transition-colors hover:bg-base-300/60"
														title="Open {usage.model_name} ({usage.preset_label})"
														onclick={() => void handleOpenUsage(usage)}
													>
														<span class="min-w-0 truncate">
															<span class="font-medium">{usage.model_name}</span>
															<span class="opacity-60"> · {usage.preset_label} · </span>
															<code class="font-mono opacity-85">{usage.field_path}</code>
														</span>
														<span class="flex shrink-0 items-center gap-1">
															{#if usage.unsaved}
																<Badge tone="warning" size="compact">Unsaved</Badge>
															{/if}
															<LucideExternalLink
																class="h-3 w-3 opacity-50"
																aria-hidden="true"
															/>
														</span>
													</button>
												</li>
											{/each}
										</ul>
									{/if}
								{/if}
							</div>
						{/if}
					{/if}
				</div>
			{/each}
		</div>
	{/if}

	{#if actionSuccess}
		<Alert variant="success" compact onDismiss={() => (actionSuccess = '')}>{actionSuccess}</Alert>
	{/if}
</div>
