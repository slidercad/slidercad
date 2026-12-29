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

	/** Theme variables with no value: the styles are stale or broken, so the ratios mean nothing. */
	missingVars = $state<string[]>([]);

	/** @param accepted Reasons, by sample label, for samples the theme deliberately leaves below target. */
	constructor(private readonly accepted: Readonly<Record<string, string>> = {}) {}

	measured = $derived(Object.keys(this.samples).length);
	private belowTarget = $derived(
		Object.values(this.samples).filter((sample) => sample.ratio !== null && sample.ratio < sample.minimum),
	);
	failures = $derived(this.belowTarget.filter((sample) => !this.acceptedReason(sample.label)));
	acceptedBelowTarget = $derived(this.belowTarget.filter((sample) => this.acceptedReason(sample.label)));
	unmeasured = $derived(Object.values(this.samples).filter((sample) => sample.ratio === null));

	acceptedReason(label: string): string | undefined {
		return this.accepted[label];
	}

	/** Keeps the latest measurement of one sample, by an id unique to it. */
	record(id: string, sample: MeasuredSample): void {
		this.samples[id] = sample;
	}

	forget(id: string): void {
		delete this.samples[id];
	}

	setMissingVars(vars: string[]): void {
		this.missingVars = vars;
	}
}

const KEY = Symbol('theme-sample-report');

export function provideThemeSampleReport(accepted?: Readonly<Record<string, string>>): ThemeSampleReport {
	const report = new ThemeSampleReport(accepted);
	setContext(KEY, report);
	return report;
}

export function useThemeSampleReport(): ThemeSampleReport | undefined {
	return getContext<ThemeSampleReport | undefined>(KEY);
}
