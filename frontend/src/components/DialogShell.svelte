<script lang="ts">
  import { onMount, tick, type Snippet } from 'svelte';
  import {
    clampOffset,
    clampSize,
    sizeStorageKey,
    loadSize,
    saveSize,
    type Offset,
    type Size,
  } from '../lib/dialogLayout';

  interface Props {
    open?: boolean;
    title: string;
    subtitle?: string;
    subtitleMono?: string;
    busy?: boolean;
    /** Tailwind width class for the default (not yet resized) panel. */
    width?: string;
    draggable?: boolean;
    resizable?: boolean;
    /** Names the localStorage entry that remembers position and size. */
    storageKey?: string;
    /**
     * The user asked to close (close button, Escape, press outside). The parent
     * decides what that means, including refusing while `busy`.
     */
    onclose: () => void;
    oncancel?: (e: Event) => void;
    onkeydown?: (e: KeyboardEvent) => void;
    /** Fixed strip between the header and the scrolling body (tabs, steps). */
    nav?: Snippet;
    children: Snippet;
    footer?: Snippet;
  }

  let {
    open = $bindable(false),
    title,
    subtitle = '',
    subtitleMono = '',
    busy = false,
    width = 'w-[39rem]',
    draggable = false,
    resizable = false,
    storageKey = '',
    onclose,
    oncancel,
    onkeydown,
    nav,
    children,
    footer,
  }: Props = $props();

  const titleId = $props.id();

  const MIN_PANEL: Size = { w: 448, h: 320 };

  let dialogEl: HTMLDialogElement | undefined = $state();
  let panelEl: HTMLDivElement | undefined = $state();
  let headerEl: HTMLDivElement | undefined = $state();

  let offset = $state<Offset>({ x: 0, y: 0 });
  let pressedOutside = false;
  let wasOpen = false;
  let sizeLoaded = false;

  let drag: { pointerId: number; startX: number; startY: number; origin: Offset } | null = null;
  let persistTimer: ReturnType<typeof setTimeout> | undefined;

  // ResizeObserver bookkeeping: telling a user resize (which rewrites the inline
  // size) from content-driven size changes.
  let lastInlineW = '';
  let lastInlineH = '';
  let lastW = 0;
  let lastH = 0;

  let hasInteractiveLayout = $derived(draggable || resizable);
  let canPersistSize = $derived(resizable && storageKey !== '');

  function viewport() {
    return { width: window.innerWidth, height: window.innerHeight };
  }

  function dialogSize(): Size {
    const r = dialogEl?.getBoundingClientRect();
    return { w: r?.width ?? 0, h: r?.height ?? 0 };
  }

  function inlinePx(value: string): number | null {
    const n = Number.parseFloat(value);
    return value.endsWith('px') && Number.isFinite(n) ? n : null;
  }

  function persist() {
    if (!canPersistSize || !panelEl) return;
    saveSize(sizeStorageKey(storageKey), {
      w: inlinePx(panelEl.style.width),
      h: inlinePx(panelEl.style.height),
    });
  }

  function schedulePersist() {
    if (persistTimer !== undefined) clearTimeout(persistTimer);
    persistTimer = setTimeout(() => {
      persistTimer = undefined;
      persist();
    }, 200);
  }

  function setInlineSize(w: number | null, h: number | null) {
    if (!panelEl) return;
    panelEl.style.width = w === null ? '' : `${w}px`;
    panelEl.style.height = h === null ? '' : `${h}px`;
    lastInlineW = panelEl.style.width;
    lastInlineH = panelEl.style.height;
  }

  function reclamp() {
    if (!dialogEl?.open) return;
    const size = dialogSize();
    if (size.w === 0) return;
    offset = clampOffset(offset, size, viewport());
  }

  /**
   * A modal always opens centred on the window: a drag is an in-the-moment
   * adjustment, not a preference, and a position saved on another monitor only
   * ever reopens somewhere strange. The size is remembered, since how much of a
   * dialog you want to see does carry over.
   */
  async function applyLayoutOnOpen() {
    if (!hasInteractiveLayout) return;
    offset = { x: 0, y: 0 };
    if (!sizeLoaded) {
      sizeLoaded = true;
      const stored = canPersistSize ? loadSize(sizeStorageKey(storageKey)) : null;
      if (stored && stored.w !== null && stored.h !== null) {
        const fitted = clampSize({ w: stored.w, h: stored.h }, viewport(), MIN_PANEL);
        setInlineSize(fitted.w, fitted.h);
      }
    }
    await tick();
    const size = dialogSize();
    if (size.w === 0) return;
    offset = clampOffset(offset, size, viewport());
  }

  function resetLayout() {
    if (persistTimer !== undefined) {
      clearTimeout(persistTimer);
      persistTimer = undefined;
    }
    offset = { x: 0, y: 0 };
    setInlineSize(null, null);
    persist();
  }

  $effect(() => {
    const el = dialogEl;
    if (!el) return;
    if (open && !wasOpen) {
      wasOpen = true;
      if (!el.open) el.showModal();
      if (panelEl && !panelEl.contains(document.activeElement)) {
        panelEl.focus({ preventScroll: true });
      }
      void applyLayoutOnOpen();
    } else if (!open && wasOpen) {
      wasOpen = false;
      if (el.open) el.close();
    }
  });

  onMount(() => {
    if (!resizable || !panelEl) return;
    const panel = panelEl;
    const ro = new ResizeObserver(() => {
      if (!dialogEl?.open) return;
      const r = panel.getBoundingClientRect();
      const iw = panel.style.width;
      const ih = panel.style.height;
      const userResized = iw !== lastInlineW || ih !== lastInlineH;
      lastInlineW = iw;
      lastInlineH = ih;
      if (userResized && lastW > 0 && lastH > 0) {
        // The dialog is centred, so growing it moves the grip at half speed.
        // Shift it so the top-left corner stays put and the grip tracks the pointer.
        offset = clampOffset(
          { x: offset.x + (r.width - lastW) / 2, y: offset.y + (r.height - lastH) / 2 },
          { w: r.width, h: r.height },
          viewport()
        );
        schedulePersist();
      }
      lastW = r.width;
      lastH = r.height;
    });
    ro.observe(panel);
    return () => {
      ro.disconnect();
      if (persistTimer !== undefined) clearTimeout(persistTimer);
    };
  });

  function handleDialogCancel(e: Event) {
    // Never let the browser close it on its own: the parent may refuse (busy)
    // or route the request elsewhere (the wizard's "skip" semantics).
    e.preventDefault();
    if (oncancel) {
      oncancel(e);
    } else {
      onclose();
    }
  }

  function handleDialogClose() {
    if (dialogEl) dialogEl.returnValue = '';
    wasOpen = false;
    pressedOutside = false;
    if (open) {
      open = false;
      onclose();
    }
  }

  function isOutsideDialog(e: PointerEvent, el: HTMLDialogElement): boolean {
    // The transform lives on the <dialog> itself, so this rect follows a drag.
    const r = el.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  }

  function handleDialogPointerDown(e: PointerEvent) {
    if (!dialogEl || 'closedBy' in HTMLDialogElement.prototype) return;
    pressedOutside = isOutsideDialog(e, dialogEl);
  }

  function handleDialogPointerUp(e: PointerEvent) {
    if (!dialogEl || 'closedBy' in HTMLDialogElement.prototype) return;
    if (pressedOutside && isOutsideDialog(e, dialogEl)) {
      onclose();
    }
    pressedOutside = false;
  }

  function isOnButton(target: EventTarget | null): boolean {
    return target instanceof Element && target.closest('button') !== null;
  }

  function handleHeaderPointerDown(e: PointerEvent) {
    if (!draggable || e.button !== 0 || isOnButton(e.target) || !headerEl) return;
    drag = { pointerId: e.pointerId, startX: e.clientX, startY: e.clientY, origin: { ...offset } };
    headerEl.setPointerCapture(e.pointerId);
  }

  function handleHeaderPointerMove(e: PointerEvent) {
    if (!drag || e.pointerId !== drag.pointerId) return;
    offset = clampOffset(
      { x: drag.origin.x + e.clientX - drag.startX, y: drag.origin.y + e.clientY - drag.startY },
      dialogSize(),
      viewport()
    );
  }

  function endDrag(e: PointerEvent) {
    if (!drag || e.pointerId !== drag.pointerId) return;
    drag = null;
    if (headerEl?.hasPointerCapture(e.pointerId)) headerEl.releasePointerCapture(e.pointerId);
    persist();
  }

  function handleHeaderDblClick(e: MouseEvent) {
    if (!hasInteractiveLayout || isOnButton(e.target)) return;
    resetLayout();
  }
</script>

<svelte:window onresize={reclamp} />

<dialog
  bind:this={dialogEl}
  class="studio-dialog"
  aria-labelledby={titleId}
  style:transform={offset.x !== 0 || offset.y !== 0
    ? `translate(${offset.x}px, ${offset.y}px)`
    : undefined}
  {...({ closedby: busy ? 'none' : 'any' } as Record<string, unknown>)}
  {onkeydown}
  oncancel={handleDialogCancel}
  onclose={handleDialogClose}
  onpointerdown={handleDialogPointerDown}
  onpointerup={handleDialogPointerUp}
>
  <div
    bind:this={panelEl}
    tabindex="-1"
    class="flex flex-col bg-base-100 border border-base-300 rounded-box shadow-lg {width} max-w-[calc(100vw-2rem)] max-h-[calc(100vh-2rem)] outline-none overflow-hidden {resizable
      ? 'min-w-[min(28rem,calc(100vw-2rem))] min-h-[min(20rem,calc(100vh-2rem))]'
      : ''}"
    style:resize={resizable ? 'both' : undefined}
  >
    <div
      bind:this={headerEl}
      role="presentation"
      class="flex items-start justify-between gap-4 px-6 pt-4 pb-3 shrink-0 select-none {!nav
        ? 'border-b border-base-300/70'
        : ''} {draggable ? 'cursor-move touch-none' : ''}"
      onpointerdown={handleHeaderPointerDown}
      onpointermove={handleHeaderPointerMove}
      onpointerup={endDrag}
      onpointercancel={endDrag}
      ondblclick={handleHeaderDblClick}
    >
      <div class="min-w-0">
        <h2 id={titleId} class="font-bold text-base leading-tight">{title}</h2>
        {#if subtitle}
          <p class="text-xs opacity-70 mt-0.5 truncate">{subtitle}</p>
        {/if}
        {#if subtitleMono}
          <p class="text-[11px] font-mono opacity-60 break-all mt-0.5">{subtitleMono}</p>
        {/if}
      </div>
      <button
        type="button"
        class="btn btn-ghost btn-square h-[26px] w-[26px] min-h-0 p-0 hover:bg-error/85 hover:text-error-content shrink-0 cursor-default"
        title="Close"
        aria-label="Close {title}"
        disabled={busy}
        onclick={onclose}
      >
        <svg
          xmlns="http://www.w3.org/2000/svg"
          class="h-4 w-4"
          fill="none"
          viewBox="0 0 24 24"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <line x1="6" y1="6" x2="18" y2="18" />
          <line x1="18" y1="6" x2="6" y2="18" />
        </svg>
      </button>
    </div>

    {#if nav}
      <div class="px-6 shrink-0">
        {@render nav()}
      </div>
    {/if}

    <div class="flex-1 min-h-0 overflow-y-auto px-6 py-4 flex flex-col">
      {@render children()}
    </div>

    {#if footer}
      <div class="px-6 py-3 shrink-0 border-t border-base-300/70">
        {@render footer()}
      </div>
    {/if}
  </div>
</dialog>
