import { describe, it } from "node:test";
import assert from "node:assert";
import {
  executionMetricsForRequest,
  snapshotSessionUsage,
} from "./index.ts";

function stats(
  input: number,
  output: number,
  assistantMessages: number,
  cache: { read?: number; write?: number } = {},
) {
  const cacheRead = cache.read ?? 0;
  const cacheWrite = cache.write ?? 0;
  return {
    tokens: {
      input,
      output,
      cacheRead,
      cacheWrite,
      total: input + output + cacheRead + cacheWrite,
    },
    assistantMessages,
  };
}

describe("snapshotSessionUsage", () => {
  it("captures only input/output/assistant counters", () => {
    const snapshot = snapshotSessionUsage(stats(900, 100, 2, { read: 50_000, write: 10_000 }));
    assert.deepStrictEqual(snapshot, { input: 900, output: 100, assistantMessages: 2 });
  });

  it("rejects missing, negative, or non-finite counters", () => {
    assert.strictEqual(snapshotSessionUsage(undefined), undefined);
    assert.strictEqual(snapshotSessionUsage(null), undefined);
    assert.strictEqual(snapshotSessionUsage({} as never), undefined);
    assert.strictEqual(snapshotSessionUsage(stats(Number.NaN, 100, 1)), undefined);
    assert.strictEqual(snapshotSessionUsage(stats(900, Number.POSITIVE_INFINITY, 1)), undefined);
    assert.strictEqual(snapshotSessionUsage(stats(-1, 100, 1)), undefined);
    assert.strictEqual(snapshotSessionUsage(stats(900, -1, 1)), undefined);
    assert.strictEqual(snapshotSessionUsage(stats(900, 100, -1)), undefined);
  });
});

describe("executionMetricsForRequest", () => {
  it("reports two turns and 900 input + 100 output as 1000 total tokens", () => {
    const before = snapshotSessionUsage(stats(0, 0, 0));
    const after = snapshotSessionUsage(stats(900, 100, 2));
    assert.deepStrictEqual(executionMetricsForRequest(before, after, 2), {
      version: 1,
      input_tokens: 900,
      output_tokens: 100,
      turns: 2,
    });
  });

  it("does not count cache read/write tokens", () => {
    const before = snapshotSessionUsage(stats(0, 0, 0, { read: 100, write: 50 }));
    const after = snapshotSessionUsage(stats(900, 100, 2, { read: 1_000_000, write: 500_000 }));
    const metrics = executionMetricsForRequest(before, after, 2);
    assert.deepStrictEqual(metrics, {
      version: 1,
      input_tokens: 900,
      output_tokens: 100,
      turns: 2,
    });
    assert.ok(!Object.keys(metrics ?? {}).some((key) => key.includes("cache")));
  });

  it("attributes only the verified increment on a resumed session", () => {
    const before = snapshotSessionUsage(stats(5000, 400, 10));
    const after = snapshotSessionUsage(stats(5900, 500, 12));
    assert.deepStrictEqual(executionMetricsForRequest(before, after, 0), {
      version: 1,
      input_tokens: 900,
      output_tokens: 100,
      turns: 2,
    });
  });

  it("returns undefined when before/after snapshots are missing", () => {
    const valid = snapshotSessionUsage(stats(900, 100, 2));
    assert.strictEqual(executionMetricsForRequest(undefined, valid, 2), undefined);
    assert.strictEqual(executionMetricsForRequest(valid, undefined, 2), undefined);
    assert.strictEqual(executionMetricsForRequest(undefined, undefined, 2), undefined);
  });

  it("returns undefined on negative deltas instead of estimating", () => {
    const before = snapshotSessionUsage(stats(5000, 400, 10));
    assert.strictEqual(
      executionMetricsForRequest(before, snapshotSessionUsage(stats(4000, 400, 10)), 1),
      undefined,
    );
    assert.strictEqual(
      executionMetricsForRequest(before, snapshotSessionUsage(stats(5000, 300, 10)), 1),
      undefined,
    );
    assert.strictEqual(
      executionMetricsForRequest(before, snapshotSessionUsage(stats(5000, 400, 9)), 1),
      undefined,
    );
  });

  it("uses turnCount when positive and assistant-message delta as fallback", () => {
    const before = snapshotSessionUsage(stats(0, 0, 1));
    const after = snapshotSessionUsage(stats(120, 30, 4));
    assert.strictEqual(executionMetricsForRequest(before, after, 5)?.turns, 5);
    assert.strictEqual(executionMetricsForRequest(before, after, 0)?.turns, 3);
  });

  it("bounds payload fields to the shared counter ceiling", () => {
    const before = snapshotSessionUsage(stats(0, 0, 0));
    const after = snapshotSessionUsage(stats(250_000_000, 250_000_000, 250_000_000));
    const metrics = executionMetricsForRequest(before, after, 250_000_000);
    assert.deepStrictEqual(metrics, {
      version: 1,
      input_tokens: 100_000_000,
      output_tokens: 100_000_000,
      turns: 100_000_000,
    });
  });
});
