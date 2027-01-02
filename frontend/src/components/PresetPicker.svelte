<script lang="ts">
	import { tick, untrack } from 'svelte';
	import type { Preset } from '../lib/types';
	import { presetChanges, partitionPresets, presetDisplayDescription } from '../lib/presetSelection';
	import { formatVerificationTooltip, getPresetVerification, getVerificationMeta } from '../lib/verification';
	import VerificationIcon from './VerificationIcon.svelte';
	import LucideCheck from '~icons/lucide/check';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideChevronRight from '~icons/lucide/chevron-right';
	import Badge from './Badge.svelte';
	import PresetSourceBadges from './PresetSourceBadges.svelte';
	import NoticeDot from './NoticeDot.svelte';

	interface Props {
		presets: Preset[];
		selectedKey: string;
		preferredKey: string;
		modified?: boolean;
		/** Accessible name; must say which preset this picks when several are on screen. */
		label?: string;
		/** Trigger text when ``selectedKey`` matches no preset. */
		fallbackText?: string;
		/** Omit the "Base" source badge (used for inline linked spec pickers). */
		hideBaseBadge?: boolean;
		/** Omit the "Preferred" badge on the closed trigger button so narrow inline labels stay readable. */
		compactTrigger?: boolean;
		/** A keyboard shortcut to mention in the tooltip. */
		shortcutHint?: string;
		/** Presets that cannot be chosen now, by key, with the reason (empty when none was given). */
		unavailable?: Record<string, string>;
		onSelect: (key: string) => void;
	}

	let {
		presets,
		selectedKey,
		preferredKey,
		modified = false,
		label = 'Preset',
		fallbackText = 'Base',
		hideBaseBadge = false,
		compactTrigger = false,
		shortcutHint = '',
		unavailable = {},
		onSelect,
	}: Props = $props();

	const uid = $props.id();
	const LISTBOX_ID = `${uid}-listbox`;
	const LABEL_ID = `${uid}-label`;
	const VALUE_ID = `${uid}-value`;
	const INCOMPATIBLE_GROUP_ID = `${uid}-incompatible-group`;
	const INCOMPATIBLE_HEADING_ID = `${uid}-incompatible-heading`;

	let open = $state(false);
	let showIncompatible = $state(false);
	let highlightedKey = $state<string | null>(null);
	let triggerEl: HTMLButtonElement | undefined = $state();
	let panelEl: HTMLDivElement | undefined = $state();
	let menuEl: HTMLDivElement | undefined = $state();
	let incompatibleToggleEl: HTMLButtonElement | undefined = $state();

	let menuLeft = $state(0);
	let menuWidth = $state(220);
	let menuTop = $state<number | null>(null);
	let menuBottom = $state<number | null>(null);
	let menuMaxHeight = $state(256);

	const selectedPreset = $derived(presets.find((p) => p.key === selectedKey) ?? null);
	const selectedVerification = $derived(getPresetVerification(selectedPreset));
	const selectedVerificationMeta = $derived(getVerificationMeta(selectedVerification.status));
	const hasSelectedNoteOnly = $derived(
		selectedVerification.status === 'unverified' && selectedVerification.note !== '',
	);
	const showTriggerVerification = $derived(
		!compactTrigger
			&& selectedPreset !== null
			&& (selectedVerification.status !== 'unverified' || hasSelectedNoteOnly),
	);
	/** Base or User sets a preset apart in the picker; a library's own presets need no badge. */
	function hasSourceBadge(preset: Preset | null): boolean {
		if (!preset) return false;
		return (
			preset.source === 'user' || presetChanges(preset).changed || (!hideBaseBadge && preset.source === 'base')
		);
	}
	const showTriggerPreferred = $derived(
		!compactTrigger && selectedPreset !== null && isPreferredPreset(selectedPreset),
	);
	const triggerTooltip = $derived.by(() => {
		const about = selectedPreset
			? `${presetDisplayDescription(selectedPreset) || selectedPreset.label}${modified ? ' (modified)' : ''}`
			: label;
		return shortcutHint ? `${about}\n${shortcutHint}` : about;
	});
	const hasAnyVerificationStatus = $derived(presets.some((p) => getPresetVerification(p).status !== 'unverified'));

	const partitioned = $derived(partitionPresets(presets, unavailable));
	const compatiblePresets = $derived(partitioned.compatible);
	const incompatiblePresets = $derived(partitioned.incompatible);
	const showFooterToggle = $derived(incompatiblePresets.length > 0 && compatiblePresets.length > 0);
	const incompatibleExpanded = $derived(
		incompatiblePresets.length > 0 && (showIncompatible || compatiblePresets.length === 0),
	);

	const highlightedIndex = $derived(
		highlightedKey !== null ? compatiblePresets.findIndex((p) => p.key === highlightedKey) : -1,
	);
	const highlightedPreset = $derived(highlightedIndex >= 0 ? compatiblePresets[highlightedIndex] : null);
	const activeOptionId = $derived(open && highlightedPreset ? optionId(highlightedPreset.key) : undefined);

	function isPreferredPreset(preset: Preset): boolean {
		return preferredKey !== '' ? preset.key === preferredKey : preset.key === 'base';
	}

	function optionId(key: string): string {
		return `${uid}-option-${key}`;
	}

	function portal(node: HTMLElement) {
		document.body.appendChild(node);
		return {
			destroy() {
				node.remove();
			},
		};
	}

	function computePosition() {
		if (!triggerEl) return;
		const rect = triggerEl.getBoundingClientRect();
		const margin = 8;
		const gap = 4;
		const maxViewportWidth = Math.max(120, window.innerWidth - margin * 2);
		const width = Math.min(Math.max(rect.width, 220), maxViewportWidth);
		const left = Math.max(margin, Math.min(rect.left, window.innerWidth - width - margin));

		const spaceBelow = window.innerHeight - rect.bottom - gap - margin;
		const spaceAbove = rect.top - gap - margin;
		const flipUp = window.innerHeight - rect.bottom < 180 && rect.top > 180;

		menuLeft = left;
		menuWidth = width;
		if (flipUp) {
			menuTop = null;
			menuBottom = window.innerHeight - rect.top + gap;
			menuMaxHeight = Math.max(80, Math.min(256, spaceAbove));
		} else {
			menuTop = rect.bottom + gap;
			menuBottom = null;
			menuMaxHeight = Math.max(80, Math.min(256, spaceBelow));
		}
	}

	function scrollHighlightedIntoView() {
		if (!highlightedPreset) return;
		const el = document.getElementById(optionId(highlightedPreset.key));
		el?.scrollIntoView({ block: 'nearest' });
	}

	async function openMenu() {
		if (presets.length === 0) return;
		computePosition();
		showIncompatible = false;
		const initial = compatiblePresets.find((p) => p.key === selectedKey) ?? compatiblePresets[0] ?? null;
		highlightedKey = initial?.key ?? null;
		open = true;
		await tick();
		menuEl?.focus({ preventScroll: true });
		scrollHighlightedIntoView();
	}

	function closeMenu(restoreFocus = false) {
		if (!open) return;
		open = false;
		if (restoreFocus) {
			triggerEl?.focus({ preventScroll: true });
		}
	}

	function toggleMenu() {
		if (open) {
			closeMenu(false);
		} else {
			void openMenu();
		}
	}

	function selectPreset(preset: Preset | null) {
		if (!preset) return;
		onSelect(preset.key);
		closeMenu(true);
	}

	function moveHighlight(direction: -1 | 1) {
		const count = compatiblePresets.length;
		if (count === 0) return;
		const nextIndex =
			highlightedIndex < 0
				? direction === 1
					? 0
					: count - 1
				: (((highlightedIndex + direction) % count) + count) % count;
		highlightedKey = compatiblePresets[nextIndex]?.key ?? null;
		scrollHighlightedIntoView();
	}

	async function toggleIncompatible() {
		showIncompatible = !showIncompatible;
		if (!showIncompatible) return;
		await tick();
		document.getElementById(INCOMPATIBLE_HEADING_ID)?.scrollIntoView({ block: 'nearest' });
		const firstIncompatible = incompatiblePresets[0];
		if (firstIncompatible) {
			document.getElementById(optionId(firstIncompatible.key))?.scrollIntoView({ block: 'nearest' });
		}
	}

	function handleTriggerKeydown(e: KeyboardEvent) {
		// Alt and an arrow steps through the model's presets, wherever the focus is.
		if (e.altKey) return;
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			if (!open) {
				void openMenu();
			}
		} else if (e.key === 'Escape' && open) {
			e.preventDefault();
			e.stopPropagation();
			closeMenu(true);
		}
	}

	function handleListboxKeydown(e: KeyboardEvent) {
		switch (e.key) {
			case 'ArrowDown':
				e.preventDefault();
				moveHighlight(1);
				break;
			case 'ArrowUp':
				e.preventDefault();
				moveHighlight(-1);
				break;
			case 'Home':
				e.preventDefault();
				if (compatiblePresets.length > 0) {
					highlightedKey = compatiblePresets[0].key;
					scrollHighlightedIntoView();
				}
				break;
			case 'End':
				e.preventDefault();
				if (compatiblePresets.length > 0) {
					highlightedKey = compatiblePresets[compatiblePresets.length - 1].key;
					scrollHighlightedIntoView();
				}
				break;
			case 'Enter':
			case ' ':
				e.preventDefault();
				selectPreset(highlightedPreset);
				break;
			case 'Escape':
				e.preventDefault();
				e.stopPropagation();
				closeMenu(true);
				break;
			case 'Tab':
				if (!e.shiftKey && showFooterToggle && incompatibleToggleEl) {
					e.preventDefault();
					incompatibleToggleEl.focus({ preventScroll: true });
					break;
				}
				// Return focus to trigger before closing so Tab naturally steps to adjacent controls
				open = false;
				triggerEl?.focus({ preventScroll: true });
				break;
		}
	}

	function handleFooterButtonKeydown(e: KeyboardEvent) {
		switch (e.key) {
			case 'Escape':
				e.preventDefault();
				e.stopPropagation();
				closeMenu(true);
				break;
			case 'Tab':
				if (e.shiftKey) {
					e.preventDefault();
					menuEl?.focus({ preventScroll: true });
				} else {
					open = false;
					triggerEl?.focus({ preventScroll: true });
				}
				break;
			case 'ArrowDown':
			case 'ArrowUp':
				e.preventDefault();
				menuEl?.focus({ preventScroll: true });
				moveHighlight(e.key === 'ArrowDown' ? 1 : -1);
				break;
		}
	}

	$effect.pre(() => {
		if (!open || showFooterToggle || presets.length === 0) return;
		const toggleEl = untrack(() => incompatibleToggleEl);
		if (toggleEl && document.activeElement === toggleEl) {
			untrack(() => menuEl)?.focus({ preventScroll: true });
		}
	});

	$effect(() => {
		if (!open) return;

		if (presets.length === 0) {
			open = false;
			return;
		}

		const onPointerDown = (e: PointerEvent) => {
			const target = e.target as Node | null;
			if (!target) return;
			if (triggerEl?.contains(target) || panelEl?.contains(target)) return;
			closeMenu(false);
		};

		const onScroll = (e: Event) => {
			if (panelEl && e.target instanceof Node && panelEl.contains(e.target)) return;
			closeMenu(false);
		};

		const onResize = () => {
			closeMenu(false);
		};

		window.addEventListener('pointerdown', onPointerDown, true);
		window.addEventListener('scroll', onScroll, true);
		window.addEventListener('resize', onResize);

		return () => {
			window.removeEventListener('pointerdown', onPointerDown, true);
			window.removeEventListener('scroll', onScroll, true);
			window.removeEventListener('resize', onResize);
		};
	});
</script>

<div class="@container w-full min-w-0">
	<span id={LABEL_ID} class="sr-only">{label}</span>
	<button
		bind:this={triggerEl}
		type="button"
		aria-haspopup="listbox"
		aria-expanded={open}
		aria-controls={LISTBOX_ID}
		aria-labelledby="{LABEL_ID} {VALUE_ID}"
		title={triggerTooltip}
		disabled={presets.length === 0}
		class="flex h-7 w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-field border bg-base-100 px-2 text-left text-xs focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid disabled:cursor-not-allowed disabled:opacity-50 {open
			? 'border-primary/60'
			: 'border-base-content/20 hover:border-base-content/35'}"
		onclick={toggleMenu}
		onkeydown={handleTriggerKeydown}
	>
		<span id={VALUE_ID} class="flex min-w-0 flex-1 items-center gap-1 truncate">
			<span class="truncate">{selectedPreset?.label ?? fallbackText}</span>
			{#if modified}
				<NoticeDot placement="inline" title="Parameters modified from saved preset" />
			{/if}
		</span>

		{#if hasSourceBadge(selectedPreset) || showTriggerPreferred}
			<span class="hidden shrink-0 items-center gap-1 @[150px]:inline-flex">
				{#if selectedPreset}
					<PresetSourceBadges preset={selectedPreset} compact hideBase={hideBaseBadge} />
				{/if}
				{#if showTriggerPreferred}
					<Badge tone="primary" size="compact">Preferred</Badge>
				{/if}
			</span>
		{/if}

		{#if showTriggerVerification}
			<span
				class="relative inline-flex shrink-0 items-center {modified ? 'opacity-55' : 'opacity-95'}"
				title={formatVerificationTooltip(selectedVerification.status, selectedVerification.note, modified)}
			>
				<VerificationIcon status={selectedVerification.status} class="h-3.5 w-3.5" />
				{#if hasSelectedNoteOnly}
					<NoticeDot tone="info" class="-top-0.5 -right-0.5 ring-1 ring-base-100" />
				{/if}
				<span class="sr-only">({selectedVerificationMeta.label})</span>
			</span>
		{/if}

		<LucideChevronDown
			class="h-3 w-3 shrink-0 text-base-content/70 {open ? 'rotate-180' : ''}"
			aria-hidden="true"
		/>
	</button>
</div>

{#snippet presetOption(preset: Preset, disabled: boolean)}
	{@const isSelected = !disabled && preset.key === selectedKey}
	{@const isPreferred = isPreferredPreset(preset)}
	{@const isHighlighted = !disabled && preset.key === highlightedPreset?.key}
	{@const ver = getPresetVerification(preset)}
	{@const verMeta = getVerificationMeta(ver.status)}
	{@const showSource = hasSourceBadge(preset)}
	{@const optionDesc = presetDisplayDescription(preset)}
	<!-- svelte-ignore a11y_click_events_have_key_events -->
	<div
		id={optionId(preset.key)}
		role="option"
		tabindex="-1"
		aria-selected={isSelected}
		aria-disabled={disabled ? 'true' : undefined}
		title={disabled ? unavailable[preset.key] || optionDesc || undefined : optionDesc || undefined}
		class="flex items-start gap-2 rounded-field py-1.5 pr-3 pl-2 transition-colors select-none {disabled
			? 'cursor-not-allowed opacity-50'
			: 'cursor-pointer'}"
		class:menu-list__option--active={isSelected}
		class:menu-list__option--highlighted={isHighlighted}
		onpointermove={() => {
			if (!disabled && highlightedKey !== preset.key) highlightedKey = preset.key;
		}}
		onmousedown={(e) => e.preventDefault()}
		onclick={() => {
			if (!disabled) selectPreset(preset);
		}}
	>
		<div class="flex h-4 w-3.5 shrink-0 items-center justify-center">
			{#if isSelected}
				<LucideCheck class="h-3.5 w-3.5 text-primary-text" aria-hidden="true" />
			{/if}
		</div>

		<div class="min-w-0 flex-1">
			<div class="truncate text-xs leading-4 {isSelected ? 'font-semibold' : 'font-medium'}">
				{preset.label}
			</div>
			{#if preset.error}
				<p class="hint hint--error truncate" title={preset.error}>Needs attention: {preset.error}</p>
			{/if}
			{#if disabled}
				<p class="hint hint--warning truncate" title={unavailable[preset.key]}>
					{unavailable[preset.key] || 'Does not fit these settings'}
				</p>
			{/if}
			{#if optionDesc && !disabled}
				<p class="mt-0.5 truncate text-3xs leading-tight opacity-55">
					{optionDesc}
				</p>
			{/if}
		</div>

		{#if showSource || isPreferred || hasAnyVerificationStatus}
			<div class="flex h-4 shrink-0 items-center gap-1.5">
				{#if showSource}
					<PresetSourceBadges {preset} compact hideBase={hideBaseBadge} />
				{/if}
				{#if isPreferred}
					<Badge tone="primary" size="compact">Preferred</Badge>
				{/if}
				{#if hasAnyVerificationStatus}
					<span class="flex h-4 w-4 shrink-0 items-center justify-center">
						{#if ver.status !== 'unverified'}
							<span
								class="inline-flex items-center"
								title={formatVerificationTooltip(ver.status, ver.note)}
							>
								<VerificationIcon status={ver.status} class="h-3.5 w-3.5" />
								<span class="sr-only">({verMeta.label})</span>
							</span>
						{/if}
					</span>
				{/if}
			</div>
		{/if}
	</div>
{/snippet}

{#if open}
	<!-- Zero-transition fixed listbox portaled to body to avoid overflow clipping & WebKitGTK WebGL lag -->
	<div
		use:portal
		bind:this={panelEl}
		class="fixed z-40 flex flex-col overflow-hidden rounded-box border border-(--dropdown-border-color) bg-base-100 shadow-(--dropdown-shadow)"
		style="left: {menuLeft}px; width: {menuWidth}px; max-height: {menuMaxHeight}px; {menuTop !== null
			? `top: ${menuTop}px;`
			: `bottom: ${menuBottom}px;`}"
	>
		<div
			bind:this={menuEl}
			id={LISTBOX_ID}
			role="listbox"
			tabindex="-1"
			aria-labelledby={LABEL_ID}
			aria-activedescendant={activeOptionId}
			class="min-h-0 flex-1 [scrollbar-gutter:stable] space-y-0.5 overflow-y-auto p-1 focus:outline-none"
			onkeydown={handleListboxKeydown}
		>
			{#each compatiblePresets as preset (preset.key)}
				{@render presetOption(preset, false)}
			{/each}
			{#if incompatibleExpanded}
				<div
					id={INCOMPATIBLE_GROUP_ID}
					role="group"
					aria-labelledby={INCOMPATIBLE_HEADING_ID}
					class="space-y-0.5"
				>
					<div
						id={INCOMPATIBLE_HEADING_ID}
						role="presentation"
						class="{compatiblePresets.length > 0
							? 'mt-1 border-t border-base-content/10 pt-1.5'
							: 'pt-0.5'} px-2 pb-0.5 text-3xs font-semibold tracking-wider text-base-content/50 uppercase select-none"
					>
						Incompatible
					</div>
					{#each incompatiblePresets as preset (preset.key)}
						{@render presetOption(preset, true)}
					{/each}
				</div>
			{/if}
		</div>

		{#if showFooterToggle}
			<div class="shrink-0 border-t border-base-content/10 p-1">
				<button
					bind:this={incompatibleToggleEl}
					type="button"
					aria-expanded={showIncompatible}
					aria-controls={incompatibleExpanded ? INCOMPATIBLE_GROUP_ID : undefined}
					class="quiet-action flex min-h-6 w-full cursor-pointer items-center gap-1.5 rounded-field px-2 py-1 text-left text-2xs font-medium hover:bg-base-200 focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid"
					onmousedown={(e) => e.preventDefault()}
					onclick={() => void toggleIncompatible()}
					onkeydown={handleFooterButtonKeydown}
				>
					<LucideChevronRight
						class="h-3 w-3 shrink-0 transition-transform {showIncompatible ? 'rotate-90' : ''}"
						aria-hidden="true"
					/>
					<span class="truncate">
						{showIncompatible ? 'Hide incompatible' : `Show ${incompatiblePresets.length} incompatible`}
					</span>
				</button>
			</div>
		{/if}
	</div>
{/if}
