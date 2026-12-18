<script lang="ts">
	import { untrack } from 'svelte';
	import { hexToRgb, hslToRgb, normalizeHex, rgbToHex, rgbToHsl, type Hsl } from '../lib/accentColors';
	import LucideRotateCcw from '~icons/lucide/rotate-ccw';
	import FormField from './FormField.svelte';
	import IconButton from './IconButton.svelte';

	/**
	 * A colour, as a hex code or by hue, saturation and lightness. Not <input type="color">: each
	 * platform draws its own picker, and Chromium's can read pixels from outside SliderCAD's window.
	 */
	interface Props {
		id: string;
		label: string;
		help: string;
		/** `#rrggbb` */
		value: string;
		/** Whether the value is the user's rather than the default, so there is something to reset. */
		changed: boolean;
		/** Called while a slider is dragged. */
		onPreview: (hex: string) => void;
		/** Called when a value is chosen. */
		onChange: (hex: string) => void;
		onReset: () => void;
	}

	let { id, label, help, value, changed, onPreview, onChange, onReset }: Props = $props();

	let open = $state(false);
	let hsl = $state<Hsl>([0, 0, 0]);
	let shown = $derived(rgbToHex(hslToRgb(hsl)));
	// Follows the value, but not back from a hex code the sliders themselves made: a gray one has
	// lost its hue and saturation.
	$effect.pre(() => {
		const rgb = hexToRgb(value);
		if (rgb && untrack(() => shown) !== value) hsl = rgbToHsl(rgb);
	});

	let [hue, saturation, lightness] = $derived(hsl);
	let sliders = $derived([
		{ label: 'Hue', max: 360, track: 'red, yellow, lime, aqua, blue, magenta, red' },
		{
			label: 'Saturation',
			max: 100,
			track: `hsl(${hue} 0% ${lightness}%), hsl(${hue} 100% ${lightness}%)`,
		},
		{
			label: 'Lightness',
			max: 100,
			track: `black, hsl(${hue} ${saturation}% 50%), white`,
		},
	]);

	function moveSlider(index: number, position: number): string {
		hsl = [index === 0 ? position : hue, index === 1 ? position : saturation, index === 2 ? position : lightness];
		return rgbToHex(hslToRgb(hsl));
	}

	function commitHex(input: HTMLInputElement) {
		const hex = normalizeHex(input.value);
		if (hex && hex !== value) onChange(hex);
		input.value = hex ?? value;
	}
</script>

<FormField {label} for={id} {help} inline>
	<div class="flex items-center gap-2">
		<button
			type="button"
			class="color-field__swatch"
			style:background-color={shown}
			title="Choose the {label.toLowerCase()} color"
			aria-label="Choose the {label.toLowerCase()} color"
			aria-expanded={open}
			aria-controls="{id}-sliders"
			onclick={() => (open = !open)}
		></button>
		<input
			{id}
			type="text"
			value={shown}
			spellcheck="false"
			class="input-bordered input w-28 font-mono text-xs input-sm"
			onblur={(e) => commitHex(e.currentTarget)}
			onkeydown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
		/>
		{#if changed}
			<IconButton
				icon={LucideRotateCcw}
				label="Reset {label.toLowerCase()} to the theme's color"
				onclick={onReset}
			/>
		{/if}
	</div>
	{#if open}
		<div id="{id}-sliders" class="color-field__sliders">
			{#each sliders as slider, i (slider.label)}
				<label class="color-field__row">
					<span>{slider.label}</span>
					<input
						type="range"
						class="color-field__slider"
						style:--color-field-track="linear-gradient(to right, {slider.track})"
						min="0"
						max={slider.max}
						value={hsl[i]}
						oninput={(e) => onPreview(moveSlider(i, e.currentTarget.valueAsNumber))}
						onchange={(e) => onChange(moveSlider(i, e.currentTarget.valueAsNumber))}
					/>
				</label>
			{/each}
		</div>
	{/if}
</FormField>
