import { getContext, setContext } from 'svelte';

export interface MeasuredSample {
	label: string;
	/** Null when the colours could not be read, so the sample is unmeasured. */
	ratio: number | null;
	minimum: number;
}

/**
 * Bumped to make every ContrastSample measure again: after styles change under a running page
 * (Vite hot reload) or on request. Shared by all samples, whichever ThemeSample holds them.
 */
const measurement = $state({ generation: 0 });

export function remeasureThemeSamples(): void {
	measurement.generation += 1;
}

/** The current generation. Read it inside an `$effect` to re-run that effect on `remeasureThemeSamples`. */
export function measureGeneration(): number {
	return measurement.generation;
}

/** What one ThemeSample measured, so it can summarise the samples under target. */
export class ThemeSampleReport {
	private samples = $state<Record<string, MeasuredSample>>({});

	measured = $derived(Object.keys(this.samples).length);
	failures = $derived(
		Object.values(this.samples).filter((sample) => sample.ratio !== null && sample.ratio < sample.minimum),
	);
	unmeasured = $derived(Object.values(this.samples).filter((sample) => sample.ratio === null));

	/** Keeps the latest measurement of one sample, by an id unique to it. */
	record(id: string, sample: MeasuredSample): void {
		this.samples[id] = sample;
	}

	forget(id: string): void {
		delete this.samples[id];
	}
}

const KEY = Symbol('theme-sample-report');

export function provideThemeSampleReport(): ThemeSampleReport {
	const report = new ThemeSampleReport();
	setContext(KEY, report);
	return report;
}

export function useThemeSampleReport(): ThemeSampleReport | undefined {
	return getContext<ThemeSampleReport | undefined>(KEY);
}
