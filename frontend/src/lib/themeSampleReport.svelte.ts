import { getContext, setContext } from 'svelte';

export interface MeasuredSample {
	label: string;
	ratio: number;
	minimum: number;
}

/** What one ThemeSample measured, so it can summarise the samples under target. */
export class ThemeSampleReport {
	measured = $state(0);
	failures = $state<MeasuredSample[]>([]);

	record(sample: MeasuredSample): void {
		this.measured += 1;
		if (sample.ratio < sample.minimum) this.failures = [...this.failures, sample];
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
