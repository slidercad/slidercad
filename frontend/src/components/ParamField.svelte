<script lang="ts">
	import PresetPicker from './PresetPicker.svelte';
	import InfoTooltip from './InfoTooltip.svelte';
	import ParamGroup from './ParamGroup.svelte';
	import ParamLabel from './ParamLabel.svelte';
	import ParamListField from './ParamListField.svelte';
	import Self from './ParamField.svelte';
	import {
		componentPresetValues,
		deepClone,
		getGroupDefaultsForField,
		getParamByPath,
		isPlainObject,
		isSpecField,
		paramsEqual,
		setParamByPath,
		stepNumber,
	} from '../lib/params';
	import {
		activePickerKey,
		AUTO_PRESET_KEY,
		autoPresetWarnings,
		dynamicErrorNotices,
		effectiveBounds,
		isAutoSpec,
		isFieldShown,
		limitNotice,
		pickerPresets,
		selectedPresetMismatch,
		unavailablePresets,
		widenToValue,
		type DynamicState,
	} from '../lib/dynamic';
	import type { ReadmeLink } from '../lib/readmeParameters';
	import type { ComponentPresetBundle, ParamField, ParamsRecord, ParamUpdateMode } from '../lib/types';
	import LucideBookOpen from '~icons/lucide/book-open';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideComponent from '~icons/lucide/component';
	import LucideRotateCcw from '~icons/lucide/rotate-ccw';
	import LucideTable2 from '~icons/lucide/table-2';

	interface Props {
		field: ParamField;
		/** For a group: draw it as a section of the pane rather than a card. */
		section?: boolean;
		/** Inside a standalone spec editor, unset fields mean "Not set" (not "Auto") and required fields are marked. */
		inSpec?: boolean;
		rootParams: ParamsRecord;
		groupParams: ParamsRecord;
		presetDefaults: ParamsRecord;
		components?: Record<string, ComponentPresetBundle>;
		externalComponentLibraries?: Record<string, string>;
		selectedComponentPresets?: Record<string, string>;
		presetComponentPresets?: Record<string, string>;
		/** What the model's functions said about each field, by path: limits, visibility, fitting presets. */
		dynamicState?: DynamicState;
		onUpdate: (path: string, value: unknown, mode?: ParamUpdateMode) => void;
		onPreviewCommit?: () => void;
		onToggleNullableGroup?: (path: string, field: ParamField, enabled: boolean) => void;
		onSelectComponentPreset?: (path: string, presetKey: string) => void;
		onResetComponentGroup?: (path: string) => void;
		onOpenComponent?: (componentId: string) => void;
		/** Where a README explains each field, by field path. */
		readmeLinks?: Record<string, ReadmeLink>;
		onOpenReadme?: (link: ReadmeLink) => void;
	}

	let {
		field,
		section = false,
		inSpec = false,
		rootParams,
		groupParams,
		presetDefaults,
		components = {},
		externalComponentLibraries = {},
		selectedComponentPresets = {},
		presetComponentPresets = {},
		dynamicState = {},
		onUpdate,
		onPreviewCommit,
		onToggleNullableGroup,
		onSelectComponentPreset,
		onResetComponentGroup,
		onOpenComponent,
		readmeLinks = {},
		onOpenReadme,
	}: Props = $props();

	let descriptionId = $derived(`param-${field.path}-description`);
	let describedBy = $derived(field.description ? descriptionId : undefined);
	let readmeLink = $derived(readmeLinks[field.path]);
	let fieldDynamic = $derived(dynamicState[field.path]);
	let isVisible = $derived(isFieldShown(field, fieldDynamic, rootParams, groupParams));
	let errorNotices = $derived(dynamicErrorNotices(fieldDynamic));

	// For group fields
	let toggleChild = $derived(
		field.type === 'group' && !field.nullable
			? (field.children?.find((c) => c.name === 'enabled' && c.type === 'bool' && !c.nullable) ?? null)
			: null,
	);
	let isNullableGroup = $derived(field.type === 'group' && Boolean(field.nullable));
	// An Auto spec is null by default and picks its preset from the model: a picker, never an ON/OFF toggle.
	let isAuto = $derived(isAutoSpec(field));
	let isToggleableGroup = $derived(!isAuto && (toggleChild !== null || isNullableGroup));

	let bodyChildren = $derived(
		field.type === 'group'
			? (field.children ?? []).filter((c) => !c.hidden && !(toggleChild && c.name === toggleChild.name))
			: [],
	);

	let rawCurrentValue = $derived(getParamByPath(rootParams, field.path));
	let currentValue = $derived(rawCurrentValue !== undefined ? rawCurrentValue : field.default);
	let rawPresetDefaultValue = $derived(getParamByPath(presetDefaults, field.path));
	let presetDefaultValue = $derived(rawPresetDefaultValue !== undefined ? rawPresetDefaultValue : field.default);
	let isModified = $derived(
		field.type !== 'group'
			&& (presetDefaultValue !== undefined || Boolean(field.nullable))
			&& !paramsEqual(currentValue, presetDefaultValue),
	);

	let childGroupParams = $derived<ParamsRecord>(
		isPlainObject(currentValue) ? currentValue : getGroupDefaultsForField(field),
	);

	let toggleChecked = $derived(
		isAuto
			? true
			: toggleChild
				? Boolean(getParamByPath(rootParams, toggleChild.path))
				: isNullableGroup
					? currentValue !== null && currentValue !== undefined
					: true,
	);
	let toggleDefaultValue = $derived(
		toggleChild
			? Boolean(getParamByPath(presetDefaults, toggleChild.path))
			: isNullableGroup
				? presetDefaultValue !== null && presetDefaultValue !== undefined
				: true,
	);
	let isToggleModified = $derived(isToggleableGroup && toggleChecked !== toggleDefaultValue);

	// Component-backed group state
	let componentId = $derived(field.type === 'group' ? (field.component_id ?? '') : '');
	let isSpecLink = $derived(isSpecField(field));
	let nullLabel = $derived(inSpec || isSpecLink ? 'Not set' : 'Auto');
	let linkKindLabel = $derived(isSpecLink ? 'Spec' : 'Component');
	let componentExternalLibrary = $derived(componentId ? (externalComponentLibraries[componentId] ?? '') : '');
	let componentLabel = $derived(field.component_name || field.label);
	let componentActionTitle = $derived(
		componentExternalLibrary
			? `Open ${componentLabel} ${isSpecLink ? 'spec' : 'component'} (from ${componentExternalLibrary})`
			: `Open ${componentLabel} ${isSpecLink ? 'spec' : 'component'}`,
	);
	let componentBundle = $derived<ComponentPresetBundle | null>(
		componentId && components[componentId] ? components[componentId] : null,
	);
	let activeComponentPresetKey = $derived(
		componentId ? activePickerKey(field, currentValue, selectedComponentPresets[field.path] || 'base') : '',
	);
	let savedComponentPresetKey = $derived(
		componentId
			? presetComponentPresets[field.path] || (isAuto && presetDefaultValue == null ? AUTO_PRESET_KEY : 'base')
			: '',
	);
	let pickerOptions = $derived(componentBundle ? pickerPresets(field, fieldDynamic, componentBundle.presets) : []);
	let activeComponentPreset = $derived(pickerOptions.find((p) => p.key === activeComponentPresetKey) ?? null);
	let autoWarnings = $derived(
		componentBundle
			? autoPresetWarnings(field, fieldDynamic, componentBundle.presets, activeComponentPresetKey)
			: [],
	);

	/** Auto is the group's null, as turning an optional spec off; a preset is that spec's values. */
	function chooseComponentPreset(key: string) {
		if (key === AUTO_PRESET_KEY) {
			if (currentValue !== null && currentValue !== undefined) onToggleNullableGroup?.(field.path, field, false);
		} else {
			onSelectComponentPreset?.(field.path, key);
		}
	}
	let isMissingComponentPreset = $derived(
		Boolean(
			componentId
			&& componentBundle
			&& activeComponentPresetKey
			&& activeComponentPresetKey !== 'base'
			&& activeComponentPresetKey !== AUTO_PRESET_KEY
			&& !activeComponentPreset,
		),
	);
	let componentPresetBaseline = $derived.by<ParamsRecord | null>(() => {
		if (!componentId) return null;
		return componentPresetValues(field, activeComponentPresetKey, components);
	});
	let isComponentGroupOverridden = $derived.by(() => {
		if (!componentId || !toggleChecked || !isPlainObject(currentValue) || componentPresetBaseline === null) {
			return false;
		}
		const visibleChildren = (field.children ?? []).filter((c) => !c.hidden);
		if (visibleChildren.length === 0) return false;
		return visibleChildren.some((c) => !paramsEqual(currentValue[c.name], componentPresetBaseline[c.name]));
	});
	let isComponentPresetRefModified = $derived(
		Boolean(componentId && toggleChecked && activeComponentPresetKey !== savedComponentPresetKey),
	);
	let childPresetDefaults = $derived.by<ParamsRecord>(() => {
		if (componentId && componentPresetBaseline !== null) {
			return setParamByPath(presetDefaults, field.path, componentPresetBaseline);
		}
		return presetDefaults;
	});

	function formatValueForLabel(value: unknown, targetField: ParamField): string {
		if (value === null || value === undefined) return nullLabel;
		if (targetField.type === 'list' && Array.isArray(value)) {
			return `${value.length} ${value.length === 1 ? 'item' : 'items'}`;
		}
		if (targetField.type === 'bool') return value ? 'On' : 'Off';
		if (targetField.type === 'int' || targetField.type === 'float') {
			return targetField.unit ? `${value} ${targetField.unit}` : String(value);
		}
		if (typeof value === 'string') {
			return value === '' ? 'empty' : `"${value}"`;
		}
		if (typeof value === 'object') {
			return JSON.stringify(value);
		}
		return String(value);
	}

	let resetActionLabel = $derived(`Reset ${field.label} to ${formatValueForLabel(presetDefaultValue, field)}`);
	let toggleResetActionLabel = $derived(`Reset Enable ${field.label} to ${toggleDefaultValue ? 'On' : 'Off'}`);

	interface ReadonlyValueEntry {
		path: string;
		label: string;
		value: string;
	}

	let hiddenValueEntries = $derived.by<ReadonlyValueEntry[]>(() => {
		if (field.type !== 'group' || !componentId || bodyChildren.length > 0 || isAuto) return [];
		const entries: ReadonlyValueEntry[] = [];
		const collect = (list: ParamField[], groupObj: ParamsRecord, labelPrefix: string) => {
			for (const child of list) {
				if (!isFieldShown(child, dynamicState[child.path], rootParams, groupObj)) continue;
				const raw = groupObj[child.name];
				const val = raw !== undefined ? raw : child.default;
				const fullLabel = labelPrefix ? `${labelPrefix} · ${child.label}` : child.label;
				if (child.type === 'group') {
					if (val === null || val === undefined) {
						entries.push({ path: child.path, label: fullLabel, value: isSpecLink ? 'Not set' : 'Off' });
					} else if (isPlainObject(val)) {
						collect(child.children ?? [], val, fullLabel);
					}
					continue;
				}
				entries.push({
					path: child.path,
					label: fullLabel,
					value: formatValueForLabel(val, child),
				});
			}
		};
		collect(field.children ?? [], childGroupParams, '');
		return entries;
	});

	let presetMismatch = $derived(
		selectedPresetMismatch(
			fieldDynamic,
			activeComponentPresetKey,
			activeComponentPreset?.label ?? activeComponentPresetKey,
		),
	);

	let detailsOpen = $state(true);
	let lastToggleState = $state<boolean | null>(null);
	let valuesPeekOpen = $state(false);
	let isCollapsibleGroup = $derived(bodyChildren.length > 0 || (isToggleableGroup && componentBundle !== null));

	$effect(() => {
		if (field.type === 'group' && isToggleableGroup) {
			if (lastToggleState === null || lastToggleState !== toggleChecked) {
				detailsOpen = toggleChecked;
				lastToggleState = toggleChecked;
			}
		}
	});

	// Numeric helpers
	let isInt = $derived(field.type === 'int');
	let stepVal = $derived(field.step ?? (isInt ? 1 : 0.1));
	// Values are never rewritten: typing clamps to static bounds only, and the slider and stepper
	// widen the model's limits to include a value already past them.
	let bounds = $derived(effectiveBounds(field, fieldDynamic));
	let hasRange = $derived(bounds.min !== undefined && bounds.max !== undefined);
	let numValue = $derived<number | null>(
		typeof currentValue === 'number' && Number.isFinite(currentValue)
			? currentValue
			: currentValue === null || currentValue === undefined || currentValue === ''
				? null
				: Number.isFinite(Number(currentValue))
					? Number(currentValue)
					: null,
	);
	let controlBounds = $derived(widenToValue(bounds, numValue));
	let rangeValue = $derived<number>(numValue !== null ? numValue : (controlBounds.min ?? 0));
	let notice = $derived(limitNotice(field, bounds, fieldDynamic, numValue));

	function handleNumberInput(raw: string) {
		const trimmed = raw.trim();
		if (trimmed === '') {
			if (field.nullable) {
				onUpdate(field.path, null, 'debounced');
			}
			return;
		}
		const parsed = isInt ? Math.round(Number(trimmed)) : Number(trimmed);
		if (!Number.isFinite(parsed)) return;
		onUpdate(field.path, parsed, 'debounced');
	}

	function commitNormalizedNumber(input: HTMLInputElement, mode: ParamUpdateMode, forceImmediate = false) {
		const trimmed = input.value.trim();
		if (trimmed === '') {
			if (input.validity && !input.validity.valid) {
				input.value = numValue === null ? '' : String(numValue);
				return;
			}
			if (field.nullable) {
				if (numValue !== null || forceImmediate) {
					onUpdate(field.path, null, mode);
				}
				input.value = '';
			} else {
				input.value = numValue === null ? '' : String(numValue);
			}
			return;
		}
		let parsed = isInt ? Math.round(Number(trimmed)) : Number(trimmed);
		if (!Number.isFinite(parsed)) {
			input.value = numValue === null ? '' : String(numValue);
			return;
		}
		if (field.min !== undefined && Number.isFinite(field.min)) {
			parsed = Math.max(field.min, parsed);
		}
		if (field.max !== undefined && Number.isFinite(field.max)) {
			parsed = Math.min(field.max, parsed);
		}
		input.value = String(parsed);
		if (parsed !== numValue || forceImmediate) {
			onUpdate(field.path, parsed, mode);
		}
	}

	function handleStep(direction: -1 | 1) {
		const next = stepNumber(numValue, direction, stepVal, isInt, controlBounds.min, controlBounds.max);
		onUpdate(field.path, next, 'debounced');
	}

	let rangePointerDown = false;
	let rangeDragged = false;
	let rangeStartValue: number | null = null;

	function parseNumericValue(raw: string): number | null {
		const parsed = isInt ? Math.round(Number(raw)) : Number(raw);
		return Number.isFinite(parsed) ? parsed : null;
	}

	function handleRangePointerDown() {
		rangePointerDown = true;
		rangeDragged = false;
		rangeStartValue = numValue;
	}

	function handleRangeKeyDown() {
		rangePointerDown = false;
		rangeDragged = false;
	}

	function handleRangeInput(raw: string) {
		const parsed = parseNumericValue(raw);
		if (parsed === null) return;
		if (rangePointerDown) {
			// Live-update UI readout and conditional fields while dragging, deferring CAD rebuild to release.
			rangeDragged = true;
			onUpdate(field.path, parsed, 'preview');
		} else {
			onUpdate(field.path, parsed, 'debounced');
		}
	}

	function handleRangeChange(raw: string) {
		const parsed = parseNumericValue(raw);
		const wasPointer = rangePointerDown || rangeDragged;
		rangePointerDown = false;
		rangeDragged = false;
		if (parsed === null) return;
		if (wasPointer) {
			onUpdate(field.path, parsed, 'immediate');
		}
	}

	function handleRangePointerUp(raw: string) {
		rangePointerDown = false;
		if (rangeDragged) {
			const parsed = parseNumericValue(raw);
			if (parsed !== null && parsed === rangeStartValue) {
				// Dragged away and returned to the original value: browser will not fire `change`.
				rangeDragged = false;
				onPreviewCommit?.();
			}
		}
	}

	function handleRangeCancel(raw: string) {
		const hadDrag = rangeDragged;
		rangePointerDown = false;
		rangeDragged = false;
		if (hadDrag) {
			const parsed = parseNumericValue(raw);
			if (parsed !== null) {
				onUpdate(field.path, parsed, 'immediate');
			} else {
				onPreviewCommit?.();
			}
		}
	}

	function handleClearNullable() {
		onUpdate(field.path, null, 'immediate');
	}

	function handleToggleGroupChange(checked: boolean) {
		if (toggleChild) {
			detailsOpen = checked;
			lastToggleState = checked;
			onUpdate(toggleChild.path, checked, 'immediate');
			return;
		}
		if (isNullableGroup) {
			detailsOpen = checked;
			lastToggleState = checked;
			onToggleNullableGroup?.(field.path, field, checked);
		}
	}

	function handleResetField() {
		onUpdate(field.path, deepClone(presetDefaultValue), 'immediate');
	}

	function handleResetToggle(e: MouseEvent) {
		e.preventDefault();
		e.stopPropagation();
		handleToggleGroupChange(toggleDefaultValue);
	}
</script>

{#snippet resetIconButton(actionLabel: string, onReset: (e: MouseEvent) => void)}
	<button
		type="button"
		class="inline-flex shrink-0 cursor-pointer items-center justify-center rounded-full p-0.5 text-primary-text transition-colors hover:bg-primary/15 focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid"
		title={actionLabel}
		aria-label={actionLabel}
		onclick={onReset}
	>
		<LucideRotateCcw class="h-3 w-3" aria-hidden="true" />
	</button>
{/snippet}

{#snippet fieldLabel(controlId?: string)}
	<ParamLabel label={field.label} unit={field.unit} description={field.description} {descriptionId} for={controlId} />
{/snippet}

{#snippet readmeLinkButton()}
	{#if readmeLink && onOpenReadme}
		<InfoTooltip
			class="p-0.5 text-base-content/45 hover:text-base-content/90 focus-visible:text-base-content"
			text="Open the README"
			actionLabel="Open the README {readmeLink.headingId ? 'at' : 'for'} {field.label}"
			onAction={() => onOpenReadme(readmeLink)}
		>
			<LucideBookOpen class="h-3 w-3" aria-hidden="true" />
		</InfoTooltip>
	{/if}
{/snippet}

{#snippet groupLinks()}
	{@render readmeLinkButton()}
	{#if componentId && onOpenComponent}
		{@render componentLinkButton()}
	{/if}
{/snippet}

{#snippet componentLinkButton()}
	<InfoTooltip
		class="gap-1 px-1 py-0.5 text-3xs font-medium transition-colors {isSpecLink
			? 'text-accent-text hover:bg-accent/10'
			: 'text-secondary-text hover:bg-secondary/10'}"
		actionLabel={componentActionTitle}
		onAction={() => onOpenComponent?.(componentId)}
		content={componentLinkTooltip}
	>
		{#if isSpecLink}
			<LucideTable2 class="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
		{:else}
			<LucideComponent class="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
		{/if}
		<span class="max-w-28 truncate">{componentExternalLibrary || linkKindLabel}</span>
	</InfoTooltip>
{/snippet}

{#snippet componentLinkTooltip()}
	<p>{componentActionTitle}</p>
	{#if isSpecLink && toggleChecked}
		{@render valueList()}
	{/if}
{/snippet}

{#snippet valueList()}
	<dl class="mt-1.5 space-y-1 text-2xs">
		{#each hiddenValueEntries as entry (entry.path)}
			<div class="flex min-w-0 items-baseline justify-between gap-2">
				<dt class="truncate opacity-65">{entry.label}</dt>
				<dd class="shrink-0 font-mono opacity-90">{entry.value}</dd>
			</div>
		{/each}
	</dl>
{/snippet}

{#snippet componentPresetPicker(bundle: ComponentPresetBundle)}
	<PresetPicker
		presets={pickerOptions}
		selectedKey={activeComponentPresetKey}
		preferredKey={field.component_preset ?? 'base'}
		modified={isComponentGroupOverridden}
		label="{field.label} preset"
		fallbackText={isMissingComponentPreset ? `${activeComponentPresetKey} (missing)` : 'Base'}
		hideBaseBadge={isSpecLink}
		compactTrigger={isSpecLink}
		unavailable={unavailablePresets(fieldDynamic, activeComponentPresetKey)}
		onSelect={chooseComponentPreset}
	/>
{/snippet}

{#snippet componentPresetReset(bundle: ComponentPresetBundle)}
	{#if isComponentGroupOverridden}
		{@render resetIconButton(`Reset ${field.label} overrides to ${activeComponentPreset?.label ?? 'Base'}`, () =>
			onResetComponentGroup?.(field.path),
		)}
	{:else if isComponentPresetRefModified}
		{@render resetIconButton(
			`Reset ${field.label} preset to ${pickerOptions.find((p) => p.key === savedComponentPresetKey)?.label ?? savedComponentPresetKey}`,
			() => chooseComponentPreset(savedComponentPresetKey),
		)}
	{/if}
{/snippet}

{#snippet componentPresetWarnings(bundle: ComponentPresetBundle)}
	{#if isMissingComponentPreset}
		<div class="hint hint--warning flex items-center gap-1">
			<span>Preset "{activeComponentPresetKey}" not found — using defaults.</span>
		</div>
	{/if}
	{#each autoWarnings as message (message)}
		<div class="hint hint--warning break-words">{message}</div>
	{/each}
	{#if presetMismatch}
		<div class="hint hint--warning break-words">{presetMismatch}</div>
	{/if}
	{#if bundle.presets_error}
		<div class="hint hint--warning break-words">
			{bundle.presets_error}
		</div>
	{/if}
{/snippet}

{#snippet specPicker()}
	<div class="w-full min-w-0 space-y-1" role="group" aria-label={field.label} aria-describedby={describedBy}>
		<div class="flex min-w-0 items-center gap-1">
			{@render fieldLabel()}
			{@render readmeLinkButton()}
			{#if componentId && onOpenComponent}
				{@render componentLinkButton()}
			{/if}
			{#if componentBundle && toggleChecked}
				{@render componentPresetReset(componentBundle)}
			{/if}
			{#if isToggleableGroup}
				<span class="ml-auto flex shrink-0 items-center gap-1.5">{@render groupToggle()}</span>
			{/if}
		</div>
		{#if componentBundle && toggleChecked}
			{@render componentPresetPicker(componentBundle)}
			{@render componentPresetWarnings(componentBundle)}
		{/if}
		{@render dynamicNotices()}
	</div>
{/snippet}

<!-- What the model said about this field: a limit its value is past, or a function that failed. -->
{#snippet dynamicNotices()}
	{#if notice}
		<div class="hint hint--warning">{notice}</div>
	{/if}
	{#each errorNotices as message (message)}
		<div class="hint hint--warning break-words">{message}</div>
	{/each}
{/snippet}

{#snippet groupToggle()}
	{#if isToggleModified}
		{@render resetIconButton(toggleResetActionLabel, handleResetToggle)}
	{/if}
	<input
		type="checkbox"
		class="toggle toggle-primary toggle-xs"
		aria-label="Enable {field.label}"
		checked={toggleChecked}
		onchange={(e) => handleToggleGroupChange((e.currentTarget as HTMLInputElement).checked)}
	/>
{/snippet}

<!-- A linked component with every parameter hidden still lists the values it uses. -->
{#snippet hiddenValues()}
	<div>
		<button
			type="button"
			class="hint inline-flex cursor-pointer items-center gap-1 transition-opacity hover:opacity-100"
			aria-expanded={valuesPeekOpen}
			onclick={() => (valuesPeekOpen = !valuesPeekOpen)}
		>
			<LucideChevronDown
				class="h-3 w-3 shrink-0 transition-transform duration-150 motion-reduce:transition-none {valuesPeekOpen
					? 'rotate-0'
					: '-rotate-90'}"
				aria-hidden="true"
			/>
			<span>Values ({hiddenValueEntries.length})</span>
		</button>
		{#if valuesPeekOpen}
			{@render valueList()}
		{/if}
	</div>
{/snippet}

{#snippet groupBody()}
	{#if componentBundle}
		<div class="space-y-1.5 {bodyChildren.length > 0 ? 'border-b border-base-300/60 pb-2' : ''}">
			<div class="flex min-w-0 items-center gap-1.5">
				<span class="hint shrink-0 font-medium" aria-hidden="true"> Preset </span>
				<div class="min-w-0 flex-1">{@render componentPresetPicker(componentBundle)}</div>
				{@render componentPresetReset(componentBundle)}
			</div>
			{@render componentPresetWarnings(componentBundle)}
		</div>
	{/if}
	{#if hiddenValueEntries.length > 0 && !isToggleableGroup}
		{@render hiddenValues()}
	{/if}
	{#each bodyChildren as child (child.path)}
		<Self
			field={child}
			{inSpec}
			{rootParams}
			groupParams={childGroupParams}
			presetDefaults={childPresetDefaults}
			{components}
			{externalComponentLibraries}
			{selectedComponentPresets}
			{presetComponentPresets}
			{dynamicState}
			{onUpdate}
			{onPreviewCommit}
			{onToggleNullableGroup}
			{onSelectComponentPreset}
			{onResetComponentGroup}
			{onOpenComponent}
			{readmeLinks}
			{onOpenReadme}
		/>
	{/each}
{/snippet}

{#if isVisible}
	{#if field.type === 'group'}
		{#if isSpecLink}
			{@render specPicker()}
		{:else if isCollapsibleGroup || componentId || isToggleableGroup}
			<ParamGroup
				label={field.label}
				description={field.description}
				{section}
				collapsible={isCollapsibleGroup}
				bind:open={detailsOpen}
				inactive={isToggleableGroup && !toggleChecked}
				links={groupLinks}
				actions={isToggleableGroup ? groupToggle : undefined}
				children={isCollapsibleGroup || componentBundle || (hiddenValueEntries.length > 0 && !isToggleableGroup)
					? groupBody
					: undefined}
			/>
		{/if}
	{:else if field.type === 'list' && field.item}
		<ParamListField
			{field}
			{rootParams}
			{groupParams}
			{presetDefaults}
			{onUpdate}
			{onPreviewCommit}
			readmeLink={readmeLinkButton}
		/>
		{@render dynamicNotices()}
	{:else if field.type === 'bool' && field.nullable}
		<div class="w-full min-w-0 py-0.5">
			<div
				class="flex min-w-0 flex-col justify-between gap-1.5 @[240px]:flex-row @[240px]:items-center @[240px]:gap-2"
			>
				<div class="flex min-w-0 flex-1 items-center gap-1">
					{@render fieldLabel()}
					{@render readmeLinkButton()}
					{#if isModified}
						{@render resetIconButton(resetActionLabel, handleResetField)}
					{/if}
				</div>
				<div
					class="join shrink-0 self-end @[240px]:self-auto"
					role="group"
					aria-label={field.label}
					aria-describedby={describedBy}
				>
					<button
						type="button"
						class="btn join-item px-1.5 btn-xs {currentValue === null || currentValue === undefined
							? 'btn-primary'
							: 'border-(--field-border-color) btn-ghost'}"
						onclick={() => onUpdate(field.path, null, 'immediate')}
					>
						{nullLabel}
					</button>
					<button
						type="button"
						class="btn join-item px-1.5 btn-xs {currentValue === true
							? 'btn-primary'
							: 'border-(--field-border-color) btn-ghost'}"
						onclick={() => onUpdate(field.path, true, 'immediate')}
					>
						On
					</button>
					<button
						type="button"
						class="btn join-item px-1.5 btn-xs {currentValue === false
							? 'btn-primary'
							: 'border-(--field-border-color) btn-ghost'}"
						onclick={() => onUpdate(field.path, false, 'immediate')}
					>
						Off
					</button>
				</div>
			</div>
		</div>
	{:else if field.type === 'bool'}
		<div class="w-full min-w-0 py-0.5">
			<div class="flex min-w-0 items-center justify-between gap-2">
				<div class="flex min-w-0 flex-1 items-center gap-1">
					{@render fieldLabel(`param-${field.path}`)}
					{@render readmeLinkButton()}
					{#if isModified}
						{@render resetIconButton(resetActionLabel, handleResetField)}
					{/if}
				</div>
				<input
					id="param-{field.path}"
					aria-describedby={describedBy}
					type="checkbox"
					class="toggle shrink-0 toggle-primary toggle-xs"
					checked={Boolean(currentValue)}
					onchange={(e) => onUpdate(field.path, (e.currentTarget as HTMLInputElement).checked, 'immediate')}
				/>
			</div>
		</div>
	{:else if field.type === 'enum'}
		<div class="w-full min-w-0">
			<div class="flex min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-1">
				<div class="flex max-w-full min-w-0 flex-auto items-center gap-1">
					{@render fieldLabel(`param-${field.path}`)}
					{@render readmeLinkButton()}
					{#if isModified}
						{@render resetIconButton(resetActionLabel, handleResetField)}
					{/if}
				</div>
				<select
					id="param-{field.path}"
					aria-describedby={describedBy}
					class="select-bordered param-select select select-xs"
					value={currentValue === null || currentValue === undefined ? '' : String(currentValue)}
					onchange={(e) => {
						const v = (e.currentTarget as HTMLSelectElement).value;
						onUpdate(field.path, field.nullable && v === '' ? null : v, 'immediate');
					}}
				>
					{#if field.nullable}
						<option value="">{nullLabel}</option>
					{/if}
					{#each field.choices ?? [] as choice (choice)}
						<option value={choice}>{choice}</option>
					{/each}
				</select>
			</div>
		</div>
	{:else if field.type === 'int' || field.type === 'float'}
		<div class="w-full min-w-0">
			<div
				class="flex min-w-0 flex-col justify-between gap-1 @[240px]:flex-row @[240px]:items-center @[240px]:gap-2"
			>
				<div class="flex min-w-0 flex-1 items-center gap-1">
					{@render fieldLabel(`param-${field.path}`)}
					{@render readmeLinkButton()}
					{#if isModified}
						{@render resetIconButton(resetActionLabel, handleResetField)}
					{/if}
				</div>
				<div class="flex shrink-0 items-center gap-1 self-end @[240px]:self-auto">
					{#if field.nullable && numValue !== null}
						<button
							type="button"
							class="btn h-(--param-control-height) min-h-0 w-5 btn-ghost px-0 text-xs opacity-60 btn-xs hover:opacity-100"
							title={inSpec ? 'Clear value' : 'Reset to Auto'}
							aria-label={inSpec ? `Clear ${field.label}` : `Reset ${field.label} to Auto`}
							onclick={handleClearNullable}
						>
							×
						</button>
					{/if}
					<div class="join w-28 items-center">
						<button
							type="button"
							class="btn join-item h-(--param-control-height) min-h-0 w-6 shrink-0 border border-(--field-border-color) btn-ghost px-0 font-mono text-xs leading-none btn-xs"
							aria-label="Decrease {field.label}"
							onclick={() => handleStep(-1)}
						>
							−
						</button>
						<input
							id="param-{field.path}"
							aria-describedby={describedBy}
							type="number"
							value={numValue === null ? '' : String(numValue)}
							placeholder={field.nullable ? nullLabel : inSpec ? 'Required' : ''}
							step={stepVal}
							min={field.min}
							max={field.max}
							class="input-bordered no-spinner input join-item h-(--param-control-height) min-w-0 flex-1 px-1.5 text-center font-mono text-xs input-xs"
							oninput={(e) => handleNumberInput((e.currentTarget as HTMLInputElement).value)}
							onblur={(e) => commitNormalizedNumber(e.currentTarget as HTMLInputElement, 'immediate')}
							onkeydown={(e) => {
								if (e.key === 'Enter') {
									e.preventDefault();
									const el = e.currentTarget as HTMLInputElement;
									commitNormalizedNumber(el, 'immediate', true);
									el.blur();
								}
							}}
						/>
						<button
							type="button"
							class="btn join-item h-(--param-control-height) min-h-0 w-6 shrink-0 border border-(--field-border-color) btn-ghost px-0 font-mono text-xs leading-none btn-xs"
							aria-label="Increase {field.label}"
							onclick={() => handleStep(1)}
						>
							+
						</button>
					</div>
				</div>
			</div>
			{#if hasRange}
				<input
					type="range"
					aria-label={field.label}
					min={controlBounds.min}
					max={controlBounds.max}
					step={stepVal}
					value={rangeValue}
					class="param-range range mt-1 w-full range-primary range-xs"
					class:opacity-40={field.nullable && numValue === null}
					onpointerdown={handleRangePointerDown}
					onkeydown={handleRangeKeyDown}
					oninput={(e) => handleRangeInput((e.currentTarget as HTMLInputElement).value)}
					onchange={(e) => handleRangeChange((e.currentTarget as HTMLInputElement).value)}
					onpointerup={(e) => handleRangePointerUp((e.currentTarget as HTMLInputElement).value)}
					onpointercancel={(e) => handleRangeCancel((e.currentTarget as HTMLInputElement).value)}
					onblur={(e) => handleRangeCancel((e.currentTarget as HTMLInputElement).value)}
				/>
			{/if}
			{@render dynamicNotices()}
		</div>
	{:else}
		<div class="w-full min-w-0">
			<div class="mb-1 flex min-w-0 items-center gap-1">
				{@render fieldLabel(`param-${field.path}`)}
				{@render readmeLinkButton()}
				{#if isModified}
					{@render resetIconButton(resetActionLabel, handleResetField)}
				{/if}
			</div>
			<input
				id="param-{field.path}"
				aria-describedby={describedBy}
				type="text"
				value={currentValue === null || currentValue === undefined
					? ''
					: typeof currentValue === 'object'
						? JSON.stringify(currentValue)
						: String(currentValue)}
				placeholder={field.nullable ? nullLabel : inSpec ? 'Required' : ''}
				class="input-bordered input w-full input-xs"
				oninput={(e) => {
					const v = (e.currentTarget as HTMLInputElement).value;
					onUpdate(field.path, field.nullable && v === '' ? null : v, 'debounced');
				}}
			/>
		</div>
	{/if}
	{#if field.type !== 'int' && field.type !== 'float' && field.type !== 'list' && !isSpecLink}
		{@render dynamicNotices()}
	{/if}
{/if}
