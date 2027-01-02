<script lang="ts">
	import { RequestSequence } from '../lib/requestSequence';
	import { errorMessage } from '../lib/errors';
	import { onOpen } from '../lib/onOpen.svelte';
	import { pathBasename } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import type { UpdateDefaultsResponse } from '../lib/types';
	import { groupUnsupportedDefaults } from '../lib/updateDefaults';
	import { getPresetVerification } from '../lib/verification';
	import Alert from './Alert.svelte';
	import LibraryVariableOptions from './LibraryVariableOptions.svelte';
	import DialogShell from './DialogShell.svelte';
	import ParamDiffTable from './ParamDiffTable.svelte';

	let add = $state<string[]>([]);

	const formId = $props.id();

	let previewLoading = $state(false);
	let previewData = $state<UpdateDefaultsResponse | null>(null);
	let previewError = $state('');

	let acknowledged = $state(false);

	let applying = $state(false);
	let applyError = $state('');
	let applySuccess = $state('');

	const model = $derived(studio.activeModel);

	const canonicalBase = $derived(studio.presets.find((p) => p.key === 'base') ?? null);
	const baseVer = $derived(getPresetVerification(canonicalBase));

	const unsupportedGroups = $derived(previewData ? groupUnsupportedDefaults(previewData.unsupported) : []);

	const paramChangesCount = $derived(previewData?.changes.length ?? 0);
	const hasPartialChanges = $derived(
		Boolean(previewData && previewData.changes.length > 0 && previewData.unsupported.length > 0),
	);
	const onlyUnsupportedChanges = $derived(
		Boolean(previewData && previewData.changes.length === 0 && previewData.unsupported.length > 0),
	);

	const linkCount = $derived(previewData?.link_changes.length ?? 0);
	const hasChanges = $derived(paramChangesCount > 0 || linkCount > 0);

	const canSubmit = $derived(Boolean(previewData && !previewLoading && !applying && hasChanges && acknowledged));

	const footerSummary = $derived.by(() => {
		if (!hasChanges) return 'No changes to apply';
		return [
			paramChangesCount ? `${paramChangesCount} parameter default${paramChangesCount === 1 ? '' : 's'}` : '',
			linkCount ? `${linkCount} Base link${linkCount === 1 ? '' : 's'}` : '',
		]
			.filter(Boolean)
			.join(', ');
	});

	const previews = new RequestSequence();
	async function loadPreview(initForm: boolean): Promise<void> {
		const ticket = previews.begin();
		acknowledged = false;
		previewLoading = true;
		previewError = '';
		if (initForm) {
			applyError = '';
			applySuccess = '';
		}
		try {
			const resp = await studio.previewUpdateDefaults(add);
			if (!previews.isLatest(ticket)) return;
			if (!resp.ok) {
				previewData = null;
				previewError = resp.error || 'Failed to inspect model source file';
			} else {
				previewData = resp;
			}
		} catch (err) {
			if (!previews.isLatest(ticket)) return;
			previewData = null;
			previewError = errorMessage(err);
		} finally {
			if (previews.isLatest(ticket)) previewLoading = false;
		}
	}

	let isOpen = $derived(studio.updateSourceModalOpen && Boolean(model));
	let modelPath = $derived(
		model?.rel_path ? (model.library_name ? `${model.library_name}/${model.rel_path}` : model.rel_path) : '',
	);

	onOpen(
		() => isOpen,
		() => {
			previewData = null;
			add = [];
			void loadPreview(true);
		},
	);

	// Close if active model changes underneath while open
	let prevModelId = studio.activeModelId;
	$effect(() => {
		const nextModelId = studio.activeModelId;
		if (nextModelId !== prevModelId) {
			prevModelId = nextModelId;
			if (!applying && studio.updateSourceModalOpen) {
				studio.updateSourceModalOpen = false;
			}
		}
	});

	function closeModal() {
		if (applying) return;
		studio.updateSourceModalOpen = false;
	}

	async function handleApply(e: SubmitEvent) {
		e.preventDefault();
		if (!previewData || !canSubmit) return;

		applying = true;
		applyError = '';
		applySuccess = '';
		try {
			const resp = await studio.applyUpdateDefaults(previewData.sha256 ?? '', add);

			const targetRel = resp.rel_path || previewData.rel_path || 'source file';
			const updatedCount = resp.updated ?? previewData.changes.length;
			const skippedCount = resp.unsupported?.length ?? previewData.unsupported.length;

			let msg = updatedCount
				? `Updated ${updatedCount} parameter default${updatedCount === 1 ? '' : 's'} in ${targetRel}.`
				: '';
			if (resp.link_changes.length)
				msg += ` Updated ${resp.link_changes.length} Base link${resp.link_changes.length === 1 ? '' : 's'}.`;
			if (skippedCount > 0) {
				msg += ` ${skippedCount} external/unsupported parameter(s) were skipped.`;
			}
			applySuccess = msg;

			acknowledged = false;
			previewData = {
				...previewData,
				sha256: resp.sha256 ?? previewData.sha256,
				changes: [],
				link_changes: [],
				unsupported: [],
			};
		} catch (err) {
			applyError = errorMessage(err);
			void loadPreview(false);
		} finally {
			applying = false;
		}
	}
</script>

<DialogShell
	open={isOpen}
	title="Update Source File"
	subtitle={model?.name ?? ''}
	subtitleMono={modelPath}
	busy={applying}
	width="w-[36rem]"
	draggable
	resizable
	storageKey="update-source"
	onclose={closeModal}
>
	{#if model}
		<div class="space-y-4">
			<div class="space-y-2">
				<Alert variant="warning" title="Modifies source file">
					<p>
						<strong>For advanced users only.</strong> Write parameter updates to
						<code class="font-mono">{pathBasename(model.rel_path)}</code>. Changing base parameter defaults
						may impact other presets that inherit from Base.
					</p>
				</Alert>
				<label class="flex cursor-pointer items-center gap-2 text-xs">
					<input
						type="checkbox"
						bind:checked={acknowledged}
						disabled={applying}
						class="checkbox checkbox-xs checkbox-warning"
					/>
					<span class="font-medium">I understand the risks — update the source file</span>
				</label>
			</div>

			{#if !applySuccess}<LibraryVariableOptions
					links={studio.paramLinks}
					bind:add
					disabled={applying}
					onChange={() => void loadPreview(true)}
				/>{/if}
			{#if previewLoading && !previewData}
				<div class="flex items-center justify-center gap-2 py-6 text-xs opacity-70">
					<span class="loading loading-xs loading-spinner"></span>
					<span>Inspecting source file…</span>
				</div>
			{:else if previewError && !previewData}
				<Alert variant="error">{previewError}</Alert>
			{:else if previewData}
				<form id={formId} class="space-y-4" onsubmit={handleApply} novalidate>
					<!-- Parameter Defaults -->
					<section class="space-y-2.5">
						<div class="flex items-center justify-between gap-2">
							<h3 class="text-xs font-semibold">Parameter Defaults</h3>
							{#if previewLoading}
								<span class="loading loading-xs loading-spinner opacity-60"></span>
							{/if}
						</div>

						{#if previewData.unsupported.length > 0}
							<Alert
								variant={onlyUnsupportedChanges ? 'error' : 'warning'}
								title={onlyUnsupportedChanges
									? "Changed parameters can't be updated in this model file"
									: 'Some changed parameters will be skipped'}
							>
								<div class="space-y-2 text-2xs">
									{#each unsupportedGroups as group (group.key)}
										{#if group.kind === 'external'}
											<div class="space-y-1">
												<div class="flex flex-wrap items-center justify-between gap-2">
													<div class="font-medium">
														<code class="font-mono">{group.ownerClass}</code>
														{#if group.sourceRelPath}
															<span class="opacity-75">in</span>
															<code class="font-mono">{group.sourceRelPath}</code>
														{/if}
													</div>
													{#if studio.hasDesktop && group.inLibrary && group.sourceFile}
														<button
															type="button"
															class="btn btn-outline btn-xs"
															onclick={() =>
																void studio.openModelInEditor(group.sourceFile)}
														>
															Open in Editor
														</button>
													{/if}
												</div>
												<p class="opacity-80">
													Defined in a shared component or spec outside this model file;
													skipped to avoid changing defaults for other models.
												</p>
												<ul class="list-disc space-y-0.5 pl-4">
													{#each group.items as item (item.path)}
														<li><code class="font-mono">{item.path}</code></li>
													{/each}
												</ul>
											</div>
										{:else}
											<ul class="list-disc space-y-0.5 pl-4">
												{#each group.items as item (item.path)}
													<li>
														<code class="font-mono">{item.path}</code>: {item.reason}
													</li>
												{/each}
											</ul>
										{/if}
									{/each}
								</div>
							</Alert>
						{/if}

						{#if hasChanges}
							{#if baseVer.status !== 'unverified'}
								<Alert variant="info" title="Resets verification status">
									<p>
										Applying parameter changes will reset Base's verification status to
										<strong>Unverified</strong> (any verification note will be preserved).
									</p>
								</Alert>
							{/if}

							{#if linkCount}
								<h3 class="text-xs font-semibold">Base links</h3>
								<ParamDiffTable
									rows={previewData.link_changes.map((ch) => ({
										path: ch.personal ? ch.path + ' (yours)' : ch.path,
										before: ch.before ? '=' + ch.before : 'Unlinked',
										after: ch.after ? '=' + ch.after : 'Unlinked',
									}))}
								/>
							{/if}
							{#if paramChangesCount}
								<ParamDiffTable
									rows={previewData.changes.map((ch) => ({
										path: ch.path,
										line: ch.line,
										before: ch.old_literal,
										after: ch.new_literal,
									}))}
								/>
							{/if}
						{:else if previewData.unsupported.length === 0 && !applySuccess}
							<div class="rounded-box bg-base-200/70 px-3 py-2 text-xs opacity-75">
								Live parameters already match the defaults in
								<code class="font-mono">{previewData.rel_path}</code>.
							</div>
						{/if}
					</section>

					{#if applyError}
						<Alert variant="error" compact>{applyError}</Alert>
					{/if}

					{#if applySuccess}
						<Alert variant="success" compact>{applySuccess}</Alert>
					{/if}
				</form>
			{/if}
		</div>
	{/if}

	{#snippet footer()}
		{#if previewError && !previewData}
			<div class="flex justify-end">
				<button type="button" class="btn btn-ghost btn-sm" onclick={closeModal}>Close</button>
			</div>
		{:else if previewData}
			<div class="flex items-center justify-between gap-3">
				<span class="hint truncate">{footerSummary}</span>
				<div class="flex shrink-0 items-center gap-2">
					<button type="button" class="btn btn-ghost btn-sm" disabled={applying} onclick={closeModal}>
						{applySuccess && !hasChanges ? 'Close' : 'Cancel'}
					</button>
					<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!canSubmit}>
						{#if applying}
							<span class="loading loading-xs loading-spinner"></span>
						{:else if hasPartialChanges && hasChanges}
							Update {previewData.changes.length} Local Default{previewData.changes.length === 1
								? ''
								: 's'}
						{:else}
							Update Source File
						{/if}
					</button>
				</div>
			</div>
		{/if}
	{/snippet}
</DialogShell>
