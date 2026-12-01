import React, { useMemo, useState } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2, TimeRange } from '@grafana/data';
import { Alert, Button, LoadingPlaceholder, Switch, Tooltip, useStyles2 } from '@grafana/ui';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { PlanDiffView } from './PlanDiffView';
import { QueryPlanShapeGroup, QueryPlanSummary } from './types';
import { formatDurationMs } from '../../utils/sqlHelpers';
import { resolveTimeRange } from '../../utils/urlState';

const getStyles = (theme: GrafanaTheme2) => ({
  section: css`
    margin-bottom: ${theme.spacing(2)};
  `,
  card: css`
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1.5)};
    margin-bottom: ${theme.spacing(2)};
  `,
  header: css`
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(1)};
  `,
  flex: css`
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
  `,
  dot: css`
    width: 10px;
    height: 10px;
    border-radius: 50%;
    display: inline-block;
    flex-shrink: 0;
  `,
  swimlaneRow: css`
    display: grid;
    grid-template-columns: 165px minmax(0, 1fr) 110px;
    align-items: center;
    gap: ${theme.spacing(1)};
    padding: 4px 6px;
    border-radius: 4px;
    cursor: pointer;
    &:hover {
      background: ${theme.colors.action.hover};
    }
  `,
  swimlaneSelected: css`
    background: ${theme.colors.primary.transparent};
  `,
  swimlaneTrack: css`
    position: relative;
    height: 14px;
    background: ${theme.colors.background.canvas};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: 3px;
    overflow: hidden;
  `,
  swimlaneSeg: css`
    position: absolute;
    top: 2px;
    bottom: 2px;
    border-radius: 2px;
    min-width: 6px;
  `,
  tableWrap: css`
    overflow-x: auto;
  `,
  table: css`
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
    th {
      text-align: left;
      padding: 6px 8px;
      font-size: 11px;
      text-transform: uppercase;
      color: ${theme.colors.text.secondary};
      border-bottom: 1px solid ${theme.colors.border.weak};
      white-space: nowrap;
    }
    td {
      padding: 7px 8px;
      border-bottom: 1px solid ${theme.colors.border.weak};
      vertical-align: middle;
    }
  `,
  num: css`
    text-align: right;
    font-family: ${theme.typography.fontFamilyMonospace};
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  `,
  mono: css`
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
  `,
  truncatedId: css`
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
    display: inline-block;
    max-width: 145px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  `,
  abBtn: css`
    padding: 2px 7px;
    border-radius: 4px;
    border: 1px solid ${theme.colors.border.medium};
    background: ${theme.colors.background.primary};
    color: ${theme.colors.text.secondary};
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
    font-weight: 600;
    cursor: pointer;
    margin-right: 4px;
  `,
  abBtnA: css`
    background: ${theme.colors.success.transparent};
    border-color: ${theme.colors.success.border};
    color: ${theme.colors.success.text};
  `,
  abBtnB: css`
    background: ${theme.colors.error.transparent};
    border-color: ${theme.colors.error.border};
    color: ${theme.colors.error.text};
  `,
  subRow: css`
    background: ${theme.colors.background.canvas};
    font-size: 11px;
    color: ${theme.colors.text.secondary};
  `,
  pill: css`
    display: inline-block;
    padding: 1px 6px;
    border-radius: 999px;
    font-size: 10px;
    font-weight: 600;
    margin-right: 4px;
    border: 1px solid ${theme.colors.border.medium};
  `,
  pillErr: css`
    background: ${theme.colors.error.transparent};
    color: ${theme.colors.error.text};
    border-color: ${theme.colors.error.border};
  `,
  pillWarn: css`
    background: ${theme.colors.warning.transparent};
    color: ${theme.colors.warning.text};
    border-color: ${theme.colors.warning.border};
  `,
  pillOk: css`
    background: ${theme.colors.success.transparent};
    color: ${theme.colors.success.text};
    border-color: ${theme.colors.success.border};
  `,
});

export const QueryPlansPanel: React.FC<{
  server: string;
  timeRange: TimeRange;
  rawPlans: QueryPlanSummary[];
  shapes: QueryPlanShapeGroup[];
  loading: boolean;
  error: string | null;
  highlightedShapeKey: string | null;
  onHighlightShape: (shapeKey: string | null) => void;
}> = ({ server, timeRange, rawPlans, shapes, loading, error, highlightedShapeKey, onHighlightShape }) => {
  const styles = useStyles2(getStyles);
  const [groupByShape, setGroupByShape] = useState(true);
  const [expandedShapes, setExpandedShapes] = useState<Record<string, boolean>>({});
  const [selectedHandles, setSelectedHandles] = useState<{ key: string; a: string; b: string }>({
    key: '',
    a: '',
    b: '',
  });

  const shapeListKey = useMemo(
    () => shapes.map((s) => `${s.shapeKey}:${s.representativeHandle}`).join('|'),
    [shapes]
  );

  // Default A = fastest/first shape with XML, B = slowest/last shape with XML
  const defaults = useMemo(() => {
    const captured = shapes.filter((s) => s.hasXml && s.representativeHandle);
    const withHandle = shapes.filter((s) => s.representativeHandle);
    const pool = captured.length >= 2 ? captured : withHandle;
    if (pool.length === 0) {
      return { a: '', b: '' };
    }
    if (pool.length === 1) {
      return { a: pool[0].representativeHandle, b: '' };
    }
    return {
      a: pool[0].representativeHandle,
      b: pool[pool.length - 1].representativeHandle,
    };
  }, [shapes]);

  const handleA = selectedHandles.key === shapeListKey ? selectedHandles.a : defaults.a;
  const handleB = selectedHandles.key === shapeListKey ? selectedHandles.b : defaults.b;

  const setA = (h: string) => {
    setSelectedHandles({ key: shapeListKey, a: h, b: h === handleB ? handleA : handleB });
  };
  const setB = (h: string) => {
    setSelectedHandles({ key: shapeListKey, a: h === handleA ? handleB : handleA, b: h });
  };
  const swapAB = () => {
    setSelectedHandles({ key: shapeListKey, a: handleB, b: handleA });
  };

  const shapeByHandle = useMemo(() => {
    const map = new Map<string, QueryPlanShapeGroup>();
    for (const s of shapes) {
      for (const h of s.handles) {
        if (h.plan_handle) {
          map.set(h.plan_handle, s);
        }
      }
      if (s.representativeHandle) {
        map.set(s.representativeHandle, s);
      }
    }
    return map;
  }, [shapes]);

  const rangeBounds = useMemo(() => {
    const resolved = resolveTimeRange(timeRange);
    const startMs = resolved.from.valueOf();
    const endMs = resolved.to.valueOf();
    return { startMs, spanMs: Math.max(1, endMs - startMs) };
  }, [timeRange]);

  const bestCpu = useMemo(() => {
    const positive = shapes.map((s) => s.avgWorkerMs).filter((v) => v > 0);
    return positive.length > 0 ? Math.min(...positive) : 0;
  }, [shapes]);

  const worstCpu = useMemo(() => {
    const positive = shapes.map((s) => s.avgWorkerMs).filter((v) => v > 0);
    return positive.length > 0 ? Math.max(...positive) : 0;
  }, [shapes]);

  const totalExecs = useMemo(() => shapes.reduce((acc, s) => acc + s.executionCount, 0), [shapes]);

  if (loading) {
    return <LoadingPlaceholder text="Loading execution plans..." />;
  }
  if (error) {
    return (
      <Alert title="Failed to load plans for this query" severity="error">
        {error}
      </Alert>
    );
  }
  if (shapes.length === 0) {
    return (
      <Alert title="No Execution Plans Observed Yet" severity="info">
        No plan handles were recorded for this query in the selected time range. Plans appear after active snapshots or
        the next query metrics collection cycle.
      </Alert>
    );
  }

  const cpuSpread = bestCpu > 0 && worstCpu > bestCpu * 1.5 ? worstCpu / bestCpu : 0;

  return (
    <div>
      {shapes.length > 1 && (
        <Alert
          title={`${shapes.length} Distinct Plan Shapes (${rawPlans.length} handles) Observed`}
          severity={cpuSpread >= 3 ? 'error' : 'warning'}
          style={{ marginBottom: 12 }}
        >
          <div className={styles.header} style={{ marginBottom: 0 }}>
            <span>
              {cpuSpread > 0
                ? `Worst plan burns ${cpuSpread.toFixed(1)}× more CPU per execution (${formatDurationMs(bestCpu)} → ${formatDurationMs(worstCpu)}).`
                : 'Multiple execution plan shapes were used in this time window.'}
            </span>
            {defaults.a && defaults.b && (
              <Button
                size="sm"
                variant="secondary"
                fill="outline"
                onClick={() => setSelectedHandles({ key: shapeListKey, a: defaults.a, b: defaults.b })}
              >
                Compare Fastest vs Slowest
              </Button>
            )}
          </div>
        </Alert>
      )}

      {/* Plan Residency Swimlanes */}
      <div className={styles.card}>
        <div className={styles.header}>
          <strong style={{ fontSize: 12 }}>
            Plan Residency Swimlanes (click a shape to isolate chart &amp; filter samples)
          </strong>
          {highlightedShapeKey && (
            <Button size="sm" variant="secondary" fill="text" onClick={() => onHighlightShape(null)}>
              Reset Isolation
            </Button>
          )}
        </div>
        {shapes.map((s) => {
          const firstMs = s.firstSeen ? new Date(s.firstSeen).getTime() : rangeBounds.startMs;
          const lastMs = s.lastSeen ? new Date(s.lastSeen).getTime() : rangeBounds.startMs + rangeBounds.spanMs;
          const leftPct = Math.max(0, Math.min(96, ((firstMs - rangeBounds.startMs) / rangeBounds.spanMs) * 100));
          const rightPct = Math.max(leftPct + 2, Math.min(100, ((lastMs - rangeBounds.startMs) / rangeBounds.spanMs) * 100));
          const isHighlighted = highlightedShapeKey === s.shapeKey;
          const sharePct = totalExecs > 0 ? Math.round((s.executionCount / totalExecs) * 100) : 0;

          return (
            <div
              key={s.shapeKey}
              className={`${styles.swimlaneRow} ${isHighlighted ? styles.swimlaneSelected : ''}`}
              onClick={() => onHighlightShape(isHighlighted ? null : s.shapeKey)}
            >
              <div className={styles.flex} style={{ gap: 6, flexWrap: 'nowrap', minWidth: 0 }}>
                <span className={styles.dot} style={{ background: s.color }} />
                <strong className={styles.mono}>{s.shortLabel}</strong>
                <Tooltip content={s.queryPlanHash || s.representativeHandle || 'legacy'}>
                  <span
                    className={styles.truncatedId}
                    style={{ maxWidth: 110, opacity: 0.75 }}
                    title={s.queryPlanHash || s.representativeHandle || 'legacy'}
                  >
                    {s.queryPlanHash || s.representativeHandle || 'legacy'}
                  </span>
                </Tooltip>
              </div>
              <div className={styles.swimlaneTrack}>
                <div
                  className={styles.swimlaneSeg}
                  style={{ left: `${leftPct}%`, width: `${rightPct - leftPct}%`, background: s.color }}
                />
              </div>
              <div className={styles.num}>
                {s.avgWorkerMs > 0 ? formatDurationMs(s.avgWorkerMs) : `${s.sampleCount} smp`}
                {totalExecs > 0 ? ` · ${sharePct}%` : ''}
              </div>
            </div>
          );
        })}
      </div>

      {/* All-Plans Comparison Matrix */}
      <div className={styles.card}>
        <div className={styles.header}>
          <div className={styles.flex}>
            <strong style={{ fontSize: 13 }}>Observed Plans Matrix</strong>
            <label className={styles.flex} style={{ fontSize: 12, cursor: 'pointer' }}>
              <Switch value={groupByShape} onChange={(e) => setGroupByShape(e.currentTarget.checked)} />
              <span>
                Group by <span className={styles.mono}>query_plan_hash</span> ({rawPlans.length} handles → {shapes.length} shapes)
              </span>
            </label>
          </div>
        </div>

        <div className={styles.tableWrap}>
          <table className={styles.table}>
            <thead>
              <tr>
                <th>Diff</th>
                <th>Plan Shape / Handle</th>
                <th className={styles.num}>Execs / Samples</th>
                <th className={styles.num}>Avg CPU</th>
                <th className={styles.num}>Avg Reads</th>
                <th className={styles.num}>Avg Grant</th>
                <th className={styles.num}>Spills</th>
                <th>Plan Status &amp; Issues</th>
              </tr>
            </thead>
            <tbody>
              {groupByShape
                ? shapes.map((s) => {
                    const expanded = Boolean(expandedShapes[s.shapeKey]);
                    const isA = Boolean(s.representativeHandle && handleA === s.representativeHandle);
                    const isB = Boolean(s.representativeHandle && handleB === s.representativeHandle);
                    const mult = bestCpu > 0 && s.avgWorkerMs > bestCpu * 1.2 ? s.avgWorkerMs / bestCpu : 0;

                    return (
                      <React.Fragment key={s.shapeKey}>
                        <tr>
                          <td style={{ whiteSpace: 'nowrap' }}>
                            <button
                              type="button"
                              className={`${styles.abBtn} ${isA ? styles.abBtnA : ''}`}
                              disabled={!s.representativeHandle}
                              onClick={() => setA(s.representativeHandle)}
                            >
                              A
                            </button>
                            <button
                              type="button"
                              className={`${styles.abBtn} ${isB ? styles.abBtnB : ''}`}
                              disabled={!s.representativeHandle}
                              onClick={() => setB(s.representativeHandle)}
                            >
                              B
                            </button>
                          </td>
                          <td>
                            <div className={styles.flex} style={{ gap: 6 }}>
                              <span className={styles.dot} style={{ background: s.color }} />
                              <strong className={styles.mono}>{s.shortLabel}</strong>
                              <Tooltip content={s.queryPlanHash || s.representativeHandle || 'legacy'}>
                                <span
                                  className={styles.truncatedId}
                                  title={s.queryPlanHash || s.representativeHandle || 'legacy'}
                                >
                                  {s.queryPlanHash || s.representativeHandle || 'legacy'}
                                </span>
                              </Tooltip>
                              {s.handles.length > 1 && (
                                <Button
                                  size="sm"
                                  variant="secondary"
                                  fill="text"
                                  onClick={() =>
                                    setExpandedShapes((prev) => ({ ...prev, [s.shapeKey]: !prev[s.shapeKey] }))
                                  }
                                >
                                  {expanded ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                                  <span>{s.handles.length} handles</span>
                                </Button>
                              )}
                            </div>
                          </td>
                          <td className={styles.num}>
                            {s.executionCount.toLocaleString()} / {s.sampleCount}
                          </td>
                          <td className={styles.num}>
                            {s.avgWorkerMs > 0 ? formatDurationMs(s.avgWorkerMs) : '—'}
                            {mult > 0 && (
                              <span className={`${styles.pill} ${mult >= 5 ? styles.pillErr : styles.pillWarn}`} style={{ marginLeft: 6 }}>
                                {mult.toFixed(1)}×
                              </span>
                            )}
                          </td>
                          <td className={styles.num}>{Math.round(s.avgLogicalReads).toLocaleString()}</td>
                          <td className={styles.num}>{Math.round(s.avgGrantKb).toLocaleString()} KB</td>
                          <td className={styles.num}>{s.totalSpills.toLocaleString()}</td>
                          <td>
                            {!s.hasXml && <span className={styles.pill}>XML Pending</span>}
                            {s.missingIndexes > 0 && (
                              <span className={`${styles.pill} ${styles.pillWarn}`}>
                                Missing Index ({s.missingIndexes})
                              </span>
                            )}
                            {s.implicitConversions > 0 && (
                              <span className={`${styles.pill} ${styles.pillErr}`}>
                                Implicit Convert ({s.implicitConversions})
                              </span>
                            )}
                            {s.totalSpills > 0 && <span className={`${styles.pill} ${styles.pillErr}`}>TempDB Spill</span>}
                            {s.hasXml && !s.hasProblems && s.totalSpills === 0 && (
                              <span className={`${styles.pill} ${styles.pillOk}`}>Clean</span>
                            )}
                          </td>
                        </tr>
                        {expanded &&
                          s.handles.map((h) => (
                            <tr key={h.plan_handle || `${s.shapeKey}-sub`} className={styles.subRow}>
                              <td>
                                {h.plan_handle && (
                                  <>
                                    <button
                                      type="button"
                                      className={`${styles.abBtn} ${handleA === h.plan_handle ? styles.abBtnA : ''}`}
                                      onClick={() => setA(h.plan_handle)}
                                    >
                                      A
                                    </button>
                                    <button
                                      type="button"
                                      className={`${styles.abBtn} ${handleB === h.plan_handle ? styles.abBtnB : ''}`}
                                      onClick={() => setB(h.plan_handle)}
                                    >
                                      B
                                    </button>
                                  </>
                                )}
                              </td>
                              <td className={styles.mono}>
                                ↳{' '}
                                <Tooltip content={h.plan_handle || 'legacy'}>
                                  <span className={styles.truncatedId} style={{ maxWidth: 200 }} title={h.plan_handle || 'legacy'}>
                                    {h.plan_handle || 'legacy'}
                                  </span>
                                </Tooltip>
                              </td>
                              <td className={styles.num}>
                                {h.execution_count.toLocaleString()} / {h.sample_count}
                              </td>
                              <td className={styles.num}>{h.avg_worker_ms > 0 ? formatDurationMs(h.avg_worker_ms) : '—'}</td>
                              <td className={styles.num}>{Math.round(h.avg_logical_reads).toLocaleString()}</td>
                              <td className={styles.num}>{Math.round(h.avg_grant_kb).toLocaleString()} KB</td>
                              <td className={styles.num}>{h.total_spills.toLocaleString()}</td>
                              <td className={styles.mono}>
                                {h.first_seen ? new Date(h.first_seen).toLocaleTimeString() : '—'} →{' '}
                                {h.last_seen ? new Date(h.last_seen).toLocaleTimeString() : '—'}
                              </td>
                            </tr>
                          ))}
                      </React.Fragment>
                    );
                  })
                : rawPlans.map((h, idx) => {
                    const parent = shapeByHandle.get(h.plan_handle);
                    return (
                      <tr key={h.plan_handle || `raw-${idx}`}>
                        <td style={{ whiteSpace: 'nowrap' }}>
                          <button
                            type="button"
                            className={`${styles.abBtn} ${handleA === h.plan_handle ? styles.abBtnA : ''}`}
                            disabled={!h.plan_handle}
                            onClick={() => setA(h.plan_handle)}
                          >
                            A
                          </button>
                          <button
                            type="button"
                            className={`${styles.abBtn} ${handleB === h.plan_handle ? styles.abBtnB : ''}`}
                            disabled={!h.plan_handle}
                            onClick={() => setB(h.plan_handle)}
                          >
                            B
                          </button>
                        </td>
                        <td className={styles.mono}>
                          <div className={styles.flex} style={{ gap: 6, flexWrap: 'nowrap' }}>
                            {parent && <span className={styles.dot} style={{ background: parent.color }} />}
                            <Tooltip content={h.plan_handle || 'legacy'}>
                              <span className={styles.truncatedId} style={{ maxWidth: 180 }} title={h.plan_handle || 'legacy'}>
                                {h.plan_handle || 'legacy'}
                              </span>
                            </Tooltip>
                            <span style={{ opacity: 0.7 }}>({parent?.shortLabel || 'legacy'})</span>
                          </div>
                        </td>
                        <td className={styles.num}>
                          {h.execution_count.toLocaleString()} / {h.sample_count}
                        </td>
                        <td className={styles.num}>{h.avg_worker_ms > 0 ? formatDurationMs(h.avg_worker_ms) : '—'}</td>
                        <td className={styles.num}>{Math.round(h.avg_logical_reads).toLocaleString()}</td>
                        <td className={styles.num}>{Math.round(h.avg_grant_kb).toLocaleString()} KB</td>
                        <td className={styles.num}>{h.total_spills.toLocaleString()}</td>
                        <td>{h.has_xml ? 'XML Captured' : 'XML Pending'}</td>
                      </tr>
                    );
                  })}
            </tbody>
          </table>
        </div>
      </div>

      {/* Lazy-Loaded Execution Plan Viewer / A vs B Diff */}
      <PlanDiffView
        server={server}
        handleA={handleA}
        handleB={handleB}
        shapeA={shapeByHandle.get(handleA)}
        shapeB={shapeByHandle.get(handleB)}
        onSwap={swapAB}
      />
    </div>
  );
};
