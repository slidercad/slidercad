<script lang="ts">
	import type { ExplorerRole } from '../lib/modelTree';
	import LucideBox from '~icons/lucide/box';
	import LucideComponent from '~icons/lucide/component';
	import LucideTable2 from '~icons/lucide/table-2';

	/** The icon at the start of a model's row, which says whether it is a model, a component or a spec. */
	interface Props {
		role: ExplorerRole;
		/** The model's file cannot be read. */
		broken?: boolean;
	}

	let { role, broken = false }: Props = $props();

	const ROLES = {
		model: { label: 'Model', icon: LucideBox, color: 'text-primary-text' },
		component: { label: 'Component', icon: LucideComponent, color: 'text-secondary-text' },
		spec: { label: 'Spec', icon: LucideTable2, color: 'text-accent-text' },
	};
	let { label, icon: Icon, color } = $derived(ROLES[role]);
</script>

<span class="flex h-4 shrink-0 items-center" title={label}>
	<Icon class="h-3.5 w-3.5 shrink-0 {broken ? 'tone-text--error' : color}" aria-hidden="true" />
	<span class="sr-only">{label}</span>
</span>
