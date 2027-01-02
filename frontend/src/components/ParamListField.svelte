<script lang="ts">
	import type { Snippet } from 'svelte';
	import RowActionButton from './RowActionButton.svelte';
	import ParamField from './ParamField.svelte';
	import ParamLabel from './ParamLabel.svelte';
	import { describedByIds } from '../lib/describedBy';
	import { deepClone, isPlainObject, paramsEqual, prefixFieldPaths } from '../lib/params';
	import { describeParamValue, fieldValue, summarizeListItem } from '../lib/paramValues';
	import type { ParamField as ParamFieldType, ParamsRecord, ParamUpdateMode } from '../lib/types';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideCopy from '~icons/lucide/copy';
	import LucidePlus from '~icons/lucide/plus';
	import Badge from './Badge.svelte';
	import ResetButton from './ResetButton.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	interface Props {
		field: ParamFieldType;
		rootParams: ParamsRecord;
		groupParams: ParamsRecord;
		presetDefaults: ParamsRecord;
		onUpdate: (path: string, value: unknown, mode?: ParamUpdateMode) => void;
		onPreviewCommit?: () => void;
		/** Follows the label, as for any other field. */
		readmeLink?: Snippet;
		/** The callout shown under the list, which describes it too. */
		calloutId?: string;
	}

	let { field, rootParams, groupParams, presetDefaults, onUpdate, onPreviewCommit, readmeLink, calloutId }: Props =
		$props();

	const listUid = $props.id();

	let itemSchema = $derived(field.item!);
	let isStructured = $derived(itemSchema.type === 'group');
	let itemLabel = $derived(itemSchema.label || 'Item');

	let currentValue = $derived(fieldValue(field, rootParams));
	let isAutoNull = $derived(Boolean(field.nullable && (currentValue === null || currentValue === undefined)));
	let items = $derived<unknown[]>(Array.isArray(currentValue) ? currentValue : []);

	let presetDefaultValue = $derived(fieldValue(field, presetDefaults));
	let isModified = $derived(!paramsEqual(currentValue, presetDefaultValue));

	// Client-only stable keys & disclosure state per list item (never serialized into params)
	let nextKey = 0;
	let itemKeys = $state<number[]>([]);
	let openKeys = $state<Record<number, boolean>>({});
	let initialized = false;
	let internalUpdatePending = false;
	let lastItemsRef: unknown[] | null = null;
	let lastPresetDefaultsRef: ParamsRecord | null = null;

	function resetKeysForCount(count: number) {
		const freshKeys = Array.from({ length: count }, () => ++nextKey);
		itemKeys = freshKeys;
		openKeys = count === 1 ? { [freshKeys[0]]: true } : {};
	}

	$effect(() => {
		const currentItems = items;
		const currentPresetDefaults = presetDefaults;
		const count = currentItems.length;

		if (!initialized) {
			initialized = true;
			lastItemsRef = currentItems;
			lastPresetDefaultsRef = currentPresetDefaults;
			resetKeysForCount(count);
			return;
		}

		const presetChanged = currentPresetDefaults !== lastPresetDefaultsRef;
		const itemsReplacedExternally = !internalUpdatePending && currentItems !== lastItemsRef;
		internalUpdatePending = false;
		lastItemsRef = currentItems;
		lastPresetDefaultsRef = currentPresetDefaults;

		if (presetChanged || itemsReplacedExternally) {
			resetKeysForCount(count);
			return;
		}

		if (itemKeys.length !== count) {
			const next: number[] = [];
			for (let i = 0; i < count; i++) {
				next.push(itemKeys[i] ?? ++nextKey);
			}
			const keep = new Set(next);
			const prunedOpen: Record<number, boolean> = {};
			for (const [k, v] of Object.entries(openKeys)) {
				const numKey = Number(k);
				if (keep.has(numKey) && v) {
					prunedOpen[numKey] = true;
				}
			}
			itemKeys = next;
			openKeys = prunedOpen;
		}
	});

	function forwardUpdate(path: string, value: unknown, mode?: ParamUpdateMode) {
		internalUpdatePending = true;
		onUpdate(path, value, mode);
	}

	function ensureKeysForCurrentItems(): number[] {
		return items.map((_, i) => itemKeys[i] ?? ++nextKey);
	}

	function handleAddItem() {
		internalUpdatePending = true;
		const baseKeys = ensureKeysForCurrentItems();
		const key = ++nextKey;
		itemKeys = [...baseKeys, key];
		openKeys = { ...openKeys, [key]: true };
		const nextItem = deepClone(itemSchema.default);
		onUpdate(field.path, [...items, nextItem], 'immediate');
	}

	function handleDuplicateItem(index: number) {
		internalUpdatePending = true;
		const baseKeys = ensureKeysForCurrentItems();
		const key = ++nextKey;
		itemKeys = [...baseKeys.slice(0, index + 1), key, ...baseKeys.slice(index + 1)];
		openKeys = { ...openKeys, [key]: true };
		const cloned = deepClone(items[index]);
		const nextItems = [...items.slice(0, index + 1), cloned, ...items.slice(index + 1)];
		onUpdate(field.path, nextItems, 'immediate');
	}

	function handleRemoveItem(index: number) {
		internalUpdatePending = true;
		const baseKeys = ensureKeysForCurrentItems();
		const removedKey = baseKeys[index];
		itemKeys = baseKeys.filter((_, i) => i !== index);
		const nextOpen = { ...openKeys };
		delete nextOpen[removedKey];
		openKeys = nextOpen;
		const nextItems = items.filter((_, i) => i !== index);
		onUpdate(field.path, nextItems, 'immediate');
	}

	function handleSetAuto() {
		internalUpdatePending = true;
		itemKeys = [];
		openKeys = {};
		onUpdate(field.path, null, 'immediate');
	}

	function handleResetList() {
		const next = deepClone(presetDefaultValue);
		resetKeysForCount(Array.isArray(next) ? next.length : 0);
		internalUpdatePending = false;
		onUpdate(field.path, next, 'immediate');
	}

	function toggleItemOpen(key: number) {
		openKeys = { ...openKeys, [key]: !openKeys[key] };
	}

	function scopedChildrenFor(index: number): ParamFieldType[] {
		const prefix = `${field.path}.${index}`;
		return (itemSchema.children ?? []).map((child) => prefixFieldPaths(child, prefix));
	}

	function scopedScalarFieldFor(index: number): ParamFieldType {
		return {
			...itemSchema,
			path: `${field.path}.${index}`,
			label: `${itemLabel} ${index + 1}`,
		};
	}
</script>

<div
	class="w-full min-w-0 space-y-2"
	role="group"
	aria-label={field.label}
	aria-describedby={describedByIds(field.description && `${listUid}-description`, calloutId)}
>
	<!-- Header row -->
	<div class="flex min-w-0 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-1 items-center gap-1">
			<ParamLabel label={field.label} description={field.description} descriptionId="{listUid}-description" />
			{#if !isAutoNull}
				<Badge variant="ghost" class="font-mono opacity-70">{items.length}</Badge>
			{/if}
			{@render readmeLink?.()}
			{#if isModified}
				<ResetButton
					label="Reset {field.label} to {describeParamValue(presetDefaultValue, field, 'Auto')}"
					onclick={handleResetList}
				/>
			{/if}
		</div>

		<div class="flex shrink-0 items-center gap-1">
			{#if field.nullable && !isAutoNull}
				<ToolbarButton
					label="Auto"
					title="Reset {field.label} to Auto"
					ariaLabel="Auto — reset {field.label} to automatic"
					quiet
					onclick={handleSetAuto}
				/>
			{/if}
			<ToolbarButton
				icon={LucidePlus}
				label="Add"
				title="Add {itemLabel}"
				ariaLabel="Add {itemLabel}"
				onclick={handleAddItem}
			/>
		</div>
	</div>

	<!-- Body: Auto / Empty / List of Items -->
	{#if isAutoNull}
		<div
			class="hint flex items-center justify-between gap-2 rounded-lg border border-dashed border-base-300 bg-base-100/40 px-2.5 py-2"
		>
			<span class="truncate">Auto (calculated)</span>
		</div>
	{:else if items.length === 0}
		<div class="hint rounded-lg border border-dashed border-base-300 bg-base-100/40 px-3 py-2.5 text-center">
			No items configured. Click <span class="font-medium">Add</span> to create a {itemLabel.toLowerCase()}.
		</div>
	{:else if isStructured}
		<ul role="list" class="m-0 list-none space-y-2 p-0">
			{#each items as item, index (itemKeys[index] ?? -(index + 1))}
				{@const key = itemKeys[index] ?? -(index + 1)}
				{@const isOpen = Boolean(openKeys[key])}
				{@const panelId = `${listUid}-item-${key}`}
				{@const itemObj = isPlainObject(item) ? item : {}}
				{@const summaryText = summarizeListItem(itemObj, itemSchema.children ?? [], rootParams)}
				{@const scopedChildren = scopedChildrenFor(index)}
				<li class="min-w-0 overflow-hidden rounded-lg border border-base-300 bg-base-100/75">
					<div class="flex min-w-0 items-center gap-1 px-2 py-1.5">
						<button
							type="button"
							class="flex min-h-6 min-w-0 flex-1 cursor-pointer items-center gap-1.5 rounded px-0.5 text-left transition-colors hover:text-primary-text focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid"
							aria-expanded={isOpen}
							aria-controls={panelId}
							onclick={() => toggleItemOpen(key)}
						>
							<LucideChevronDown
								class="h-3 w-3 shrink-0 opacity-65 transition-transform duration-150 motion-reduce:transition-none {isOpen
									? 'rotate-0'
									: '-rotate-90'}"
								aria-hidden="true"
							/>
							<span class="shrink-0 text-xs leading-tight font-semibold">
								{itemLabel}
								{index + 1}
							</span>
							{#if summaryText}
								<span class="path-text truncate">{summaryText}</span>
							{/if}
						</button>

						<div class="flex shrink-0 items-center gap-0.5">
							<button
								type="button"
								class="btn btn-square h-6 min-h-6 w-6 min-w-6 btn-ghost opacity-60 btn-xs hover:opacity-100"
								title="Duplicate {itemLabel} {index + 1}"
								aria-label="Duplicate {itemLabel} {index + 1}"
								onclick={() => handleDuplicateItem(index)}
							>
								<LucideCopy class="h-3 w-3" aria-hidden="true" />
							</button>
							<RowActionButton
								kind="delete"
								label="Delete {itemLabel} {index + 1}"
								onclick={() => handleRemoveItem(index)}
							/>
						</div>
					</div>

					{#if isOpen}
						<div id={panelId} class="min-w-0 space-y-2.5 border-t border-base-300/70 px-2.5 pt-2 pb-2.5">
							{#each scopedChildren as child (child.path)}
								<ParamField
									field={child}
									inList
									{rootParams}
									groupParams={itemObj}
									{presetDefaults}
									onUpdate={forwardUpdate}
									{onPreviewCommit}
								/>
							{/each}
						</div>
					{/if}
				</li>
			{/each}
		</ul>
	{:else}
		<ul role="list" class="m-0 list-none space-y-1.5 p-0">
			{#each items as _, index (itemKeys[index] ?? -(index + 1))}
				{@const scalarField = scopedScalarFieldFor(index)}
				<li class="flex min-w-0 items-start gap-1.5">
					<div class="min-w-0 flex-1">
						<ParamField
							field={scalarField}
							inList
							{rootParams}
							{groupParams}
							{presetDefaults}
							onUpdate={forwardUpdate}
							{onPreviewCommit}
						/>
					</div>
					<RowActionButton
						kind="delete"
						label="Delete {itemLabel} {index + 1}"
						size="var(--param-control-height)"
						onclick={() => handleRemoveItem(index)}
					/>
				</li>
			{/each}
		</ul>
	{/if}
</div>
