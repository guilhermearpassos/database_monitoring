import React, { useMemo } from 'react';
import { css } from '@emotion/css';
import {
  DataFrame,
  EventBusSrv,
  FieldType,
  GrafanaTheme2,
  LoadingState,
  MutableDataFrame,
  TimeRange,
} from '@grafana/data';
import { GraphDrawStyle } from '@grafana/schema';
import { Card, LoadingPlaceholder, useStyles2, useTheme2 } from '@grafana/ui';
import { DeadlockItem, DeadlockTimelineBucket } from './types';
import { MyGraph } from '../../pages/graph';

const getStyles = (theme: GrafanaTheme2) => ({
  chartContainer: css`
    height: 240px;
    width: 100%;
  `,
  emptyChart: css`
    display: flex;
    align-items: center;
    justify-content: center;
    height: 100%;
    color: ${theme.colors.text.secondary};
  `,
  hint: css`
    font-size: ${theme.typography.bodySmall.fontSize};
    color: ${theme.colors.text.secondary};
  `,
});

const PATTERN_SERIES_META: Array<{ key: string; label: string }> = [
  { key: 'reverse_order', label: 'Reverse-Order Cycle' },
  { key: 'bookmark_lookup', label: 'Bookmark Lookup' },
  { key: 'lock_upgrade', label: 'Lock Upgrade (S→X)' },
  { key: 'parallel_exchange', label: 'Parallelism Exchange' },
  { key: 'other', label: 'Other Lock Cycle' },
];

function chooseBucketIntervalMs(spanMs: number): number {
  const MAX_POINTS = 1000;
  let intervalMs: number;
  if (spanMs <= 15 * 60_000) {
    intervalMs = 10_000; // 10s
  } else if (spanMs <= 2 * 3_600_000) {
    intervalMs = 60_000; // 1m
  } else if (spanMs <= 12 * 3_600_000) {
    intervalMs = 5 * 60_000; // 5m
  } else if (spanMs <= 48 * 3_600_000) {
    intervalMs = 15 * 60_000; // 15m
  } else if (spanMs <= 7 * 86_400_000) {
    intervalMs = 3_600_000; // 1h
  } else {
    intervalMs = 6 * 3_600_000; // 6h
  }
  return Math.max(intervalMs, Math.ceil(spanMs / Math.max(1, MAX_POINTS - 1)));
}

export function buildDeadlocksDataFrame(deadlocks: DeadlockItem[], timeRange: TimeRange): DataFrame[] {
  if (deadlocks.length === 0) {
    return [];
  }
  const buckets: DeadlockTimelineBucket[] = deadlocks.map((dl) => ({
    timestamp: dl.timestamp,
    pattern: dl.diagnosis?.pattern || '',
    count: 1,
  }));
  return buildDeadlocksTimelineDataFrame(buckets, timeRange);
}

export function buildDeadlocksTimelineDataFrame(
  buckets: DeadlockTimelineBucket[],
  timeRange: TimeRange
): DataFrame[] {
  if (buckets.length === 0) {
    return [];
  }
  const fromMs = timeRange.from.valueOf();
  const toMs = timeRange.to.valueOf();
  const spanMs = Math.max(60_000, toMs - fromMs);
  const intervalMs = chooseBucketIntervalMs(spanMs);
  const points = Math.min(1000, Math.max(1, Math.floor(spanMs / intervalMs) + 1));

  const times: number[] = [];
  for (let i = 0; i < points; i++) {
    times.push(fromMs + i * intervalMs);
  }

  const seriesByPattern = new Map<string, number[]>();
  for (const b of buckets) {
    const tsMs = new Date(b.timestamp).getTime();
    if (!Number.isFinite(tsMs) || tsMs < fromMs - intervalMs || tsMs > toMs) {
      continue;
    }
    const idx = Math.max(0, Math.min(points - 1, Math.floor((tsMs - fromMs) / intervalMs)));
    if (!Number.isFinite(idx) || idx < 0 || idx >= points) {
      continue;
    }
    const rawPattern = b.pattern || '';
    const match = PATTERN_SERIES_META.find((m) => m.key === rawPattern);
    const label = match ? match.label : 'Other Lock Cycle';
    let arr = seriesByPattern.get(label);
    if (!arr) {
      arr = new Array<number>(points).fill(0);
      seriesByPattern.set(label, arr);
    }
    arr[idx] += b.count || 0;
  }

  if (seriesByPattern.size === 0) {
    return [];
  }

  const frame = new MutableDataFrame({
    name: 'Deadlocks Over Time',
    fields: [{ name: 'time', type: FieldType.time, values: times }],
  });

  // Preserve consistent legend/stack ordering across patterns
  for (const meta of PATTERN_SERIES_META) {
    const values = seriesByPattern.get(meta.label);
    if (values) {
      frame.addField({ name: meta.label, type: FieldType.number, values });
    }
  }

  return [frame];
}

export const DeadlocksTimeline: React.FC<{
  deadlocks?: DeadlockItem[];
  buckets?: DeadlockTimelineBucket[];
  timeRange: TimeRange;
  loading?: boolean;
  onTimeRangeChange: (range: TimeRange) => void;
}> = ({ deadlocks, buckets, timeRange, loading = false, onTimeRangeChange }) => {
  const styles = useStyles2(getStyles);
  const theme = useTheme2();
  const eventBus = useMemo(() => new EventBusSrv(), []);

  const frames = useMemo(() => {
    if (buckets !== undefined) {
      return buildDeadlocksTimelineDataFrame(buckets, timeRange);
    }
    return buildDeadlocksDataFrame(deadlocks ?? [], timeRange);
  }, [buckets, deadlocks, timeRange]);

  const seriesColors = useMemo<Record<string, string>>(
    () => ({
      'Reverse-Order Cycle': theme.colors.error.main,
      'Bookmark Lookup': theme.colors.warning.main,
      'Lock Upgrade (S→X)': '#a352cc',
      'Parallelism Exchange': theme.colors.primary.main,
      'Other Lock Cycle': theme.colors.info.main,
    }),
    [theme]
  );

  return (
    <Card>
      <Card.Heading>Deadlocks Over Time</Card.Heading>
      <Card.Actions>
        <span className={styles.hint}>Drag to zoom · Click legend to filter</span>
      </Card.Actions>
      <Card.Description>
        <div className={styles.chartContainer}>
          {loading && frames.length === 0 ? (
            <LoadingPlaceholder text="Loading deadlocks chart..." />
          ) : frames.length > 0 ? (
            <MyGraph
              data={frames}
              loadingState={loading ? LoadingState.Loading : LoadingState.Done}
              eventBus={eventBus}
              timeRange={timeRange}
              onTimeRangeChange={onTimeRangeChange}
              height={240}
              drawStyle={GraphDrawStyle.Bars}
              stacked
              unit="short"
              seriesColors={seriesColors}
            />
          ) : (
            <div className={styles.emptyChart}>No deadlocks captured in the selected time range.</div>
          )}
        </div>
      </Card.Description>
    </Card>
  );
};
