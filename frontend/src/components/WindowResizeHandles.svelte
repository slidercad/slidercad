<script lang="ts">
  import { studio } from '../lib/studioState.svelte';
  import {
    shouldShowWindowResizeHandles,
    startNativeWindowResize,
    type WindowResizeEdge,
  } from '../lib/windowResize';

  const visible = $derived(
    shouldShowWindowResizeHandles(studio.hasDesktop, studio.os, studio.windowMaximized)
  );

  function beginResize(edge: WindowResizeEdge, evt: MouseEvent) {
    if (evt.button !== 0) return;
    evt.preventDefault();
    evt.stopPropagation();
    startNativeWindowResize(edge);
  }
</script>

{#if visible}
  <!-- Right edge resize strip (starts below titlebar close button, stops above corner grip) -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="window-resize__edge--right fixed z-30 cursor-ew-resize select-none"
    aria-hidden="true"
    onmousedown={(e) => beginResize('e-resize', e)}
  ></div>

  <!-- Bottom edge resize strip -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="window-resize__edge--bottom fixed z-30 cursor-ns-resize select-none"
    aria-hidden="true"
    onmousedown={(e) => beginResize('s-resize', e)}
  ></div>

  <!-- Bottom-right corner resize grip (inner panes reserve bottom/right clearance when visible) -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="window-resize__corner fixed z-30 cursor-nwse-resize flex items-end justify-end p-[2px] text-base-content/35 hover:text-base-content/80 transition-colors select-none"
    title="Drag to resize window"
    aria-hidden="true"
    onmousedown={(e) => beginResize('se-resize', e)}
  >
    <svg
      xmlns="http://www.w3.org/2000/svg"
      class="h-2.5 w-2.5 pointer-events-none"
      viewBox="0 0 10 10"
      fill="none"
      stroke="currentColor"
      stroke-width="1.25"
      stroke-linecap="round"
      aria-hidden="true"
    >
      <line x1="9" y1="1.5" x2="1.5" y2="9" />
      <line x1="9" y1="5.25" x2="5.25" y2="9" />
    </svg>
  </div>
{/if}
