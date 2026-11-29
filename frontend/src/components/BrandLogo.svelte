<script lang="ts">
  interface Props {
    variant?: 'cube' | 'wordmark';
    class?: string;
  }

  let { variant = 'cube', class: className = '' }: Props = $props();
</script>

{#snippet cubeSvg(svgClass: string)}
  <svg
    xmlns="http://www.w3.org/2000/svg"
    class={svgClass}
    viewBox="0.5 3.5 29 17"
    fill="none"
    stroke="currentColor"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <path d="M6.2 7.65L1.5 12L6.2 16.35" stroke-width="1.85" />
    <path d="M23.8 7.65L28.5 12L23.8 16.35" stroke-width="1.85" />
    <polygon
      points="15,5 21.06,8.5 15,12 8.94,8.5"
      fill="currentColor"
      fill-opacity="0.2"
      stroke="none"
    />
    <polygon points="15,5 21.06,8.5 21.06,15.5 15,19 8.94,15.5 8.94,8.5" stroke-width="1.75" />
    <path d="M8.94 8.5L15 12L21.06 8.5M15 12V19" stroke-width="1.75" />
  </svg>
{/snippet}

{#if variant === 'cube'}
  {@render cubeSvg(className || 'h-4 w-auto text-primary shrink-0')}
{:else}
  <div
    class="inline-flex items-center gap-3.5 select-none {className}"
    role="img"
    aria-label="SliderCAD"
  >
    <div
      class="h-14 w-14 rounded-2xl bg-base-200 border border-base-300 shadow-sm flex items-center justify-center shrink-0"
    >
      {@render cubeSvg('w-10 h-auto text-primary')}
    </div>
    <div class="flex flex-col justify-center gap-1.5">
      <span class="text-[28px] font-extrabold tracking-[0.06em] leading-none">
        <span class="text-base-content">SLIDER</span><span class="text-primary">CAD</span>
      </span>
      <div class="relative w-full h-[5px] rounded-full bg-base-content/20">
        <div class="absolute inset-y-0 left-0 w-[64%] rounded-full bg-primary"></div>
        <div
          class="absolute top-1/2 left-[64%] -translate-x-1/2 -translate-y-1/2 w-[11px] h-[11px] rounded-full bg-primary ring-2 ring-base-100"
        ></div>
      </div>
    </div>
  </div>
{/if}
