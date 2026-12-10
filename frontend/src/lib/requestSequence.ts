/**
 * Orders overlapping async requests that write the same state, so a slow
 * earlier response never overwrites the answer to a newer one.
 *
 *     const ticket = seq.begin();
 *     const value = await fetchIt();
 *     if (seq.isLatest(ticket)) state = value;
 */
export class RequestSequence {
	private latest = 0;

	begin(): number {
		return ++this.latest;
	}

	isLatest(ticket: number): boolean {
		return ticket === this.latest;
	}
}
