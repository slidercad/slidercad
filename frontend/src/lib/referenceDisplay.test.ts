import { describe, expect, it } from 'vitest';
import { formatOpacityRange, modelReferenceOpacities, referenceOpacityRange } from './referenceDisplay';

describe('reference opacity', () => {
	const shapes = {
		id: '/root',
		parts: [
			{ id: '/root/Part', alpha: 1 },
			{ id: '/root/Bar', alpha: 0.25 },
			{ id: '/root/Magnet', alpha: 1 },
		],
	};

	it("reads the model's opacity for reference parts only, defaulting one that is missing", () => {
		expect(modelReferenceOpacities(shapes, ['/root/Bar', '/root/Magnet', '/root/Gone'])).toEqual({
			'/root/Bar': 0.25,
			'/root/Magnet': 1,
			'/root/Gone': 0.25,
		});
	});

	it('shows one value when the parts agree and a range when they differ', () => {
		expect(formatOpacityRange(referenceOpacityRange({}))).toBe('25%');
		expect(formatOpacityRange(referenceOpacityRange({ a: 1, b: 1 }))).toBe('100%');
		expect(formatOpacityRange(referenceOpacityRange({ a: 1, b: 0.25 }))).toBe('25–100%');
	});
});
