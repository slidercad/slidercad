import { describe, expect, it } from 'vitest';
import { evaluateNumericInput, isLengthUnit } from './numberInput';

const LENGTH = { isInt: false, allowLengthUnits: true };
const PLAIN = { isInt: false, allowLengthUnits: false };
const INT_LENGTH = { isInt: true, allowLengthUnits: true };

const SYNTAX = 'Enter a number or a calculation';
const UNITS = 'Length units are only supported on mm fields';
const ZERO = 'Cannot divide by zero';
const OVERFLOW = 'The result is too large';
const WHOLE = 'Enter a whole number';

function value(raw: string, options = LENGTH): number {
	const result = evaluateNumericInput(raw, options);
	if (!result.ok) throw new Error(`${raw}: ${result.error}`);
	return result.value;
}

function error(raw: string, options = LENGTH): string {
	const result = evaluateNumericInput(raw, options);
	if (result.ok) throw new Error(`${raw} gave ${result.value}`);
	return result.error;
}

describe('isLengthUnit', () => {
	it('is true only for mm', () => {
		for (const unit of ['mm', ' MM ']) expect(isLengthUnit(unit)).toBe(true);
		for (const unit of [undefined, '', '°', 'deg', 'U', '%', 'in', 'mm²']) expect(isLengthUnit(unit)).toBe(false);
	});
});

describe('evaluateNumericInput', () => {
	it.each([
		['42', 42],
		['0.5', 0.5],
		['.5', 0.5],
		[' 12.34 ', 12.34],
		['1e-7', 1e-7],
		['2 + 3 * 4', 14],
		['(2 + 3) * 4', 20],
		['10 - 4 - 3', 3],
		['100 / 10 / 2', 5],
		['42 * 3 - 0.5', 125.5],
		['-5', -5],
		['+5', 5],
		['--5', 5],
		['2 * -3', -6],
		['-(2 + 3)', -5],
	])('works out %s', (raw, expected) => {
		expect(value(raw, PLAIN)).toBe(expected);
	});

	it.each([
		['2 1/2', 2.5],
		['-2 1/2', -2.5],
		['2 1/2 * 2', 5],
		['2 1/2 in', 63.5],
		['2 1/2"', 63.5],
		['-2 1/2"', -63.5],
		['2 - 1/2', 1.5],
		['2 - 1/2"', -10.7],
		['2 -1/2', 1.5],
	])('reads the mixed fraction or subtraction %s', (raw, expected) => {
		expect(value(raw)).toBe(expected);
	});

	it.each([
		['3/4 in', 19.05],
		['3 / 4 in', 19.05],
		['1/4"', 6.35],
		['-3/4"', -19.05],
		['1/2" / 2', 6.35],
		['10 + 1/4"', 16.35],
		['2 * 3/4 in', 38.1],
		['100 mm / 1/4"', 15.7480314961],
		['(1 + 2)/4 in', 19.05],
		['(1 + 1/2)"', 38.1],
		['(1 + 0.5) in', 38.1],
		['(2 in) / 1 in', 2],
	])('gives the unit to the whole fraction in %s', (raw, expected) => {
		expect(value(raw)).toBe(expected);
	});

	it.each([
		['1.5"', 38.1],
		['1.5 "', 38.1],
		['1.5″', 38.1],
		['1.5in', 38.1],
		['1.5 IN', 38.1],
		['1 inch', 25.4],
		['2 Inches', 50.8],
		['25 mm', 25],
		['25MM', 25],
		['2.5 cm', 25],
		['1 ft', 304.8],
		['1" + 2 mm', 27.4],
	])('converts %s to mm', (raw, expected) => {
		expect(value(raw)).toBe(expected);
	});

	it.each(['1.5"', '1″', '3/4 in', '10 mm', '1 cm', '1 ft', '(1 + 1) in'])('refuses %s off mm fields', (raw) => {
		expect(error(raw, PLAIN)).toBe(UNITS);
	});

	it.each([
		'',
		'   ',
		'abc',
		'1 +',
		'* 2',
		'10 20',
		'10 20 in',
		'2.5 1/2',
		'2 1/2.5',
		'2.5.5',
		'(1 + 2',
		'1 + 2)',
		'()',
		'2(3)',
		'5 $',
		'1,5',
		'in',
		'1 in mm',
		'(1 in) in',
		'5 px',
		'NaN',
		'Infinity',
		'alert(1)',
	])('refuses %j as no calculation', (raw) => {
		expect(error(raw)).toBe(SYNTAX);
	});

	it.each(['10 / 0', '1/0"', '2 1/0 in', '1 / (2 - 2)', '0 / 0'])('refuses to divide by zero in %s', (raw) => {
		expect(error(raw)).toBe(ZERO);
	});

	it.each(['1e999', '9'.repeat(400), '1e308 * 10', '1 / 1e999', '1e308 in'])('refuses the overflow in %s', (raw) => {
		expect(error(raw)).toBe(OVERFLOW);
	});

	it('limits nesting, not the length of a calculation', () => {
		const nested = (depth: number) => '('.repeat(depth) + '1' + ')'.repeat(depth);
		expect(value(nested(64))).toBe(1);
		expect(error(nested(65))).toBe('Too many nested parentheses');
		expect(error(nested(100_000))).toBe('Too many nested parentheses');
		expect(value('-'.repeat(100_000) + '1')).toBe(1);
		expect(value('(1)' + ' + (1)'.repeat(100))).toBe(101);
	});

	it.each(['3.5', '3 / 2', '1"'])('refuses %s for an int', (raw) => {
		expect(error(raw, INT_LENGTH)).toBe(WHOLE);
	});

	it.each([
		['6 / 2', 3],
		['3.0', 3],
		['(0.1 + 0.2) * 10', 3],
		['5 in', 127],
		['1234567890123', 1234567890123],
	])('takes %s for an int', (raw, expected) => {
		expect(value(raw, INT_LENGTH)).toBe(expected);
	});

	it.each([
		['0.1 + 0.2', 0.3],
		['1.4"', 35.56],
		['10.3 - 10', 0.3],
		['1/64"', 0.396875],
	])('trims the binary noise of %s and nothing more', (raw, expected) => {
		expect(value(raw)).toBe(expected);
	});

	it('never gives negative zero', () => {
		expect(Object.is(value('-0'), 0)).toBe(true);
	});
});
