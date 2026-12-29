import { describe, expect, it } from 'vitest';
import {
	clampReferenceOpacity,
	extractReferenceParts,
	formatOpacityRange,
	isReferenceDisplayCustomized,
	modelReferenceOpacities,
	referenceOpacityRange,
	uniformOpacities,
} from './referenceDisplay';

describe('reference parts', () => {
	const shapes = {
		id: '/root',
		parts: [
			{ id: '/root/Part', name: 'Part', color: '#ffffff', alpha: 1 },
			{ id: '/root/Bar', name: 'Steel bar', color: '#112233', alpha: 0.5 },
			{ id: '/root/Group', parts: [{ id: '/root/Group/Magnet', alpha: 1 }] },
		],
	};
	const ids = ['/root/Group/Magnet', '/root/Bar', '/root/Gone'];

	it('are read in the order asked for, with defaults for what is missing', () => {
		expect(extractReferenceParts(shapes, ids)).toEqual([
			{ id: '/root/Group/Magnet', name: 'Magnet', color: '#8c94a3', defaultOpacity: 1 },
			{ id: '/root/Bar', name: 'Steel bar', color: '#112233', defaultOpacity: 0.5 },
			{ id: '/root/Gone', name: 'Gone', color: '#8c94a3', defaultOpacity: 0.25 },
		]);
		expect(extractReferenceParts(undefined, [])).toEqual([]);
	});

	it("have the model's opacities by part ID", () => {
		expect(modelReferenceOpacities(extractReferenceParts(shapes, ids))).toEqual({
			'/root/Group/Magnet': 1,
			'/root/Bar': 0.5,
			'/root/Gone': 0.25,
		});
	});
});

describe('reference opacity', () => {
	it('shows one value when the parts agree and a range when they differ', () => {
		expect(formatOpacityRange(referenceOpacityRange({}))).toBe('25%');
		expect(formatOpacityRange(referenceOpacityRange(uniformOpacities(['a', 'b'], 1)))).toBe('100%');
		expect(formatOpacityRange(referenceOpacityRange({ a: 1, b: 0.25 }))).toBe('25–100%');
	});

	it('stays between barely visible and solid', () => {
		expect([0, 0.333, 2, NaN].map(clampReferenceOpacity)).toEqual([0.05, 0.33, 1, 0.25]);
	});

	it('is customized by an override, hidden edges or another edge opacity', () => {
		expect(isReferenceDisplayCustomized(false, true, 0.2)).toBe(false);
		expect(isReferenceDisplayCustomized(true, true, 0.2)).toBe(true);
		expect(isReferenceDisplayCustomized(false, false, 0.2)).toBe(true);
		expect(isReferenceDisplayCustomized(false, true, 0.3)).toBe(true);
	});
});
