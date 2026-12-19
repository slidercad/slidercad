<script lang="ts">
	import XIcon from './XIcon.svelte';
	import { onMount } from 'svelte';
	import * as api from '../lib/api';
	import { THEME_OPTIONS } from '../lib/themes';
	import { studio } from '../lib/studioState.svelte';
	import type { LayoutMode } from '../lib/layout';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import BrandLogo from './BrandLogo.svelte';
	import Badge from './Badge.svelte';
	import LayoutModeIcon from './LayoutModeIcon.svelte';
	import NoticeDot from './NoticeDot.svelte';
	import LucideArrowLeft from '~icons/lucide/arrow-left';
	import LucideArrowRight from '~icons/lucide/arrow-right';
	import LucideMinus from '~icons/lucide/minus';
	import LucidePalette from '~icons/lucide/palette';
	import LucideSettings from '~icons/lucide/settings';
	import MenuItem from './MenuItem.svelte';
	import IconButton from './IconButton.svelte';
	import { iconButtonClass } from '../lib/iconButton';

	const LAYOUT_OPTIONS: { mode: LayoutMode; label: string }[] = [
		{ mode: 'stacked', label: 'Single Column' },
		{ mode: 'side-by-side', label: 'Side by Side' },
		{ mode: 'right', label: 'Right Parameters' },
	];

	let isMac = $derived(studio.os === 'darwin');
	let settingsTitle = $derived(
		studio.hasPendingAppUpdate
			? `Settings (SliderCAD v${studio.appUpdate?.latest_version} available)`
			: studio.hasPendingSkillUpdate
				? 'Settings (agent skill update available)'
				: 'Settings',
	);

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
		workspaceLayout.setMode(mode);
		if (document.activeElement instanceof HTMLElement) {
			document.activeElement.blur();
		}
	}

	function selectTheme(themeId: string) {
		// The theme applies either way; Settings is where a failed save is reported.
		studio.setTheme(themeId).catch(() => {});
		if (document.activeElement instanceof HTMLElement) {
			document.activeElement.blur();
		}
	}
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<header
	class="navbar min-h-(--titlebar-height) shrink-0 gap-2 border-b border-(--pane-line-color) bg-base-200 px-3 py-1"
	class:titlebar-drag={studio.hasDesktop}
	class:titlebar-wails-drag={studio.hasDesktop && studio.os !== 'windows'}
	class:macos-traffic-lights={studio.hasDesktop && studio.os === 'darwin'}
	ondblclick={studio.hasDesktop ? handleTitlebarDblClick : undefined}
>
	<div class="flex min-w-0 flex-1 items-center gap-3">
		<BrandLogo variant="wordmark" size="compact" class="pointer-events-none" />
		<div class="flex items-center gap-1" class:titlebar-no-drag={studio.hasDesktop}>
			<IconButton
				icon={LucideArrowLeft}
				label="Back"
				title={isMac ? 'Back (⌘[)' : 'Back (Alt+Left)'}
				size="titlebar"
				disabled={!studio.canGoBack}
				onclick={() => studio.goBack()}
			/>
			<IconButton
				icon={LucideArrowRight}
				label="Forward"
				title={isMac ? 'Forward (⌘])' : 'Forward (Alt+Right)'}
				size="titlebar"
				disabled={!studio.canGoForward}
				onclick={() => studio.goForward()}
			/>
		</div>
		{#if studio.reloadedVisible}
			<Badge variant="ghost" class="pointer-events-none">Reloaded</Badge>
		{/if}
	</div>

	<div class="flex flex-none items-center gap-1" class:titlebar-no-drag={studio.hasDesktop}>
		<!-- Layout Switcher Dropdown -->
		<div class="dropdown dropdown-end">
			<div
				tabindex="0"
				role="button"
				class={iconButtonClass({ size: 'titlebar' })}
				title="Layout view"
				aria-label="Layout view"
			>
				<LayoutModeIcon mode={workspaceLayout.mode} />
			</div>
			<ul class="menu-list dropdown-content w-48">
				{#each LAYOUT_OPTIONS as { mode, label } (mode)}
					<li>
						<MenuItem {label} selected={workspaceLayout.mode === mode} onclick={() => selectLayout(mode)}>
							{#snippet leading()}
								<LayoutModeIcon {mode} class="menu-list__icon" />
							{/snippet}
						</MenuItem>
					</li>
				{/each}
			</ul>
		</div>

		<!-- Theme Switcher Dropdown -->
		<div class="dropdown dropdown-end">
			<div
				tabindex="0"
				role="button"
				class={iconButtonClass({ size: 'titlebar' })}
				title="Theme"
				aria-label="Theme"
			>
				<LucidePalette aria-hidden="true" />
			</div>
			<ul class="menu-list dropdown-content w-40">
				{#each THEME_OPTIONS as themeOption (themeOption.id)}
					{@const isSelected = studio.theme === themeOption.id}
					<li>
						<MenuItem
							label={themeOption.label}
							selected={isSelected}
							onclick={() => selectTheme(themeOption.id)}
						/>
					</li>
				{/each}
			</ul>
		</div>

		<!-- Settings Button -->
		<IconButton label="Settings" title={settingsTitle} size="titlebar" onclick={() => (studio.settingsOpen = true)}>
			{#if studio.hasPendingAppUpdate || studio.hasPendingSkillUpdate}
				<NoticeDot />
			{/if}
			<LucideSettings aria-hidden="true" />
		</IconButton>

		{#if studio.hasDesktop && studio.os !== 'darwin'}
			<div class="mx-1 h-4 w-px bg-base-content/15" aria-hidden="true"></div>

			<!-- Minimize Button -->
			<IconButton
				icon={LucideMinus}
				label="Minimize window"
				title="Minimize"
				size="titlebar"
				onclick={handleMinimize}
			/>

			<!-- Maximize / Restore Button -->
			<IconButton
				label={studio.windowMaximized ? 'Restore window' : 'Maximize window'}
				title={studio.windowMaximized ? 'Restore' : 'Maximize'}
				size="titlebar"
				onclick={handleToggleMaximize}
			>
				<svg
					xmlns="http://www.w3.org/2000/svg"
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
			</IconButton>

			<!-- Close Button -->
			<IconButton icon={XIcon} label="Close window" title="Close" size="titlebar" danger onclick={handleClose} />
		{/if}
	</div>
</header>
