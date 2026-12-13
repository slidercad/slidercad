<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import { appendTags, normalizeTags, suggestTags, tagsEqual } from '../lib/tags';
	import XIcon from './XIcon.svelte';

	interface Props {
		id?: string;
		tags: string[];
		draft?: string;
		lockedTags?: readonly string[];
		disabled?: boolean;
		placeholder?: string;
		subtle?: boolean;
		autofocus?: boolean;
		onchange?: (nextTags: string[]) => void;
	}

	let {
		id,
		tags = $bindable<string[]>([]),
		draft = $bindable(''),
		lockedTags = [],
		disabled = false,
		placeholder = 'Add tags…',
		subtle = false,
		autofocus = false,
		onchange,
	}: Props = $props();

	let inputEl: HTMLInputElement | undefined = $state();
	let activeIndex = $state(-1);
	let dismissed = $state(false);

	let didAutofocus = false;
	$effect(() => {
		if (!didAutofocus && autofocus && !disabled && inputEl) {
			didAutofocus = true;
			const el = inputEl;
			queueMicrotask(() => el.focus());
		}
	});

	const displayLockedTags = $derived(normalizeTags(lockedTags));
	const allExisting = $derived([...displayLockedTags, ...tags]);
	const suggestions = $derived(disabled ? [] : suggestTags(draft, allExisting, studio.knownTags));
	const showSuggestions = $derived(!dismissed && suggestions.length > 0);
	const effectivePlaceholder = $derived(tags.length === 0 && lockedTags.length === 0 ? placeholder : 'Add tag…');

	function commit(rawText: string) {
		const next = appendTags(tags, rawText, lockedTags);
		draft = '';
		activeIndex = -1;
		dismissed = false;
		if (!tagsEqual(next, tags)) {
			tags = next;
			onchange?.(next);
		}
	}

	function removeAt(index: number) {
		if (disabled) return;
		const next = tags.filter((_, i) => i !== index);
		tags = next;
		onchange?.(next);
		inputEl?.focus();
	}

	function handleContainerClick(event: MouseEvent) {
		if (disabled) return;
		const target = event.target as HTMLElement | null;
		if (target?.closest('button')) return;
		inputEl?.focus();
	}

	function handleInput() {
		dismissed = false;
		activeIndex = -1;
		if (!draft.includes(',')) return;
		const lastComma = draft.lastIndexOf(',');
		const head = draft.slice(0, lastComma);
		const tail = draft.slice(lastComma + 1);
		const next = appendTags(tags, head, lockedTags);
		draft = tail.replace(/^\s+/, '');
		if (!tagsEqual(next, tags)) {
			tags = next;
			onchange?.(next);
		}
	}

	function handlePaste(event: ClipboardEvent) {
		const pasted = event.clipboardData?.getData('text');
		if (!pasted || !pasted.includes(',')) return;
		event.preventDefault();
		commit(`${draft}${pasted}`);
	}

	function handleBlur() {
		if (!disabled && draft.trim()) {
			commit(draft);
		}
	}

	function handleKeydown(event: KeyboardEvent) {
		if (event.key === 'ArrowDown' && showSuggestions) {
			event.preventDefault();
			activeIndex = (activeIndex + 1) % suggestions.length;
			return;
		}
		if (event.key === 'ArrowUp' && showSuggestions) {
			event.preventDefault();
			activeIndex = activeIndex <= 0 ? suggestions.length - 1 : activeIndex - 1;
			return;
		}
		if (event.key === 'Escape' && showSuggestions) {
			event.preventDefault();
			event.stopPropagation();
			dismissed = true;
			activeIndex = -1;
			return;
		}
		if (event.key === 'Tab' && showSuggestions && activeIndex >= 0 && activeIndex < suggestions.length) {
			event.preventDefault();
			commit(suggestions[activeIndex].label);
			return;
		}
		if (event.key === ',') {
			event.preventDefault();
			if (draft.trim()) {
				commit(draft);
			}
			return;
		}
		if (event.key === 'Enter') {
			if (showSuggestions && activeIndex >= 0 && activeIndex < suggestions.length) {
				event.preventDefault();
				commit(suggestions[activeIndex].label);
			} else if (draft.trim() !== '') {
				event.preventDefault();
				commit(draft);
			}
			return;
		}
		if (event.key === 'Backspace' && draft === '' && tags.length > 0 && !disabled) {
			event.preventDefault();
			removeAt(tags.length - 1);
		}
	}
</script>

<div>
	<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
	<div
		class="tag-input"
		class:tag-input--subtle={subtle}
		class:tag-input--disabled={disabled}
		onclick={handleContainerClick}
	>
		{#each displayLockedTags as tag (tag)}
			<span class="tag-input__chip tag-input__chip--locked" title="Library tag (read-only)">
				<span class="truncate">{tag}</span>
			</span>
		{/each}
		{#each tags as tag, idx (tag)}
			<button
				type="button"
				class="tag-input__chip"
				{disabled}
				aria-label={`Remove tag ${tag}`}
				title="Click to remove"
				onmousedown={(e) => e.preventDefault()}
				onclick={() => removeAt(idx)}
			>
				<span class="truncate">{tag}</span>
				<span class="tag-input__chip-remove">
					<XIcon class="h-2.5 w-2.5" />
				</span>
			</button>
		{/each}
		<input
			bind:this={inputEl}
			{id}
			type="text"
			class="tag-input__field outline-none"
			bind:value={draft}
			{disabled}
			placeholder={disabled ? '' : effectivePlaceholder}
			autocomplete="off"
			oninput={handleInput}
			onkeydown={handleKeydown}
			onpaste={handlePaste}
			onblur={handleBlur}
		/>
	</div>
	{#if showSuggestions}
		<div class="tag-input__suggestions" role="listbox" aria-label="Tag suggestions">
			{#each suggestions as tag, idx (tag.slug)}
				<button
					type="button"
					role="option"
					aria-selected={idx === activeIndex}
					class="tag-input__suggestion {idx === activeIndex ? 'tag-input__suggestion--active' : ''}"
					onmousedown={(e) => {
						e.preventDefault();
						commit(tag.label);
						inputEl?.focus();
					}}
				>
					<span>{tag.label}</span>
				</button>
			{/each}
		</div>
	{/if}
</div>
