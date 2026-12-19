<script lang="ts">
	import * as api from '../lib/api';
	import { copyText } from '../lib/clipboard';
	import { revealActionLabel } from '../lib/paths';
	import { readmeLinkTitle, resolveReadmeLink, type ReadmeLink } from '../lib/readmeLinks';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import LucideCopy from '~icons/lucide/copy';
	import LucideExternalLink from '~icons/lucide/external-link';
	import ContextMenu from './ContextMenu.svelte';
	import MenuItem from './MenuItem.svelte';

	/**
	 * A README.md from a library folder, rendered by the server, which has
	 * already dropped raw HTML and sorted every link (see internal/readme).
	 * Links show where they go on hover and can be copied with a right-click.
	 */
	interface Props {
		libraryId: string;
		/** The README's folder as a slash path from the library root; '' for the library's own. */
		dir: string;
		/** Opens a model that the README links to. */
		onOpenModel: (model: ModelInfo) => void;
		/** What clicking such a link does, when that is not to open the model. */
		onFollowModel?: (model: ModelInfo) => void;
		/** The heading to scroll to and mark once the README has loaded; `onScrolled` then clears it. */
		scrollTo?: string;
		/** Called each time the README has been drawn. */
		onRendered?: () => void;
		onScrolled?: () => void;
	}

	let {
		libraryId,
		dir,
		onOpenModel,
		onFollowModel = onOpenModel,
		scrollTo,
		onScrolled,
		onRendered,
	}: Props = $props();

	let html = $state('');
	let error = $state('');
	let loading = $state(true);
	let container: HTMLDivElement | undefined = $state();
	let markedHeading = $state('');
	let menu = $state<{ x: number; y: number; link: ReadmeLink } | null>(null);

	let library = $derived(studio.config.libraries.find((l) => l.id === libraryId));

	// Loads again when the README changes on disk.
	$effect(() => {
		const id = libraryId;
		const folder = dir;
		void studio.readmeRevision;
		let stale = false;
		void load(id, folder, () => stale);
		return () => {
			stale = true;
		};
	});

	async function load(id: string, folder: string, isStale: () => boolean): Promise<void> {
		try {
			const resp = await api.getReadme(id, folder);
			if (isStale()) return;
			html = resp.html;
			error = '';
		} catch (err) {
			if (isStale()) return;
			html = '';
			error = err instanceof Error ? err.message : String(err);
		}
		loading = false;
	}

	// Hovering a link shows where it goes.
	$effect(() => {
		void html;
		for (const anchor of container?.querySelectorAll<HTMLAnchorElement>('a[href]') ?? []) {
			anchor.title = readmeLinkTitle(linkOf(anchor));
		}
	});

	$effect(() => {
		if (html) onRendered?.();
	});

	$effect(() => {
		if (!scrollTo || !html) return;
		scrollToHeading(scrollTo);
		markedHeading = scrollTo;
		onScrolled?.();
	});

	// Marked here because the heading is part of the server's HTML, which may render again.
	$effect(() => {
		void html;
		const heading = markedHeading ? headingElement(markedHeading) : null;
		heading?.setAttribute('aria-current', 'true');
		return () => heading?.removeAttribute('aria-current');
	});

	function headingElement(id: string): Element | null {
		return container?.querySelector(`#${CSS.escape(id)}`) ?? null;
	}

	function scrollToHeading(id: string): void {
		headingElement(id)?.scrollIntoView({ block: 'start' });
	}

	function linkOf(anchor: HTMLAnchorElement): ReadmeLink {
		return resolveReadmeLink(anchor.getAttribute('href') ?? '', library, studio.models);
	}

	function anchorAt(target: EventTarget | null): HTMLAnchorElement | null {
		return target instanceof Element ? target.closest<HTMLAnchorElement>('a[href]') : null;
	}

	async function follow(link: ReadmeLink): Promise<void> {
		switch (link.kind) {
			case 'web':
				if (studio.hasDesktop) {
					await api.openExternalUrl(link.url).catch((err: unknown) => {
						error = err instanceof Error ? err.message : String(err);
					});
				} else {
					window.open(link.url, '_blank', 'noopener,noreferrer');
				}
				return;
			case 'heading':
				scrollToHeading(link.id);
				return;
			case 'model':
				onFollowModel(link.model);
				return;
			case 'file':
				await studio.revealPath(link.path);
				return;
		}
	}

	function handleClick(e: MouseEvent): void {
		const anchor = anchorAt(e.target);
		if (!anchor) return;
		e.preventDefault();
		void follow(linkOf(anchor));
	}

	function handleContextMenu(e: MouseEvent): void {
		const anchor = anchorAt(e.target);
		if (!anchor) return;
		const link = linkOf(anchor);
		if (link.kind === 'heading' || link.kind === 'none') return;
		e.preventDefault();
		menu = { x: e.clientX, y: e.clientY, link };
	}

	function copyLink(link: ReadmeLink): void {
		menu = null;
		void copyText(readmeLinkTitle(link));
	}

	function openLink(link: ReadmeLink): void {
		menu = null;
		if (link.kind === 'model') onOpenModel(link.model);
		else void follow(link);
	}
</script>

{#if error}
	<p class="hint hint--error">{error}</p>
{:else if loading}
	<p class="hint">Loading README…</p>
{/if}
<!-- The server rendered and sanitised this HTML; links are handled here, never followed by the page. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div bind:this={container} class="markdown" onclick={handleClick} oncontextmenu={handleContextMenu}>
	{@html html}
</div>

{#if menu}
	{@const link = menu.link}
	<ContextMenu open x={menu.x} y={menu.y} label="Link actions" onClose={() => (menu = null)}>
		{#if link.kind === 'web' || studio.hasDesktop || link.kind === 'model'}
			<MenuItem
				icon={LucideExternalLink}
				label={link.kind === 'web'
					? 'Open Link'
					: link.kind === 'model'
						? 'Open Model'
						: revealActionLabel(studio.os)}
				onclick={() => openLink(link)}
			/>
		{/if}
		<MenuItem
			icon={LucideCopy}
			label={link.kind === 'web' ? 'Copy Link' : 'Copy Path'}
			onclick={() => copyLink(link)}
		/>
	</ContextMenu>
{/if}
