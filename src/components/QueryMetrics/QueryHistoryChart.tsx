import React, { useEffect, useMemo, useState } from 'react';
import { css } from '@emotion/css';
import {
  createDataFrame,
  DataFrame,
  EventBusSrv,
  FieldType,
  GrafanaTheme2,
  LoadingState,
  TimeRange,
} from '@grafana/data';
import { GraphDrawStyle } from '@grafana/schema';
import { FetchResponse, getBackendSrv } from '@grafana/runtime';
import {
  Alert,
  Button,
  Combobox,
  ComboboxOption,
  LoadingPlaceholder,
  Switch,
  useStyles2,
} from '@grafana/ui';
import { Observable } from 'rxjs';
import { BarChart3, RefreshCw, RotateCcw } from 'lucide-react';
import { PLAN_SHAPE_COLORS, QueryMetricsSeriesPoint } from './types';
import { MyGraph } from '../../pages/graph';
import { formatDurationMs } from '../../utils/sqlHelpers';
import { extractErrorMessage, resolveTimeRange } from '../../utils/urlState';
import { NavLinkButton } from '../NavLinkButton';

export type HistoryChartMetric =
  | 'execution_count'
  | 'duration_cpu'
  | 'logical_reads'
  | 'physical_writes'
  | 'spills'
  | 'memory_grant';

const CHART_METRIC_OPTIONS: Array<ComboboxOption<HistoryChartMetric>> = [
  { label: 'Executions per Bucket', value: 'execution_count' },
  { label: 'Avg Duration vs Avg CPU (ms)', value: 'duration_cpu' },
  { label: 'Avg Logical Reads', value: 'logical_reads' },
  { label: 'Avg Physical Reads & Writes', value: 'physical_writes' },
  { label: 'TempDB Spills', value: 'spills' },
  { label: 'Memory Grant vs Used (KB)', value: 'memory_grant' },
];

const getStyles = (theme: GrafanaTheme2) => ({
  toolbar: css`
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(1.5)};
  `,
  toolbarLeft: css`
    display: flex;
    align-items: center;
    gap: ${theme.spacing(1)};
    flex-wrap: wrap;
  `,
  kpiStrip: css`
    display: flex;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(1.5)};
  `,
  kpiPill: css`
    padding: ${theme.spacing(0.75, 1.25)};
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    min-width: 110px;
  `,
  kpiLabel: css`
    font-size: 11px;
    color: ${theme.colors.text.secondary};
  `,
  kpiValue: css`
    font-size: ${theme.typography.body.fontSize};
    font-weight: ${theme.typography.fontWeightMedium};
    font-family: ${theme.typography.fontFamilyMonospace};
  `,
});

export function buildQueryHistoryDataFrames(
  points: QueryMetricsSeriesPoint[],
  metric: HistoryChartMetric
): { frames: DataFrame[]; unit: string; drawStyle: GraphDrawStyle } {
  if (points.length === 0) {
    return { frames: [], unit: 'short', drawStyle: GraphDrawStyle.Line };
  }

  const timestamps = points.map((p) => new Date(p.timestamp).getTime());

  switch (metric) {
    case 'duration_cpu':
      return {
        unit: 'ms',
        drawStyle: GraphDrawStyle.Line,
        frames: [
          createDataFrame({
            name: 'duration_cpu',
            fields: [
              { name: 'Time', type: FieldType.time, values: timestamps },
              { name: 'Avg Elapsed (ms)', type: FieldType.number, values: points.map((p) => p.avg_elapsed_ms) },
              { name: 'Avg CPU (ms)', type: FieldType.number, values: points.map((p) => p.avg_worker_ms) },
            ],
          }),
        ],
      };
    case 'logical_reads':
      return {
        unit: 'short',
        drawStyle: GraphDrawStyle.Line,
        frames: [
          createDataFrame({
            name: 'logical_reads',
            fields: [
              { name: 'Time', type: FieldType.time, values: timestamps },
              { name: 'Avg Logical Reads', type: FieldType.number, values: points.map((p) => p.avg_logical_reads) },
            ],
          }),
        ],
      };
    case 'physical_writes':
      return {
        unit: 'short',
        drawStyle: GraphDrawStyle.Line,
        frames: [
          createDataFrame({
            name: 'physical_writes',
            fields: [
              { name: 'Time', type: FieldType.time, values: timestamps },
              { name: 'Avg Physical Reads', type: FieldType.number, values: points.map((p) => p.avg_physical_reads) },
              { name: 'Avg Logical Writes', type: FieldType.number, values: points.map((p) => p.avg_logical_writes) },
            ],
          }),
        ],
      };
    case 'spills':
      return {
        unit: 'short',
        drawStyle: GraphDrawStyle.Bars,
        frames: [
          createDataFrame({
            name: 'spills',
            fields: [
              { name: 'Time', type: FieldType.time, values: timestamps },
              { name: 'Total Spills', type: FieldType.number, values: points.map((p) => p.total_spills) },
            ],
          }),
        ],
      };
    case 'memory_grant':
      return {
        unit: 'deckbytes',
        drawStyle: GraphDrawStyle.Line,
        frames: [
          createDataFrame({
            name: 'memory_grant',
            fields: [
              { name: 'Time', type: FieldType.time, values: timestamps },
              { name: 'Avg Grant (KB)', type: FieldType.number, values: points.map((p) => p.avg_grant_kb) },
              { name: 'Avg Used Grant (KB)', type: FieldType.number, values: points.map((p) => p.avg_used_grant_kb) },
            ],
          }),
        ],
      };
    case 'execution_count':
    default:
      return {
        unit: 'short',
        drawStyle: GraphDrawStyle.Bars,
        frames: [
          createDataFrame({
            name: 'execution_count',
            fields: [
              { name: 'Time', type: FieldType.time, values: timestamps },
              { name: 'Executions', type: FieldType.number, values: points.map((p) => p.execution_count) },
            ],
          }),
        ],
      };
  }
}

export function getSeriesPlanKey(p: QueryMetricsSeriesPoint): string {
  return p.query_plan_hash || p.plan_handle || 'legacy';
}

export function mergeSeriesPointsByTimestamp(points: QueryMetricsSeriesPoint[]): QueryMetricsSeriesPoint[] {
  const byTs = new Map<string, QueryMetricsSeriesPoint>();
  for (const p of points) {
    const cur = byTs.get(p.timestamp);
    if (!cur) {
      byTs.set(p.timestamp, { ...p });
      continue;
    }
    const execs = cur.execution_count + p.execution_count;
    const denom = execs > 0 ? execs : 1;
    const totElapsed = cur.total_elapsed_ms + p.total_elapsed_ms;
    const totWorker = cur.total_worker_ms + p.total_worker_ms;
    const totReads = cur.total_logical_reads + p.total_logical_reads;
    const totSpills = cur.total_spills + p.total_spills;
    const wA = cur.execution_count > 0 ? cur.execution_count : 1;
    const wB = p.execution_count > 0 ? p.execution_count : 1;
    const wTot = wA + wB;

    byTs.set(p.timestamp, {
      timestamp: p.timestamp,
      execution_count: execs,
      total_elapsed_ms: totElapsed,
      avg_elapsed_ms: totElapsed / denom,
      total_worker_ms: totWorker,
      avg_worker_ms: totWorker / denom,
      total_logical_reads: totReads,
      avg_logical_reads: totReads / denom,
      avg_physical_reads: (cur.avg_physical_reads * wA + p.avg_physical_reads * wB) / wTot,
      avg_logical_writes: (cur.avg_logical_writes * wA + p.avg_logical_writes * wB) / wTot,
      avg_rows: (cur.avg_rows * wA + p.avg_rows * wB) / wTot,
      total_spills: totSpills,
      avg_spills: totSpills / denom,
      avg_grant_kb: (cur.avg_grant_kb * wA + p.avg_grant_kb * wB) / wTot,
      avg_used_grant_kb: (cur.avg_used_grant_kb * wA + p.avg_used_grant_kb * wB) / wTot,
    });
  }
  return Array.from(byTs.values()).sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime());
}

export function buildSplitPlanDataFrames(
  points: QueryMetricsSeriesPoint[],
  metric: HistoryChartMetric,
  planLabels: Record<string, string> = {},
  planColors: Record<string, string> = {},
  highlightedPlanKey: string | null = null
): {
  frames: DataFrame[];
  unit: string;
  drawStyle: GraphDrawStyle;
  stacked: boolean;
  seriesColors: Record<string, string>;
} {
  if (points.length === 0) {
    return { frames: [], unit: 'short', drawStyle: GraphDrawStyle.Line, stacked: false, seriesColors: {} };
  }

  const filtered = highlightedPlanKey ? points.filter((p) => getSeriesPlanKey(p) === highlightedPlanKey) : points;
  if (filtered.length === 0) {
    return { frames: [], unit: 'short', drawStyle: GraphDrawStyle.Line, stacked: false, seriesColors: {} };
  }

  const tsSet = Array.from(new Set(filtered.map((p) => p.timestamp))).sort(
    (a, b) => new Date(a).getTime() - new Date(b).getTime()
  );
  const timestamps = tsSet.map((t) => new Date(t).getTime());
  const planKeys = Array.from(new Set(filtered.map((p) => getSeriesPlanKey(p))));

  const lookup = new Map<string, QueryMetricsSeriesPoint>();
  for (const p of filtered) {
    lookup.set(`${p.timestamp}\0${getSeriesPlanKey(p)}`, p);
  }

  const valueFor = (p: QueryMetricsSeriesPoint): number => {
    switch (metric) {
      case 'duration_cpu':
        return p.avg_worker_ms;
      case 'logical_reads':
        return p.avg_logical_reads;
      case 'physical_writes':
        return p.avg_physical_reads;
      case 'spills':
        return p.total_spills;
      case 'memory_grant':
        return p.avg_grant_kb;
      case 'execution_count':
      default:
        return p.execution_count;
    }
  };

  const unit =
    metric === 'duration_cpu' ? 'ms' : metric === 'memory_grant' ? 'deckbytes' : 'short';
  const isBars = metric === 'execution_count' || metric === 'spills';
  const drawStyle = isBars ? GraphDrawStyle.Bars : GraphDrawStyle.Line;

  const seriesColors: Record<string, string> = {};
  const fields: Array<{ name: string; type: FieldType; values: Array<number | null> }> = [
    { name: 'Time', type: FieldType.time, values: timestamps },
  ];

  planKeys.forEach((pk, idx) => {
    const label = planLabels[pk] || pk;
    seriesColors[label] = planColors[pk] || PLAN_SHAPE_COLORS[idx % PLAN_SHAPE_COLORS.length];
    const values = tsSet.map((ts) => {
      const pt = lookup.get(`${ts}\0${pk}`);
      return pt ? valueFor(pt) : null;
    });
    fields.push({ name: label, type: FieldType.number, values });
  });

  return {
    frames: [createDataFrame({ name: `split_${metric}`, fields })],
    unit,
    drawStyle,
    stacked: isBars,
    seriesColors,
  };
}

export const QueryHistoryChart: React.FC<{
  server: string;
  queryHash: string;
  timeRange: TimeRange;
  initialMetric?: HistoryChartMetric;
  height?: number;
  splitByPlan?: boolean;
  highlightedPlanKey?: string | null;
  planColors?: Record<string, string>;
  planLabels?: Record<string, string>;
  showThroughputStrip?: boolean;
  getQueryMetricsUrl?: (queryHash: string) => string;
}> = ({
  server,
  queryHash,
  timeRange,
  initialMetric = 'execution_count',
  height = 260,
  splitByPlan = false,
  highlightedPlanKey = null,
  planColors,
  planLabels,
  showThroughputStrip = false,
  getQueryMetricsUrl,
}) => {
  const styles = useStyles2(getStyles);
  const eventBus = useMemo(() => new EventBusSrv(), []);
  const [selectedMetric, setSelectedMetric] = useState<HistoryChartMetric>(initialMetric);
  const [splitEnabled, setSplitEnabled] = useState<boolean>(splitByPlan);
  const [refreshCounter, setRefreshCounter] = useState(0);
  const resolvedParentRange = useMemo(() => resolveTimeRange(timeRange), [timeRange]);
  const parentRangeKey = `${resolvedParentRange.from.valueOf()}\0${resolvedParentRange.to.valueOf()}`;
  const [zoomState, setZoomState] = useState<{ parentKey: string; range: TimeRange } | null>(null);
  const activeZoomRange = zoomState && zoomState.parentKey === parentRangeKey ? zoomState.range : null;
  const effectiveTimeRange = activeZoomRange ?? timeRange;
  const resolvedRange = useMemo(() => resolveTimeRange(effectiveTimeRange), [effectiveTimeRange]);
  const startIso = resolvedRange.from.toISOString();
  const endIso = resolvedRange.to.toISOString();
  const requestKey =
    server && queryHash
      ? `${server}\0${queryHash}\0${startIso}\0${endIso}\0${splitByPlan ? '1' : '0'}\0${refreshCounter}`
      : '';

  const [seriesState, setSeriesState] = useState<{
    key: string;
    points: QueryMetricsSeriesPoint[];
    error: string | null;
  }>({ key: '', points: [], error: null });

  const points = useMemo(
    () => (requestKey && seriesState.key === requestKey ? seriesState.points : []),
    [requestKey, seriesState]
  );
  const loading = Boolean(requestKey) && seriesState.key !== requestKey;
  const error = requestKey && seriesState.key === requestKey ? seriesState.error : null;

  useEffect(() => {
    if (!requestKey) {
      return;
    }
    let cancelled = false;
    const params = new URLSearchParams({
      server,
      queryHash,
      start: startIso,
      end: endIso,
    });
    if (splitByPlan) {
      params.set('splitByPlan', 'true');
    }
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const response: Observable<FetchResponse<QueryMetricsSeriesPoint[]>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/queryMetricsSeries?${params.toString()}`,
      });
      sub = response.subscribe({
        next: (result) => {
          if (!cancelled) {
            setSeriesState({ key: requestKey, points: result.data || [], error: null });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setSeriesState({
              key: requestKey,
              points: [],
              error: extractErrorMessage(err, 'Failed to load execution history'),
            });
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setSeriesState({
            key: requestKey,
            points: [],
            error: extractErrorMessage(err, 'Failed to load execution history'),
          });
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [server, queryHash, startIso, endIso, splitByPlan, requestKey]);

  const distinctPlanCount = useMemo(() => {
    const set = new Set<string>();
    for (const p of points) {
      if (p.query_plan_hash || p.plan_handle) {
        set.add(getSeriesPlanKey(p));
      }
    }
    return set.size;
  }, [points]);

  const useSplitView = splitByPlan && splitEnabled && distinctPlanCount > 1;

  const summary = useMemo(() => {
    const active = highlightedPlanKey ? points.filter((p) => getSeriesPlanKey(p) === highlightedPlanKey) : points;
    let totalExecs = 0;
    let peakAvgElapsedMs = 0;
    let totalSpills = 0;
    let totalReads = 0;
    for (const p of active) {
      totalExecs += p.execution_count;
      if (p.avg_elapsed_ms > peakAvgElapsedMs) {
        peakAvgElapsedMs = p.avg_elapsed_ms;
      }
      totalSpills += p.total_spills;
      totalReads += p.total_logical_reads;
    }
    return { totalExecs, peakAvgElapsedMs, totalSpills, totalReads };
  }, [points, highlightedPlanKey]);

  const chartConfig = useMemo(() => {
    if (useSplitView) {
      return buildSplitPlanDataFrames(points, selectedMetric, planLabels, planColors, highlightedPlanKey);
    }
    const merged = splitByPlan ? mergeSeriesPointsByTimestamp(points) : points;
    const base = buildQueryHistoryDataFrames(merged, selectedMetric);
    return { ...base, stacked: false, seriesColors: undefined };
  }, [useSplitView, splitByPlan, points, selectedMetric, planLabels, planColors, highlightedPlanKey]);

  const throughputConfig = useMemo(() => {
    if (!showThroughputStrip || selectedMetric === 'execution_count' || points.length === 0) {
      return null;
    }
    if (useSplitView) {
      return buildSplitPlanDataFrames(points, 'execution_count', planLabels, planColors, highlightedPlanKey);
    }
    const merged = splitByPlan ? mergeSeriesPointsByTimestamp(points) : points;
    const base = buildQueryHistoryDataFrames(merged, 'execution_count');
    return { ...base, stacked: false, seriesColors: undefined };
  }, [showThroughputStrip, selectedMetric, points, useSplitView, splitByPlan, planLabels, planColors, highlightedPlanKey]);

  return (
    <div>
      <div className={styles.toolbar}>
        <div className={styles.toolbarLeft}>
          <Combobox<HistoryChartMetric>
            width={30}
            options={CHART_METRIC_OPTIONS}
            value={selectedMetric}
            onChange={(opt) => setSelectedMetric(opt?.value ?? 'execution_count')}
          />
          {splitByPlan && distinctPlanCount > 1 && (
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12, cursor: 'pointer' }}>
              <Switch value={splitEnabled} onChange={(e) => setSplitEnabled(e.currentTarget.checked)} />
              <span>Split by plan ({distinctPlanCount})</span>
            </label>
          )}
          <Button size="sm" variant="secondary" fill="outline" onClick={() => setRefreshCounter((c) => c + 1)} disabled={loading}>
            <RefreshCw size={13} />
          </Button>
          {activeZoomRange && (
            <Button size="sm" variant="secondary" fill="outline" onClick={() => setZoomState(null)}>
              <RotateCcw size={12} />
              <span style={{ marginLeft: 5 }}>Reset zoom</span>
            </Button>
          )}
        </div>

        {getQueryMetricsUrl && queryHash && (
          <NavLinkButton size="sm" variant="secondary" fill="outline" to={getQueryMetricsUrl(queryHash)}>
            <BarChart3 size={13} />
            <span style={{ marginLeft: 6 }}>Open in Query Metrics</span>
          </NavLinkButton>
        )}
      </div>

      {error && (
        <Alert title="Failed to load execution history" severity="error" style={{ marginBottom: 12 }}>
          {error}
        </Alert>
      )}

      {loading ? (
        <LoadingPlaceholder text="Loading execution history..." />
      ) : points.length > 0 ? (
        <>
          <div className={styles.kpiStrip}>
            <div className={styles.kpiPill}>
              <div className={styles.kpiLabel}>Executions</div>
              <div className={styles.kpiValue}>{summary.totalExecs.toLocaleString()}</div>
            </div>
            <div className={styles.kpiPill}>
              <div className={styles.kpiLabel}>Peak Avg Duration</div>
              <div className={styles.kpiValue}>{formatDurationMs(summary.peakAvgElapsedMs)}</div>
            </div>
            <div className={styles.kpiPill}>
              <div className={styles.kpiLabel}>Logical Reads</div>
              <div className={styles.kpiValue}>{summary.totalReads.toLocaleString()}</div>
            </div>
            <div className={styles.kpiPill}>
              <div className={styles.kpiLabel}>TempDB Spills</div>
              <div className={styles.kpiValue} style={{ color: summary.totalSpills > 0 ? '#e02f44' : undefined }}>
                {summary.totalSpills.toLocaleString()}
              </div>
            </div>
          </div>

          <MyGraph
            data={chartConfig.frames}
            loadingState={LoadingState.Done}
            eventBus={eventBus}
            timeRange={effectiveTimeRange}
            onTimeRangeChange={(next) => setZoomState({ parentKey: parentRangeKey, range: next })}
            height={height}
            drawStyle={chartConfig.drawStyle}
            stacked={chartConfig.stacked}
            unit={chartConfig.unit}
            seriesColors={chartConfig.seriesColors}
          />

          {throughputConfig && throughputConfig.frames.length > 0 && (
            <div style={{ marginTop: 10 }}>
              <div className={styles.kpiLabel} style={{ marginBottom: 4 }}>
                Throughput (Executions per Bucket — compare against latency above to spot traffic spike vs plan regression)
              </div>
              <MyGraph
                data={throughputConfig.frames}
                loadingState={LoadingState.Done}
                eventBus={eventBus}
                timeRange={effectiveTimeRange}
                onTimeRangeChange={(next) => setZoomState({ parentKey: parentRangeKey, range: next })}
                height={110}
                drawStyle={throughputConfig.drawStyle}
                stacked={throughputConfig.stacked}
                unit="short"
                seriesColors={throughputConfig.seriesColors}
              />
            </div>
          )}
        </>
      ) : (
        <Alert title="No Execution History Available" severity="info">
          No query metric time-series data was found for this query hash in the selected time range. Make sure the
          Sqlsights agent is running with query metrics collection enabled and wait one collection interval (30s default).
        </Alert>
      )}
    </div>
  );
};
