/** What was typed into a number box, worked out: `42 * 3 - 0.5`, or `2 1/2 in` on a length. */
export type NumericInputResult = { ok: true; value: number } | { ok: false; error: string };

type Token =
	| { kind: 'number'; value: number; isWhole: boolean }
	| { kind: 'unit'; mm: number }
	| { kind: 'symbol'; symbol: string };

const MM_PER_UNIT = new Map([
	['"', 25.4],
	['″', 25.4],
	['in', 25.4],
	['inch', 25.4],
	['inches', 25.4],
	['ft', 304.8],
	['cm', 10],
	['mm', 1],
]);

const MAX_DEPTH = 64;
// Enough digits for any dimension, and few enough to drop the noise of binary fractions.
const SIGNIFICANT_DIGITS = 12;

const SYNTAX_ERROR = 'Enter a number or a calculation';
const UNIT_ERROR = 'Length units are only supported on mm fields';
const ZERO_DIVISION_ERROR = 'Cannot divide by zero';
const OVERFLOW_ERROR = 'The result is too large';
const NESTING_ERROR = 'Too many nested parentheses';
const WHOLE_NUMBER_ERROR = 'Enter a whole number';

/** A problem with what was typed, whose message is shown to the user. */
class InputError extends Error {}

/** Whether a field with this unit takes lengths in other units, which are converted to mm. */
export function isLengthUnit(unit: string | undefined): boolean {
	return unit?.trim().toLowerCase() === 'mm';
}

export function evaluateNumericInput(
	raw: string,
	options: { isInt: boolean; allowLengthUnits: boolean },
): NumericInputResult {
	try {
		const value = trimNoise(new Parser(tokenize(raw, options.allowLengthUnits)).parse());
		if (options.isInt && !Number.isInteger(value)) throw new InputError(WHOLE_NUMBER_ERROR);
		return { ok: true, value };
	} catch (error) {
		if (error instanceof InputError) return { ok: false, error: error.message };
		throw error;
	}
}

function tokenize(raw: string, allowLengthUnits: boolean): Token[] {
	const tokens: Token[] = [];
	// The exponent is for the app's own text: JavaScript writes very small numbers as 1e-7.
	const pattern = /\s*(?:((?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)|([a-z]+|["″])|([-+*/()]))/iy;
	const text = raw.trimEnd();
	while (pattern.lastIndex < text.length) {
		const match = pattern.exec(text);
		if (!match) throw new InputError(SYNTAX_ERROR);
		const [, number, unit, symbol] = match;
		if (number !== undefined) {
			tokens.push({ kind: 'number', value: finite(Number(number)), isWhole: /^\d+$/.test(number) });
		} else if (unit !== undefined) {
			const mm = MM_PER_UNIT.get(unit.toLowerCase());
			if (mm === undefined) throw new InputError(SYNTAX_ERROR);
			if (!allowLengthUnits) throw new InputError(UNIT_ERROR);
			tokens.push({ kind: 'unit', mm });
		} else {
			tokens.push({ kind: 'symbol', symbol: symbol! });
		}
	}
	return tokens;
}

/**
 * Evaluates as it reads:
 *
 *     sum      = product (('+' | '-') product)*
 *     product  = signed (('*' | '/') signed)*
 *     signed   = ('+' | '-')* quantity
 *     quantity = amount [unit] | amount '/' number unit
 *     amount   = number | whole whole '/' whole | '(' sum ')'
 */
class Parser {
	private position = 0;
	private depth = 0;
	private unitsRead = 0;

	constructor(private readonly tokens: Token[]) {}

	parse(): number {
		const value = this.sum();
		if (this.position < this.tokens.length) throw new InputError(SYNTAX_ERROR);
		return value;
	}

	private sum(): number {
		let value = this.product();
		for (;;) {
			if (this.takeSymbol('+')) value = finite(value + this.product());
			else if (this.takeSymbol('-')) value = finite(value - this.product());
			else return value;
		}
	}

	private product(): number {
		let value = this.signed();
		for (;;) {
			if (this.takeSymbol('*')) value = finite(value * this.signed());
			else if (this.takeSymbol('/')) value = divide(value, this.signed());
			else return value;
		}
	}

	private signed(): number {
		let sign = 1;
		for (;;) {
			if (this.takeSymbol('-')) sign = -sign;
			else if (!this.takeSymbol('+')) return sign * this.quantity();
		}
	}

	private quantity(): number {
		const unitsBefore = this.unitsRead;
		const amount = this.amount();
		// A length in parentheses already has its unit.
		if (this.unitsRead > unitsBefore) return amount;

		const mm = this.takeUnit();
		if (mm !== null) return finite(amount * mm);

		// The unit after a fraction belongs to all of it: 3/4 in is (3/4) in, not 3 / (4 in).
		const denominator = this.numberAt(1);
		if (this.isSymbolAt(0, '/') && denominator && this.tokens[this.position + 2]?.kind === 'unit') {
			this.position += 2;
			return finite(divide(amount, denominator.value) * this.takeUnit()!);
		}
		return amount;
	}

	private amount(): number {
		if (this.takeSymbol('(')) {
			if (++this.depth > MAX_DEPTH) throw new InputError(NESTING_ERROR);
			const value = this.sum();
			if (!this.takeSymbol(')')) throw new InputError(SYNTAX_ERROR);
			this.depth--;
			return value;
		}

		const first = this.numberAt(0);
		if (!first) throw new InputError(SYNTAX_ERROR);
		this.position++;

		const numerator = this.numberAt(0);
		if (!numerator) return first.value;
		// Two numbers side by side can only be a mixed fraction, as in 2 1/2.
		const denominator = this.numberAt(2);
		if (!this.isSymbolAt(1, '/') || !denominator) throw new InputError(SYNTAX_ERROR);
		if (!first.isWhole || !numerator.isWhole || !denominator.isWhole) throw new InputError(SYNTAX_ERROR);
		this.position += 3;
		return finite(first.value + divide(numerator.value, denominator.value));
	}

	private numberAt(offset: number): Extract<Token, { kind: 'number' }> | null {
		const token = this.tokens[this.position + offset];
		return token?.kind === 'number' ? token : null;
	}

	private isSymbolAt(offset: number, symbol: string): boolean {
		const token = this.tokens[this.position + offset];
		return token?.kind === 'symbol' && token.symbol === symbol;
	}

	private takeSymbol(symbol: string): boolean {
		if (!this.isSymbolAt(0, symbol)) return false;
		this.position++;
		return true;
	}

	/** The mm in the unit that comes next, or null when none does. */
	private takeUnit(): number | null {
		const token = this.tokens[this.position];
		if (token?.kind !== 'unit') return null;
		this.position++;
		this.unitsRead++;
		return token.mm;
	}
}

function divide(numerator: number, denominator: number): number {
	if (denominator === 0) throw new InputError(ZERO_DIVISION_ERROR);
	return finite(numerator / denominator);
}

function finite(value: number): number {
	if (!Number.isFinite(value)) throw new InputError(OVERFLOW_ERROR);
	return value;
}

/** 0.1 + 0.2 as 0.3, and -0 as 0. A number with more whole digits than are kept is left alone. */
function trimNoise(value: number): number {
	if (Math.abs(value) >= 10 ** SIGNIFICANT_DIGITS) return value;
	return Number(value.toPrecision(SIGNIFICANT_DIGITS)) + 0;
}
