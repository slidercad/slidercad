<script lang="ts">
	import { tick } from 'svelte';
	import { errorMessage } from '../lib/errors';
	import { cleanLayoutName, layouts, sameLayoutName } from '../lib/layouts.svelte';
	import LucidePenLine from '~icons/lucide/pen-line';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import IconButton from './IconButton.svelte';
	import LayoutIcon from './LayoutIcon.svelte';
	import RowActionButton from './RowActionButton.svelte';

	/** Renames and deletes the layouts the user saved. */
	let editing = $state<{ name: string; action: 'rename' | 'delete' } | null>(null);
	let newName = $state('');
	let busy = $state(false);
	let error = $state('');
	let nameInputEl: HTMLInputElement | undefined = $state();
	let listEl: HTMLUListElement | undefined = $state();
	let keepButtonEl: HTMLButtonElement | undefined = $state();
	let closeButtonEl: HTMLButtonElement | undefined = $state();
	const takenId = $props.id();

	let open = $derived(layouts.dialog === 'manage');
	let cleanName = $derived(cleanLayoutName(newName));
	let nameTaken = $derived.by(() => {
		const other = layouts.findSaved(cleanName);
		return layouts.isBuiltIn(cleanName) || (other !== undefined && other.name !== editing?.name);
	});

	$effect(() => {
		if (!open) return;
		editing = null;
		error = '';
	});

	function closeModal() {
		if (!busy) layouts.dialog = null;
	}

	/** Escape leaves the row being changed first, then the dialog. */
	function cancel() {
		if (editing && !busy) leave();
		else closeModal();
	}

	async function startRename(name: string) {
		editing = { name, action: 'rename' };
		newName = name;
		error = '';
		await tick();
		// WebKit does not focus a box for selecting its text.
		nameInputEl?.focus();
		nameInputEl?.select();
	}

	async function startDelete(name: string) {
		editing = { name, action: 'delete' };
		await tick();
		keepButtonEl?.focus();
	}

	/** The pressed button goes away with each step, so the focus is handed to the one that takes its place. */
	async function focusButton(label: string) {
		await tick();
		listEl?.querySelector<HTMLElement>(`[aria-label="${CSS.escape(label)}"]`)?.focus();
	}

	/** Back to the row's buttons, on the one that was pressed. */
	function leave() {
		if (!editing) return;
		const { name, action } = editing;
		editing = null;
		void focusButton(`${action === 'rename' ? 'Rename' : 'Delete'} ${name}`);
	}

	async function run(change: () => Promise<void>, done: () => void) {
		busy = true;
		error = '';
		try {
			await change();
			editing = null;
			done();
		} catch (err) {
			error = errorMessage(err);
			// What had the focus was off meanwhile, which drops it.
			void tick().then(() => (nameInputEl ?? keepButtonEl)?.focus());
		} finally {
			busy = false;
		}
	}

	function submitRename(e: SubmitEvent) {
		e.preventDefault();
		const name = editing?.name;
		if (!name || !cleanName || nameTaken) return;
		const next = cleanName;
		if (next === name) leave();
		else
			void run(
				() => layouts.rename(name, next),
				() => void focusButton(`Rename ${next}`),
			);
	}
</script>

<DialogShell {open} title="Manage Layouts" {busy} width="w-[28rem]" draggable onclose={closeModal} oncancel={cancel}>
	<div class="space-y-3">
		{#if layouts.saved.length === 0}
			<div class="rounded-box border border-dashed border-base-300 p-3 text-center text-xs opacity-70">
				No saved layouts. Save one from the layout menu in the title bar.
			</div>
		{:else}
			<ul bind:this={listEl} class="space-y-1" aria-label="Saved layouts">
				{#each layouts.saved as { name, arrangement } (name)}
					{@const action = editing && sameLayoutName(editing.name, name) ? editing.action : null}
					<li class="rounded-field border border-base-300 px-2 py-1 text-xs">
						<div class="flex min-h-7 items-center gap-2">
							<LayoutIcon {arrangement} class="size-4 shrink-0 opacity-75" />
							{#if action === 'rename'}
								<form class="flex min-w-0 flex-1 items-center gap-1" onsubmit={submitRename} novalidate>
									<input
										bind:this={nameInputEl}
										type="text"
										bind:value={newName}
										disabled={busy}
										maxlength="60"
										aria-label="New name for {name}"
										aria-invalid={nameTaken ? 'true' : undefined}
										aria-describedby={nameTaken ? takenId : undefined}
										class="input-bordered input min-w-0 flex-1 input-xs"
										class:input-error={nameTaken}
									/>
									<button
										type="submit"
										class="btn btn-primary btn-xs"
										disabled={busy || !cleanName || nameTaken}
									>
										Rename
									</button>
									<button type="button" class="btn btn-ghost btn-xs" disabled={busy} onclick={leave}>
										Cancel
									</button>
								</form>
							{:else}
								<span class="min-w-0 flex-1 truncate" title={name}>{name}</span>
								{#if action === 'delete'}
									<button
										type="button"
										class="btn btn-error btn-xs"
										disabled={busy}
										onclick={() =>
											void run(
												() => layouts.delete(name),
												() => void tick().then(() => closeButtonEl?.focus()),
											)}
									>
										Delete
									</button>
									<button
										bind:this={keepButtonEl}
										type="button"
										class="btn btn-ghost btn-xs"
										disabled={busy}
										onclick={leave}
									>
										Cancel
									</button>
								{:else}
									<IconButton
										icon={LucidePenLine}
										label="Rename {name}"
										title="Rename"
										disabled={busy}
										quiet
										onclick={() => void startRename(name)}
									/>
									<RowActionButton
										kind="delete"
										label="Delete {name}"
										title="Delete"
										disabled={busy}
										onclick={() => void startDelete(name)}
									/>
								{/if}
							{/if}
						</div>
						{#if action === 'rename' && nameTaken}
							<p id={takenId} class="hint hint--error">Another layout has this name.</p>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
		<p class="hint">To change what a layout has, pick it, move the panes, and save it again under the same name.</p>
		{#if error}
			<Alert variant="error" compact>{error}</Alert>
		{/if}
	</div>

	{#snippet footer()}
		<div class="flex justify-end">
			<button
				bind:this={closeButtonEl}
				type="button"
				class="btn btn-ghost btn-sm"
				disabled={busy}
				onclick={closeModal}
			>
				Close
			</button>
		</div>
	{/snippet}
</DialogShell>
