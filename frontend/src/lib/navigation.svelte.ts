import type { PaneId } from './layout';

/** Somewhere the user can go back to: an open model and how its panes were left. */
export interface Place {
	modelId: string;
	/** The pane on screen in the README's slot: the README, or one it is a tab beside. */
	tab: PaneId;
	/** Whose README was showing: the open model's, or that of a component or spec it uses. */
	readmeModelId: string;
	/** The preset that was selected, when the model had finished loading. */
	presetKey?: string;
	/** How far each pane was scrolled, in pixels. */
	parametersTop: number;
	readmeTop: number;
}

type Direction = 'back' | 'forward';

const LIMIT = 100;

/**
 * The places behind and ahead of the one on screen. The browser's own history could hold them, but
 * it does not say whether there is anywhere to go, and the desktop webviews treat it differently.
 */
export class NavigationHistory {
	back = $state.raw<Place[]>([]);
	forward = $state.raw<Place[]>([]);

	/** Remembers `from`, which the user is leaving for somewhere new. */
	leave(from: Place): void {
		this.back = [...this.back, from].slice(-LIMIT);
		this.forward = [];
	}

	/**
	 * The next place in `direction` that `canVisit`, dropping any it passes over, or null when there
	 * is none. `current` then becomes the first place the other way.
	 */
	step(direction: Direction, current: Place | null, canVisit: (place: Place) => boolean): Place | null {
		const places = [...this[direction]];
		let target = places.pop();
		while (target && !canVisit(target)) target = places.pop();
		if (!target) return null;
		this[direction] = places;
		if (current) {
			const opposite = direction === 'back' ? 'forward' : 'back';
			this[opposite] = [...this[opposite], current];
		}
		return target;
	}

	/** Follows a model whose ID changed because its file was renamed. */
	renameModel(oldId: string, newId: string): void {
		const newIdOf = (id: string) => (id === oldId ? newId : id);
		const follow = (place: Place): Place => ({
			...place,
			modelId: newIdOf(place.modelId),
			readmeModelId: newIdOf(place.readmeModelId),
		});
		this.back = this.back.map(follow);
		this.forward = this.forward.map(follow);
	}
}
