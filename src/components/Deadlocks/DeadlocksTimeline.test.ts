import { dateTime, TimeRange } from '@grafana/data';
import { buildDeadlocksDataFrame } from './DeadlocksTimeline';
import { DeadlockItem } from './types';

function makeDeadlock(id: string, timestamp: string, pattern: string): DeadlockItem {
  return {
    id,
    server: 'sql-prod',
    timestamp,
    xml_hash: id,
    fingerprint: pattern,
    pattern_occurrences: 1,
    victim_spid: '52',
    databases: ['OrdersDB'],
    max_wait_ms: 1500,
    processes: [],
    resources: [],
    diagnosis: {
      pattern,
      pattern_label: pattern,
      severity: 'error',
      summary: '',
      recommendations: [],
      steps: [],
    },
    xml_report: '<deadlock/>',
  };
}

describe('buildDeadlocksDataFrame', () => {
  const from = dateTime('2026-11-28T10:00:00.000Z');
  const to = dateTime('2026-11-28T11:00:00.000Z');
  const timeRange: TimeRange = {
    from,
    to,
    raw: { from: from.toISOString(), to: to.toISOString() },
  };

  test('returns empty array when no deadlocks are in range', () => {
    expect(buildDeadlocksDataFrame([], timeRange)).toEqual([]);
    const outOfRange = [makeDeadlock('old', '2026-11-28T08:00:00.000Z', 'reverse_order')];
    expect(buildDeadlocksDataFrame(outOfRange, timeRange)).toEqual([]);
  });

  test('buckets deadlocks by pattern into stacked time series fields', () => {
    const items = [
      makeDeadlock('d1', '2026-11-28T10:05:10.000Z', 'reverse_order'),
      makeDeadlock('d2', '2026-11-28T10:05:45.000Z', 'reverse_order'),
      makeDeadlock('d3', '2026-11-28T10:05:50.000Z', 'bookmark_lookup'),
      makeDeadlock('d4', '2026-11-28T10:30:00.000Z', 'generic_cycle'),
    ];

    const frames = buildDeadlocksDataFrame(items, timeRange);
    expect(frames).toHaveLength(1);
    const frame = frames[0];

    const fieldNames = frame.fields.map((f) => f.name);
    expect(fieldNames).toEqual(['time', 'Reverse-Order Cycle', 'Bookmark Lookup', 'Other Lock Cycle']);

    const revValues = frame.fields[1].values as number[];
    const lookupValues = frame.fields[2].values as number[];
    const otherValues = frame.fields[3].values as number[];

    // 1h range uses 1-minute buckets -> 10:05 is bucket 5, 10:30 is bucket 30
    expect(revValues[5]).toBe(2);
    expect(lookupValues[5]).toBe(1);
    expect(otherValues[30]).toBe(1);
  });
});
