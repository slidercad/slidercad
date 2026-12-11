import { describe, expect, it } from 'vitest';
import { cadPackageUpdates, describeUpdates } from './envUpgrade';

describe('cadPackageUpdates', () => {
	it('pairs the old and new version of a CAD package', () => {
		expect(cadPackageUpdates(['- build123d==0.13.0', '+ build123d==0.14.0'])).toEqual({
			build123d: { from: '0.13.0', to: '0.14.0' },
		});
	});

	it('matches uv normalised names', () => {
		expect(cadPackageUpdates(['- ocp-tessellate==3.0.6', '+ ocp-tessellate==3.7.0'])).toEqual({
			ocp_tessellate: { from: '3.0.6', to: '3.7.0' },
		});
	});

	it('ignores other packages, odd lines and packages that are only added or removed', () => {
		expect(
			cadPackageUpdates(['- numpy==2.0.0', '+ numpy==2.5.0', '+ zz @ file:///x', '', '+ build123d==0.14.0']),
		).toEqual({});
	});

	it('is empty when nothing changes', () => {
		expect(cadPackageUpdates([])).toEqual({});
	});
});

describe('describeUpdates', () => {
	it('names one package', () => {
		expect(describeUpdates({ build123d: { from: '0.13.0', to: '0.14.0' } })).toBe('build123d 0.14.0 is available.');
	});

	it('names both packages', () => {
		expect(
			describeUpdates({
				build123d: { from: '0.13.0', to: '0.14.0' },
				ocp_tessellate: { from: '3.6.0', to: '3.7.0' },
			}),
		).toBe('build123d 0.14.0 and ocp_tessellate 3.7.0 are available.');
	});

	it('is empty without updates', () => {
		expect(describeUpdates({})).toBe('');
	});
});
