<script lang="ts">
	import XIcon from './XIcon.svelte';
	import { onMount } from 'svelte';
	import * as api from '../lib/api';
	import { DAISY_THEMES } from '../lib/themes';
	import { studio } from '../lib/studioState.svelte';
	import type { LayoutMode } from '../lib/types';
	import BrandLogo from './BrandLogo.svelte';
	import LayoutModeIcon from './LayoutModeIcon.svelte';
	import LucideCheck from '~icons/lucide/check';
	import LucideMinus from '~icons/lucide/minus';
	import LucidePalette from '~icons/lucide/palette';
	import LucideSettings from '~icons/lucide/settings';

	interface Props {
		layoutMode: LayoutMode;
		onLayoutChange: (mode: LayoutMode) => void;
	}

	let { layoutMode, onLayoutChange }: Props = $props();

	async function syncWindowState() {
		if (!studio.hasDesktop) return;
		try {
			const res = await api.windowState();
			studio.windowMaximized = Boolean(res?.maximized);
		} catch {
			// ignore in web mode
		}
	}

	async function handleMinimize() {
		try {
			await api.windowMinimize();
		} catch {
			// ignore
		}
	}

	async function handleToggleMaximize() {
		try {
			const res = await api.windowToggleMaximize();
			studio.windowMaximized = Boolean(res?.maximized);
		} catch {
			// ignore
		}
	}

	async function handleClose() {
		try {
			await api.windowClose();
		} catch {
			// ignore
		}
	}

	function handleTitlebarDblClick(evt: MouseEvent) {
		if (!studio.hasDesktop) return;
		const target = evt.target as HTMLElement | null;
		if (target?.closest('.titlebar-no-drag')) return;
		void handleToggleMaximize();
	}

	onMount(() => {
		let timer: ReturnType<typeof setTimeout> | null = null;
		const onResize = () => {
			if (timer) clearTimeout(timer);
			timer = setTimeout(() => void syncWindowState(), 120);
		};
		window.addEventListener('resize', onResize);
		return () => {
			window.removeEventListener('resize', onResize);
			if (timer) clearTimeout(timer);
		};
	});

	$effect(() => {
		if (studio.hasDesktop) {
			void syncWindowState();
		}
	});

	function selectLayout(mode: LayoutMode) {
		onLayoutChange(mode);
		if (document.activeElement instanceof HTMLElement) {
			document.activeElement.blur();
		}
	}

	function selectTheme(themeId: string) {
		studio.setTheme(themeId);
		if (document.activeElement instanceof HTMLElement) {
			document.activeElement.blur();
		}
	}
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<header
	class="navbar min-h-10 shrink-0 gap-2 border-b border-base-300 bg-base-200 px-3 py-1"
	class:titlebar-drag={studio.hasDesktop}
	class:titlebar-wails-drag={studio.hasDesktop && studio.os !== 'windows'}
	class:macos-traffic-lights={studio.hasDesktop && studio.os === 'darwin'}
	ondblclick={studio.hasDesktop ? handleTitlebarDblClick : undefined}
>
	<div class="flex min-w-0 flex-1 items-center gap-3">
		<div class="pointer-events-none flex items-center gap-2 font-bold tracking-tight select-none">
			<BrandLogo class="h-4 w-auto shrink-0 text-primary" />
			<div class="flex flex-col justify-center gap-[3px]">
				<span class="text-[13px] leading-none font-extrabold tracking-[0.06em]">
					<span class="text-base-content">SLIDER</span><span class="text-primary">CAD</span>
				</span>
				<div class="relative h-[3px] w-full rounded-full bg-base-content/20">
					<div class="absolute inset-y-0 left-0 w-[64%] rounded-full bg-primary"></div>
					<div
						class="absolute top-1/2 left-[64%] h-[7px] w-[7px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-primary ring-[1.5px] ring-base-200"
					></div>
				</div>
			</div>
		</div>
		{#if studio.reloadedVisible}
			<span class="pointer-events-none badge badge-ghost badge-xs">Reloaded</span>
		{/if}
	</div>

	<div class="flex flex-none items-center gap-1" class:titlebar-no-drag={studio.hasDesktop}>
		<!-- Layout Switcher Dropdown -->
		<div class="dropdown dropdown-end">
			<div
				tabindex="0"
				role="button"
				class="btn btn-square h-[26px] min-h-0 w-[26px] btn-ghost p-0"
				title="Layout view"
				aria-label="Layout view"
			>
				<LayoutModeIcon mode={layoutMode} class="h-4 w-4" />
			</div>
			<ul
				class="dropdown-content z-50 w-48 space-y-0.5 rounded-box border border-base-300 bg-base-100 p-1.5 shadow-xl"
			>
				<li>
					<button
						type="button"
						class="menu-list__item flex w-full cursor-pointer items-center justify-between gap-2 rounded-field px-2.5 py-1.5 text-left text-xs text-base-content transition-colors focus:outline-none {layoutMode
						=== 'stacked'
							? 'menu-list__item--active font-semibold'
							: 'font-normal'}"
						aria-current={layoutMode === 'stacked' ? 'true' : undefined}
						onclick={() => selectLayout('stacked')}
					>
						<span class="flex min-w-0 items-center gap-2">
							<LayoutModeIcon mode="stacked" class="h-3.5 w-3.5 shrink-0" />
							<span>Single Column</span>
						</span>
						{#if layoutMode === 'stacked'}
							<LucideCheck class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
						{/if}
					</button>
				</li>
				<li>
					<button
						type="button"
						class="menu-list__item flex w-full cursor-pointer items-center justify-between gap-2 rounded-field px-2.5 py-1.5 text-left text-xs text-base-content transition-colors focus:outline-none {layoutMode
						=== 'side-by-side'
							? 'menu-list__item--active font-semibold'
							: 'font-normal'}"
						aria-current={layoutMode === 'side-by-side' ? 'true' : undefined}
						onclick={() => selectLayout('side-by-side')}
					>
						<span class="flex min-w-0 items-center gap-2">
							<LayoutModeIcon mode="side-by-side" class="h-3.5 w-3.5 shrink-0" />
							<span>Side by Side</span>
						</span>
						{#if layoutMode === 'side-by-side'}
							<LucideCheck class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
						{/if}
					</button>
				</li>
				<li>
					<button
						type="button"
						class="menu-list__item flex w-full cursor-pointer items-center justify-between gap-2 rounded-field px-2.5 py-1.5 text-left text-xs text-base-content transition-colors focus:outline-none {layoutMode
						=== 'right'
							? 'menu-list__item--active font-semibold'
							: 'font-normal'}"
						aria-current={layoutMode === 'right' ? 'true' : undefined}
						onclick={() => selectLayout('right')}
					>
						<span class="flex min-w-0 items-center gap-2">
							<LayoutModeIcon mode="right" class="h-3.5 w-3.5 shrink-0" />
							<span>Right Parameters</span>
						</span>
						{#if layoutMode === 'right'}
							<LucideCheck class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
						{/if}
					</button>
				</li>
			</ul>
		</div>

		<!-- Theme Switcher Dropdown -->
		<div class="dropdown dropdown-end">
			<div
				tabindex="0"
				role="button"
				class="btn btn-square h-[26px] min-h-0 w-[26px] btn-ghost p-0"
				title="Theme"
				aria-label="Theme"
			>
				<LucidePalette class="h-4 w-4" aria-hidden="true" />
			</div>
			<ul
				class="dropdown-content z-50 w-40 space-y-0.5 rounded-box border border-base-300 bg-base-100 p-1.5 shadow-xl"
			>
				{#each DAISY_THEMES as themeOption (themeOption.id)}
					{@const isSelected = studio.theme === themeOption.id}
					<li>
						<button
							type="button"
							class="menu-list__item flex w-full cursor-pointer items-center justify-between gap-2 rounded-field px-2.5 py-1.5 text-left text-xs text-base-content transition-colors focus:outline-none {isSelected
								? 'menu-list__item--active font-semibold'
								: 'font-normal'}"
							aria-current={isSelected ? 'true' : undefined}
							onclick={() => selectTheme(themeOption.id)}
						>
							<span>{themeOption.label}</span>
							{#if isSelected}
								<LucideCheck class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
							{/if}
						</button>
					</li>
				{/each}
			</ul>
		</div>

		<!-- Settings Button -->
		<button
			type="button"
			class="btn relative btn-square h-[26px] min-h-0 w-[26px] btn-ghost p-0"
			title={studio.hasPendingSkillUpdate ? 'Settings (agent skill update available)' : 'Settings'}
			aria-label="Settings"
			onclick={() => (studio.settingsOpen = true)}
		>
			{#if studio.hasPendingSkillUpdate}
				<span
					class="absolute -top-0.5 -right-0.5 badge h-1.5 w-1.5 border-0 p-0 badge-xs badge-warning"
					aria-hidden="true"
				></span>
			{/if}
			<LucideSettings class="h-4 w-4" aria-hidden="true" />
		</button>

		{#if studio.hasDesktop && studio.os !== 'darwin'}
			<div class="mx-1 h-4 w-px bg-base-content/15" aria-hidden="true"></div>

			<!-- Minimize Button -->
			<button
				type="button"
				class="btn btn-square h-[26px] min-h-0 w-[26px] btn-ghost p-0"
				title="Minimize"
				aria-label="Minimize window"
				onclick={handleMinimize}
			>
				<LucideMinus class="h-3.5 w-3.5" aria-hidden="true" />
			</button>

			<!-- Maximize / Restore Button -->
			<button
				type="button"
				class="btn btn-square h-[26px] min-h-0 w-[26px] btn-ghost p-0"
				title={studio.windowMaximized ? 'Restore' : 'Maximize'}
				aria-label={studio.windowMaximized ? 'Restore window' : 'Maximize window'}
				onclick={handleToggleMaximize}
			>
				<svg
					xmlns="http://www.w3.org/2000/svg"
					class="h-3.5 w-3.5"
					fill="none"
					viewBox="0 0 24 24"
					stroke="currentColor"
					stroke-width="2"
					stroke-linecap="round"
					stroke-linejoin="round"
					aria-hidden="true"
				>
					{#if studio.windowMaximized}
						<rect x="4" y="8" width="12" height="12" rx="1.5" />
						<path
							d="M8 8V5.5A1.5 1.5 0 0 1 9.5 4H18.5A1.5 1.5 0 0 1 20 5.5V14.5A1.5 1.5 0 0 1 18.5 16H16"
						/>
					{:else}
						<rect x="4" y="4" width="16" height="16" rx="1.5" />
					{/if}
				</svg>
			</button>

			<!-- Close Button -->
			<button
				type="button"
				class="btn btn-square h-[26px] min-h-0 w-[26px] btn-ghost p-0 hover:bg-error/85 hover:text-error-content"
				title="Close"
				aria-label="Close window"
				onclick={handleClose}
			>
				<XIcon class="h-4 w-4" />
			</button>
		{/if}
	</div>
</header>
