<script lang="ts">
	import { describedByIds } from '../lib/describedBy';
	import {
		activePickerKey,
		AUTO_PRESET_KEY,
		autoPresetWarnings,
		dynamicErrorNotices,
		effectiveCallout,
		isAutoSpec,
		pickerPresets,
		selectedPresetMismatch,
		unavailablePresets,
	} from '../lib/dynamic';
	import {
		componentPresetValues,
		getParamByPath,
		isPlainObject,
		isSpecField,
		paramsEqual,
		setParamByPath,
	} from '../lib/params';
	import { fieldValue, groupFieldValues, listGroupValues } from '../lib/paramValues';
	import type { ParamsRecord } from '../lib/types';
	import { componentPresetLinks, removeLinksUnderPrefix } from '../lib/variables';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideComponent from '~icons/lucide/component';
	import LucideTable2 from '~icons/lucide/table-2';
	import InfoTooltip from './InfoTooltip.svelte';
	import ParamCallout from './ParamCallout.svelte';
	import ParamField, { type ParamFieldProps } from './ParamField.svelte';
	import ParamGroup from './ParamGroup.svelte';
	import ParamLabel from './ParamLabel.svelte';
	import ParamReadmeLink from './ParamReadmeLink.svelte';
	import PresetPicker from './PresetPicker.svelte';
	import ResetButton from './ResetButton.svelte';

	/**
	 * A group of parameters. It may be switched on and off, and it may be linked to a component or a spec,
	 * whose presets fill it in. A spec's values are its own to change, so a link to one is only a picker.
	 */
	interface Props extends ParamFieldProps {
		/** Whether the model's conditions show it. Hidden, it still remembers what was open in it. */
		shown: boolean;
	}

	let { shown, ...props }: Props = $props();
	let {
		field,
		section = false,
		inSpec = false,
		rootParams,
		presetDefaults,
		components = {},
		externalComponentLibraries = {},
		selectedComponentPresets = {},
		presetComponentPresets = {},
		presetLinks = {},
		dynamicState = {},
		onToggleNullableGroup,
		onSelectComponentPreset,
		onResetComponentGroup,
		onOpenComponent,
		readmeLinks = {},
		onOpenReadme,
		onUpdate,
		matches = null,
	} = $derived(props);

	let value = $derived(fieldValue(field, rootParams));
	let presetDefault = $derived(fieldValue(field, presetDefaults));
	let groupValues = $derived(groupFieldValues(field, rootParams));
	let fieldDynamic = $derived(dynamicState[field.path]);
	let callout = $derived(effectiveCallout(field, fieldDynamic));
	let calloutId = $derived(callout ? `param-${field.path}-callout` : undefined);

	// The switch: an `enabled` field of the group's own, or whether an optional group has values at all.
	let enabledField = $derived(
		field.nullable
			? null
			: (field.children?.find((c) => c.name === 'enabled' && c.type === 'bool' && !c.nullable) ?? null),
	);
	// An Auto spec is null by default and picks its preset from the model: a picker, never an ON/OFF toggle.
	let isAuto = $derived(isAutoSpec(field));
	let hasSwitch = $derived(!isAuto && (enabledField !== null || Boolean(field.nullable)));
	let isOn = $derived(isAuto || isOnIn(rootParams));
	let isOnByDefault = $derived(isOnIn(presetDefaults));

	function isOnIn(params: ParamsRecord): boolean {
		if (enabledField) return Boolean(getParamByPath(params, enabledField.path));
		return !field.nullable || (fieldValue(field, params) ?? null) !== null;
	}

	function switchTo(on: boolean) {
		if (enabledField) onUpdate(enabledField.path, on, 'immediate');
		else if (field.nullable) onToggleNullableGroup?.(field.path, field, on);
	}

	// The component or spec it is linked to
	let componentId = $derived(field.component_id ?? '');
	let isSpecLink = $derived(isSpecField(field));
	let externalLibrary = $derived(componentId ? (externalComponentLibraries[componentId] ?? '') : '');
	let openComponentLabel = $derived(
		`Open ${field.component_name || field.label} ${isSpecLink ? 'spec' : 'component'}${externalLibrary ? ` (from ${externalLibrary})` : ''}`,
	);

	// Its presets
	let bundle = $derived((componentId && components[componentId]) || null);
	let presetKey = $derived(
		componentId ? activePickerKey(field, value, selectedComponentPresets[field.path] || 'base') : '',
	);
	let savedPresetKey = $derived(
		componentId
			? presetComponentPresets[field.path] || (isAuto && presetDefault == null ? AUTO_PRESET_KEY : 'base')
			: '',
	);
	let presetOptions = $derived(bundle ? pickerPresets(field, fieldDynamic, bundle.presets) : []);
	let preset = $derived(presetOptions.find((p) => p.key === presetKey) ?? null);
	let isPresetMissing = $derived(
		bundle !== null && presetKey !== 'base' && presetKey !== AUTO_PRESET_KEY && preset === null,
	);
	let presetChanged = $derived(Boolean(componentId) && isOn && presetKey !== savedPresetKey);
	let autoWarnings = $derived(bundle ? autoPresetWarnings(field, fieldDynamic, bundle.presets, presetKey) : []);
	let presetMismatch = $derived(selectedPresetMismatch(fieldDynamic, presetKey, preset?.label ?? presetKey));

	/** What the picked preset gives, which the values are compared with and reset to. */
	let presetBaseline = $derived(componentId ? componentPresetValues(field, presetKey, components) : null);
	let groupLinks = $derived(componentPresetLinks(field, presetKey, components));
	let presetOverridden = $derived.by(() => {
		if (!isOn || !isPlainObject(value) || presetBaseline === null) return false;
		if (
			Object.keys({ ...props.paramLinks, ...groupLinks }).some(
				(path) => path.startsWith(field.path + '.') && props.paramLinks?.[path] !== groupLinks[path],
			)
		)
			return true;
		return (field.children ?? []).some((c) => !c.hidden && !paramsEqual(value[c.name], presetBaseline[c.name]));
	});
	let childPresetDefaults = $derived(
		presetBaseline ? setParamByPath(presetDefaults, field.path, presetBaseline) : presetDefaults,
	);
	let childPresetLinks = $derived(
		presetBaseline !== null ? { ...removeLinksUnderPrefix(presetLinks, field.path), ...groupLinks } : presetLinks,
	);

	/** Auto is the group's null, as turning an optional spec off; a preset is that spec's values. */
	function choosePreset(key: string) {
		if (key !== AUTO_PRESET_KEY) onSelectComponentPreset?.(field.path, key);
		else if (value !== null && value !== undefined) onToggleNullableGroup?.(field.path, field, false);
	}

	let bodyFields = $derived((field.children ?? []).filter((c) => !c.hidden && c !== enabledField));
	/** The values of a linked component that shows none of its fields. */
	let hiddenValues = $derived(
		!componentId || bodyFields.length > 0 || isAuto
			? []
			: listGroupValues(field, groupValues, {
					rootParams,
					dynamicState,
					unset: inSpec || isSpecLink ? 'Not set' : 'Auto',
					unsetGroup: isSpecLink ? 'Not set' : 'Off',
				}),
	);
	let peeksAtHidden = $derived(hiddenValues.length > 0 && !hasSwitch);
	let peekOpen = $state(false);

	let isCollapsible = $derived(bodyFields.length > 0 || (hasSwitch && bundle !== null));
	let open = $state(true);
	// Switching the group on opens it, and switching it off closes it.
	$effect(() => {
		if (hasSwitch) open = isOn;
	});
</script>

{#snippet links()}
	<ParamReadmeLink link={readmeLinks[field.path]} label={field.label} onOpen={onOpenReadme} />
	{#if componentId && onOpenComponent}
		<InfoTooltip
			class="gap-1 px-1 py-0.5 text-3xs font-medium transition-colors {isSpecLink
				? 'text-accent-text hover:bg-accent/10'
				: 'text-secondary-text hover:bg-secondary/10'}"
			actionLabel={openComponentLabel}
			onAction={() => onOpenComponent(componentId)}
			content={linkTooltip}
		>
			{#if isSpecLink}
				<LucideTable2 class="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
			{:else}
				<LucideComponent class="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
			{/if}
			<span class="max-w-28 truncate">{externalLibrary || (isSpecLink ? 'Spec' : 'Component')}</span>
		</InfoTooltip>
	{/if}
{/snippet}

{#snippet linkTooltip()}
	<p>{openComponentLabel}</p>
	{#if isSpecLink && isOn}
		{@render hiddenValueList()}
	{/if}
{/snippet}

{#snippet hiddenValueList()}
	<dl class="mt-1.5 space-y-1 text-2xs">
		{#each hiddenValues as entry (entry.path)}
			<div class="flex min-w-0 items-baseline justify-between gap-2">
				<dt class="truncate opacity-65">{entry.label}</dt>
				<dd class="shrink-0 font-mono opacity-90">{entry.value}</dd>
			</div>
		{/each}
	</dl>
{/snippet}

{#snippet presetPicker()}
	<PresetPicker
		presets={presetOptions}
		selectedKey={presetKey}
		preferredKey={field.component_preset ?? 'base'}
		modified={presetOverridden}
		label="{field.label} preset"
		fallbackText={isPresetMissing ? `${presetKey} (missing)` : 'Base'}
		hideBaseBadge={isSpecLink}
		compactTrigger={isSpecLink}
		unavailable={unavailablePresets(fieldDynamic, presetKey)}
		onSelect={choosePreset}
	/>
{/snippet}

{#snippet presetReset()}
	{#if presetOverridden}
		<ResetButton
			label="Reset {field.label} overrides to {preset?.label ?? 'Base'}"
			onclick={() => onResetComponentGroup?.(field.path)}
		/>
	{:else if presetChanged}
		<ResetButton
			label="Reset {field.label} preset to {presetOptions.find((p) => p.key === savedPresetKey)?.label
				?? savedPresetKey}"
			onclick={() => choosePreset(savedPresetKey)}
		/>
	{/if}
{/snippet}

{#snippet presetWarnings()}
	{#if isPresetMissing}
		<div class="hint hint--warning flex items-center gap-1">
			<span>Preset "{presetKey}" not found — using defaults.</span>
		</div>
	{/if}
	{#each autoWarnings as message (message)}
		<div class="hint hint--warning break-words">{message}</div>
	{/each}
	{#if presetMismatch}
		<div class="hint hint--warning break-words">{presetMismatch}</div>
	{/if}
	{#if bundle?.presets_error}
		<div class="hint hint--warning break-words">
			{bundle.presets_error}
		</div>
	{/if}
{/snippet}

{#snippet groupSwitch()}
	{#if isOn !== isOnByDefault}
		<ResetButton
			label="Reset Enable {field.label} to {isOnByDefault ? 'On' : 'Off'}"
			onclick={(e) => {
				e.preventDefault();
				e.stopPropagation();
				switchTo(isOnByDefault);
			}}
		/>
	{/if}
	<input
		type="checkbox"
		class="toggle toggle-primary toggle-xs"
		aria-label="Enable {field.label}"
		checked={isOn}
		onchange={(e) => switchTo(e.currentTarget.checked)}
	/>
{/snippet}

{#snippet calloutNote()}
	{#if callout}
		<ParamCallout {callout} id={calloutId} />
	{/if}
{/snippet}

<!-- What the model said about the group: a function of its that failed. -->
{#snippet errorNotices()}
	{#each dynamicErrorNotices(fieldDynamic) as message (message)}
		<div class="hint hint--warning break-words">{message}</div>
	{/each}
{/snippet}

{#snippet specPicker()}
	{@const descriptionId = `param-${field.path}-description`}
	<div
		class="w-full min-w-0 space-y-1"
		role="group"
		aria-label={field.label}
		aria-describedby={describedByIds(field.description && descriptionId, calloutId)}
	>
		<div class="flex min-w-0 items-center gap-1">
			<ParamLabel label={field.label} unit={field.unit} description={field.description} {descriptionId} />
			{@render links()}
			{#if bundle && isOn}
				{@render presetReset()}
			{/if}
			{#if hasSwitch}
				<span class="ml-auto flex shrink-0 items-center gap-1.5">{@render groupSwitch()}</span>
			{/if}
		</div>
		{#if bundle && isOn}
			{@render presetPicker()}
		{/if}
		{@render calloutNote()}
		{#if bundle && isOn}
			{@render presetWarnings()}
		{/if}
		{@render errorNotices()}
	</div>
{/snippet}

{#snippet body()}
	{@render calloutNote()}
	{#if bundle}
		<div class="space-y-1.5 {bodyFields.length > 0 ? 'border-b border-base-300/60 pb-2' : ''}">
			<div class="flex min-w-0 items-center gap-1.5">
				<span class="hint shrink-0 font-medium" aria-hidden="true"> Preset </span>
				<div class="min-w-0 flex-1">{@render presetPicker()}</div>
				{@render presetReset()}
			</div>
			{@render presetWarnings()}
		</div>
	{/if}
	<!-- A linked component with every parameter hidden still lists the values it uses. -->
	{#if peeksAtHidden}
		<div>
			<button
				type="button"
				class="hint inline-flex cursor-pointer items-center gap-1 transition-opacity hover:opacity-100"
				aria-expanded={peekOpen}
				onclick={() => (peekOpen = !peekOpen)}
			>
				<LucideChevronDown
					class="h-3 w-3 shrink-0 transition-transform duration-150 motion-reduce:transition-none {peekOpen
						? 'rotate-0'
						: '-rotate-90'}"
					aria-hidden="true"
				/>
				<span>Values ({hiddenValues.length})</span>
			</button>
			{#if peekOpen}
				{@render hiddenValueList()}
			{/if}
		</div>
	{/if}
	{#each bodyFields as child (child.path)}
		<ParamField
			{...props}
			field={child}
			section={false}
			groupParams={groupValues}
			presetDefaults={childPresetDefaults}
			presetLinks={childPresetLinks}
		/>
	{/each}
{/snippet}

{#if shown}
	{#if isSpecLink}
		{@render specPicker()}
	{:else}
		{#if isCollapsible || componentId || hasSwitch || callout}
			<ParamGroup
				label={field.label}
				description={field.description}
				{calloutId}
				{section}
				collapsible={isCollapsible}
				bind:open
				searching={matches !== null}
				inactive={hasSwitch && !isOn}
				{links}
				actions={hasSwitch ? groupSwitch : undefined}
				children={isCollapsible || bundle || peeksAtHidden || callout ? body : undefined}
			/>
		{/if}
		{@render errorNotices()}
	{/if}
{/if}
