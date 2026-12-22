import * as api from './api';
import { BUILT_IN_LAYOUTS, readArrangement, sameArrangement, type NamedLayout } from './layout';
import { studio } from './studioState.svelte';
import type { SavedLayout } from './types';
import { workspaceLayout } from './workspaceLayout.svelte';

const PICKED_STORAGE_KEY = 'slidercad-layout-name';

function loadPicked(): string {
	try {
		return localStorage.getItem(PICKED_STORAGE_KEY) ?? '';
	} catch {
		return '';
	}
}

export function cleanLayoutName(name: string): string {
	return name.replace(/\s+/g, ' ').trim();
}

/** Names differ only when they do in more than case and spaces. */
export function sameLayoutName(a: string, b: string): boolean {
	return cleanLayoutName(a).toLowerCase() === cleanLayoutName(b).toLowerCase();
}

/** The title bar's layout menu: SliderCAD's own layouts, and the user's, which are kept in config.json. */
class Layouts {
	/** Which of its dialogs is open. */
	dialog = $state<'save' | 'manage' | null>(null);

	/** The user's own. One that cannot be read stays in the settings, but not in the menu. */
	saved = $derived.by<NamedLayout[]>(() =>
		this.stored.flatMap(({ name, arrangement }) => {
			const readable = readArrangement(arrangement);
			return readable ? [{ name, arrangement: readable }] : [];
		}),
	);

	/** The last one picked or saved, by name. */
	private picked = $state(loadPicked());

	/** The one that has the panes where they are. Of several, the one picked: they may differ in sizes. */
	inUse = $derived.by<NamedLayout | undefined>(() => {
		const matching = [...BUILT_IN_LAYOUTS, ...this.saved].filter((layout) =>
			sameArrangement(layout.arrangement, workspaceLayout.arrangement),
		);
		return matching.find((layout) => layout.name === this.picked) ?? matching[0];
	});

	/** The user's own layout picked last, also when the panes have been moved since. */
	lastSaved = $derived(this.saved.find((layout) => layout.name === this.picked));

	pick({ name, arrangement }: NamedLayout): void {
		workspaceLayout.setArrangement(arrangement);
		this.setPicked(name);
	}

	/** The user's own layout with a name, if there is one. */
	findSaved(name: string): SavedLayout | undefined {
		return this.stored.find((layout) => sameLayoutName(layout.name, name));
	}

	isBuiltIn(name: string): boolean {
		return BUILT_IN_LAYOUTS.some((layout) => sameLayoutName(layout.name, name));
	}

	/** Saves the panes as they are, in place of the user's layout with that name if there is one. */
	async save(name: string): Promise<void> {
		const layout = { name, arrangement: workspaceLayout.arrangement };
		const replaced = this.findSaved(name);
		await this.store(
			replaced ? this.stored.map((other) => (other === replaced ? layout : other)) : [...this.stored, layout],
		);
		this.setPicked(name);
	}

	async rename(name: string, newName: string): Promise<void> {
		await this.store(this.stored.map((layout) => (layout.name === name ? { ...layout, name: newName } : layout)));
		if (this.picked === name) this.setPicked(newName);
	}

	async delete(name: string): Promise<void> {
		await this.store(this.stored.filter((layout) => layout.name !== name));
	}

	private stored = $derived<SavedLayout[]>($state.snapshot(studio.config.layouts) ?? []);

	private async store(layouts: SavedLayout[]): Promise<void> {
		await api.saveLayouts(layouts);
		studio.config = { ...studio.config, layouts };
	}

	private setPicked(name: string): void {
		this.picked = name;
		try {
			localStorage.setItem(PICKED_STORAGE_KEY, name);
		} catch {
			// ignore storage errors
		}
	}
}

export const layouts = new Layouts();
