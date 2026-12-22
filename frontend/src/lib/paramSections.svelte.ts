import { SvelteSet } from 'svelte/reactivity';

/** A section of the parameters that opens and closes. */
export interface ParamSection {
	open: boolean;
	/** Whether its group is switched off, so that there is nothing to change in it. */
	readonly inactive: boolean;
}

/** The sections on screen, which keep their own state, so that one button can close or open them all. */
class ParamSections {
	private sections = new SvelteSet<ParamSection>();

	anyOpen = $derived([...this.sections].some((section) => section.open));
	canExpand = $derived([...this.sections].some((section) => !section.open && !section.inactive));

	/** Returns what takes it out again. */
	add(section: ParamSection): () => void {
		this.sections.add(section);
		return () => this.sections.delete(section);
	}

	collapseAll(): void {
		for (const section of this.sections) section.open = false;
	}

	/** Opens every section but those that are switched off, which open when they are switched on. */
	expandAll(): void {
		for (const section of this.sections) {
			if (!section.inactive) section.open = true;
		}
	}
}

export const paramSections = new ParamSections();
