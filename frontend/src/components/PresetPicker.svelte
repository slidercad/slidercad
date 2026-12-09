<script lang="ts">
	import { tick } from 'svelte';
	import type { Preset } from '../lib/types';
	import { formatVerificationTooltip, getPresetVerification, getVerificationMeta } from '../lib/verification';
	import VerificationIcon from './VerificationIcon.svelte';

	interface Props {
		presets: Preset[];
		selectedKey: string;
		defaultKey: string;
		modified?: boolean;
		/** Accessible name; must say which preset this picks when several are on screen. */
		label?: string;
		/** Trigger text when ``selectedKey`` matches no preset. */
		fallbackText?: string;
		/** Omit the "Base" source badge (used for inline linked spec pickers). */
		hideBaseBadge?: boolean;
		/** Omit the "Default" badge on the closed trigger button so narrow inline labels stay readable. */
		compactTrigger?: boolean;
		onSelect: (key: string) => void;
	}

	let {
		presets,
		selectedKey,
		defaultKey,
		modified = false,
		label = 'Preset',
		fallbackText = 'Default',
		hideBaseBadge = false,
		compactTrigger = false,
		onSelect,
	}: Props = $props();

	const uid = $props.id();
	const LISTBOX_ID = `${uid}-listbox`;
	const LABEL_ID = `${uid}-label`;
	const VALUE_ID = `${uid}-value`;

	let open = $state(false);
	let highlightedIndex = $state(0);
	let triggerEl: HTMLButtonElement | undefined = $state();
	let menuEl: HTMLDivElement | undefined = $state();

	let menuLeft = $state(0);
	let menuWidth = $state(220);
	let menuTop = $state<number | null>(null);
	let menuBottom = $state<number | null>(null);
	let menuMaxHeight = $state(256);

	const selectedPreset = $derived(presets.find((p) => p.key === selectedKey) ?? null);
	const showTriggerBase = $derived(!hideBaseBadge && selectedPreset?.source === 'default');
	const showTriggerUser = $derived(selectedPreset?.source === 'user');
	const showTriggerDefault = $derived(!compactTrigger && selectedPreset !== null && isStartupDefault(selectedPreset));
	const hasAnyVerificationStatus = $derived(presets.some((p) => getPresetVerification(p).status !== 'unverified'));

	const activeOptionId = $derived.by(() => {
		if (!open || presets.length === 0) return undefined;
		const preset = presets[highlightedIndex];
		return preset ? optionId(preset.key) : undefined;
	});

	function isStartupDefault(preset: Preset): boolean {
		return defaultKey !== '' ? preset.key === defaultKey : preset.key === 'default';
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
		const preset = presets[highlightedIndex];
		if (!preset) return;
		const el = document.getElementById(optionId(preset.key));
		el?.scrollIntoView({ block: 'nearest' });
	}

	async function openMenu() {
		if (presets.length === 0) return;
		computePosition();
		const idx = presets.findIndex((p) => p.key === selectedKey);
		highlightedIndex = idx >= 0 ? idx : 0;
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

	function selectByIndex(index: number) {
		const preset = presets[index];
		if (!preset) return;
		onSelect(preset.key);
		closeMenu(true);
	}

	function moveHighlight(nextIndex: number) {
		if (presets.length === 0) return;
		const count = presets.length;
		highlightedIndex = ((nextIndex % count) + count) % count;
		scrollHighlightedIntoView();
	}

	function handleTriggerKeydown(e: KeyboardEvent) {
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
				moveHighlight(highlightedIndex + 1);
				break;
			case 'ArrowUp':
				e.preventDefault();
				moveHighlight(highlightedIndex - 1);
				break;
			case 'Home':
				e.preventDefault();
				if (presets.length > 0) {
					highlightedIndex = 0;
					scrollHighlightedIntoView();
				}
				break;
			case 'End':
				e.preventDefault();
				if (presets.length > 0) {
					highlightedIndex = presets.length - 1;
					scrollHighlightedIntoView();
				}
				break;
			case 'Enter':
			case ' ':
				e.preventDefault();
				selectByIndex(highlightedIndex);
				break;
			case 'Escape':
				e.preventDefault();
				e.stopPropagation();
				closeMenu(true);
				break;
			case 'Tab':
				// Return focus to trigger before closing so Tab naturally steps to adjacent controls
				open = false;
				triggerEl?.focus({ preventScroll: true });
				break;
		}
	}

	$effect(() => {
		if (!open) return;

		if (presets.length === 0) {
			open = false;
			return;
		}
		if (highlightedIndex >= presets.length) {
			highlightedIndex = Math.max(0, presets.length - 1);
		}

		const onPointerDown = (e: PointerEvent) => {
			const target = e.target as Node | null;
			if (!target) return;
			if (triggerEl?.contains(target) || menuEl?.contains(target)) return;
			closeMenu(false);
		};

		const onScroll = (e: Event) => {
			if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) return;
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
		title={selectedPreset
			? `${selectedPreset.description || selectedPreset.label}${modified ? ' (modified)' : ''}`
			: label}
		disabled={presets.length === 0}
		class="flex h-7 w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-field border bg-base-100 px-2 text-left text-xs focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary disabled:cursor-not-allowed disabled:opacity-50 {open
			? 'border-primary/60'
			: 'border-base-content/20 hover:border-base-content/35'}"
		onclick={toggleMenu}
		onkeydown={handleTriggerKeydown}
	>
		<span id={VALUE_ID} class="flex min-w-0 flex-1 items-center gap-1 truncate">
			<span class="truncate">{selectedPreset?.label ?? fallbackText}</span>
			{#if modified}
				<span
					class="inline-block h-1.5 w-1.5 shrink-0 rounded-full bg-warning"
					title="Parameters modified from saved preset"
					aria-hidden="true"
				></span>
				<span class="sr-only">(modified)</span>
			{/if}
		</span>

		{#if showTriggerBase || showTriggerUser || showTriggerDefault}
			<span class="hidden shrink-0 items-center gap-1 @[150px]:inline-flex">
				{#if showTriggerBase}
					<span
						class="badge h-4 badge-soft px-1 badge-xs text-[10px] badge-secondary"
						title="Base defaults defined in the Python source file"
					>
						Base
					</span>
				{:else if showTriggerUser}
					<span class="badge h-4 badge-soft px-1 badge-xs text-[10px]">User</span>
				{/if}
				{#if showTriggerDefault}
					<span class="badge h-4 badge-soft px-1 badge-xs text-[10px] badge-primary">Default</span>
				{/if}
			</span>
		{/if}

		<svg
			xmlns="http://www.w3.org/2000/svg"
			class="h-3 w-3 shrink-0 text-base-content/70"
			class:rotate-180={open}
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="2.25"
			stroke-linecap="round"
			stroke-linejoin="round"
			aria-hidden="true"
		>
			<path d="m6 9 6 6 6-6" />
		</svg>
	</button>
</div>

{#if open}
	<!-- Zero-transition fixed listbox portaled to body to avoid overflow clipping & WebKitGTK WebGL lag -->
	<div
		use:portal
		bind:this={menuEl}
		id={LISTBOX_ID}
		role="listbox"
		tabindex="-1"
		aria-labelledby={LABEL_ID}
		aria-activedescendant={activeOptionId}
		class="fixed z-40 [scrollbar-gutter:stable] space-y-0.5 overflow-y-auto rounded-box border border-base-300 bg-base-100 p-1 shadow-md focus:outline-none"
		style="left: {menuLeft}px; width: {menuWidth}px; max-height: {menuMaxHeight}px; {menuTop !== null
			? `top: ${menuTop}px;`
			: `bottom: ${menuBottom}px;`}"
		onkeydown={handleListboxKeydown}
	>
		{#each presets as preset, index (preset.key)}
			{@const isSelected = preset.key === selectedKey}
			{@const isDefault = isStartupDefault(preset)}
			{@const isHighlighted = index === highlightedIndex}
			{@const ver = getPresetVerification(preset)}
			{@const verMeta = getVerificationMeta(ver.status)}
			{@const showOptionBase = !hideBaseBadge && preset.source === 'default'}
			{@const showOptionUser = preset.source === 'user'}
			<!-- svelte-ignore a11y_click_events_have_key_events -->
			<div
				id={optionId(preset.key)}
				role="option"
				tabindex="-1"
				aria-selected={isSelected}
				title={preset.description || undefined}
				class="flex cursor-pointer items-start gap-2 rounded-field py-1.5 pr-3 pl-2 transition-colors select-none"
				class:menu-list__option--active={isSelected}
				class:menu-list__option--highlighted={isHighlighted}
				onpointermove={() => {
					if (highlightedIndex !== index) highlightedIndex = index;
				}}
				onmousedown={(e) => e.preventDefault()}
				onclick={() => selectByIndex(index)}
			>
				<div class="flex h-4 w-3.5 shrink-0 items-center justify-center">
					{#if isSelected}
						<svg
							xmlns="http://www.w3.org/2000/svg"
							class="h-3.5 w-3.5 text-primary"
							viewBox="0 0 24 24"
							fill="none"
							stroke="currentColor"
							stroke-width="2.5"
							stroke-linecap="round"
							stroke-linejoin="round"
							aria-hidden="true"
						>
							<path d="M20 6 9 17l-5-5" />
						</svg>
					{/if}
				</div>

				<div class="min-w-0 flex-1">
					<div class="truncate text-xs leading-4 {isSelected ? 'font-semibold' : 'font-medium'}">
						{preset.label}
					</div>
					{#if preset.description}
						<p class="mt-0.5 truncate text-[10px] leading-tight opacity-55">
							{preset.description}
						</p>
					{/if}
				</div>

				{#if showOptionBase || showOptionUser || isDefault || hasAnyVerificationStatus}
					<div class="flex h-4 shrink-0 items-center gap-1.5">
						{#if showOptionBase}
							<span
								class="badge h-4 shrink-0 badge-soft px-1 badge-xs text-[10px] badge-secondary"
								title="Base defaults defined in the Python source file"
							>
								Base
							</span>
						{:else if showOptionUser}
							<span class="badge h-4 shrink-0 badge-soft px-1 badge-xs text-[10px]"> User </span>
						{/if}
						{#if isDefault}
							<span class="badge h-4 shrink-0 badge-soft px-1 badge-xs text-[10px] badge-primary">
								Default
							</span>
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
		{/each}
	</div>
{/if}
