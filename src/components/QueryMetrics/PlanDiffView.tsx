import React, { useEffect, useMemo, useRef, useState } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2 } from '@grafana/data';
import { FetchResponse, getBackendSrv } from '@grafana/runtime';
import { Alert, Button, LoadingPlaceholder, Switch, Tooltip, useStyles2 } from '@grafana/ui';
import { ArrowLeftRight, Check, Copy, Download } from 'lucide-react';
import { Observable } from 'rxjs';
import { ExecutionPlanViewer, ParsedExecutionPlan, PlanWarning } from '../ExecutionPlanTree/plan';
import { AlignedNodeDiff, diffExecutionPlans, FlatPlanNode, KeyValueDiffRow } from './planDiff';
import { QueryPlanShapeGroup } from './types';
import { buildMissingIndexDDL, copyToClipboard, downloadTextFile, formatDurationMs } from '../../utils/sqlHelpers';
import { extractErrorMessage } from '../../utils/urlState';

type DiffSubTab = 'why' | 'tree' | 'stats' | 'warnings';

const getStyles = (theme: GrafanaTheme2) => ({
  wrapper: css`
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    background: ${theme.colors.background.primary};
    padding: ${theme.spacing(2)};
  `,
  header: css`
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(1.5)};
  `,
  flex: css`
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
  `,
  badgeA: css`
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 2px 8px;
    border-radius: 999px;
    font-size: 11px;
    font-family: ${theme.typography.fontFamilyMonospace};
    font-weight: 600;
    background: ${theme.colors.success.transparent};
    color: ${theme.colors.success.text};
    border: 1px solid ${theme.colors.success.border};
  `,
  badgeB: css`
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 2px 8px;
    border-radius: 999px;
    font-size: 11px;
    font-family: ${theme.typography.fontFamilyMonospace};
    font-weight: 600;
    background: ${theme.colors.error.transparent};
    color: ${theme.colors.error.text};
    border: 1px solid ${theme.colors.error.border};
  `,
  deltaGrid: css`
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(1.5)};
  `,
  deltaBox: css`
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1, 1.25)};
  `,
  deltaLabel: css`
    font-size: 11px;
    color: ${theme.colors.text.secondary};
    text-transform: uppercase;
  `,
  deltaVal: css`
    font-size: 14px;
    font-weight: 600;
    font-family: ${theme.typography.fontFamilyMonospace};
    margin-top: 2px;
  `,
  subtabBar: css`
    display: flex;
    flex-wrap: wrap;
    gap: ${theme.spacing(0.75)};
    margin-bottom: ${theme.spacing(1.5)};
  `,
  paneGrid: css`
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: ${theme.spacing(1.5)};
    @media (max-width: 960px) {
      grid-template-columns: 1fr;
    }
  `,
  pane: css`
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1.5)};
    overflow-x: auto;
  `,
  paneTitle: css`
    font-size: 12px;
    font-weight: 600;
    margin: 0 0 ${theme.spacing(1)} 0;
  `,
  table: css`
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
    th {
      text-align: left;
      padding: 6px 8px;
      color: ${theme.colors.text.secondary};
      font-size: 11px;
      text-transform: uppercase;
      border-bottom: 1px solid ${theme.colors.border.weak};
    }
    td {
      padding: 6px 8px;
      border-bottom: 1px solid ${theme.colors.border.weak};
      vertical-align: top;
      word-break: break-word;
    }
  `,
  changedRow: css`
    background: ${theme.colors.warning.transparent};
  `,
  mono: css`
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
  `,
  truncatedId: css`
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
    display: inline-block;
    max-width: 150px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  `,
  valA: css`
    color: ${theme.colors.success.text};
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
    font-weight: 600;
  `,
  valB: css`
    color: ${theme.colors.error.text};
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
    font-weight: 600;
  `,
  nodeCard: css`
    border: 1px solid ${theme.colors.border.weak};
    border-left: 3px solid ${theme.colors.border.medium};
    border-radius: ${theme.shape.radius.default};
    background: ${theme.colors.background.primary};
    padding: 8px 10px;
    margin-bottom: 6px;
    cursor: pointer;
    &:hover {
      border-color: ${theme.colors.primary.border};
    }
  `,
  nodeWorse: css`
    border-left-color: ${theme.colors.error.main};
    background: ${theme.colors.error.transparent};
  `,
  nodeBetter: css`
    border-left-color: ${theme.colors.success.main};
    background: ${theme.colors.success.transparent};
  `,
  nodeChanged: css`
    border-left-color: ${theme.colors.warning.main};
    background: ${theme.colors.warning.transparent};
  `,
  nodeOnly: css`
    border-left-color: ${theme.colors.info.main};
    border-style: dashed;
    border-left-style: solid;
  `,
  nodeSelected: css`
    box-shadow: 0 0 0 2px ${theme.colors.primary.main};
  `,
  pill: css`
    display: inline-block;
    padding: 1px 6px;
    border-radius: 999px;
    font-size: 10px;
    font-family: ${theme.typography.fontFamilyMonospace};
    border: 1px solid ${theme.colors.border.medium};
    background: ${theme.colors.background.secondary};
  `,
  warnBox: css`
    border: 1px solid ${theme.colors.border.weak};
    border-left: 3px solid ${theme.colors.warning.main};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1, 1.25)};
    margin-bottom: ${theme.spacing(1)};
    background: ${theme.colors.background.primary};
  `,
  pre: css`
    margin: 6px 0 0;
    padding: 8px;
    border-radius: 4px;
    background: ${theme.colors.background.canvas};
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
    white-space: pre-wrap;
    word-break: break-word;
  `,
});

interface PlanFetchState {
  key: string;
  plan: ParsedExecutionPlan | null;
  error: string | null;
}

function useLazyExecutionPlan(server: string, planHandle: string, cacheRef: React.MutableRefObject<Map<string, ParsedExecutionPlan>>) {
  const reqKey = server && planHandle ? `${server}\0${planHandle}` : '';
  const cached = reqKey ? cacheRef.current.get(reqKey) ?? null : null;

  const [state, setState] = useState<PlanFetchState>({ key: '', plan: null, error: null });

  useEffect(() => {
    if (!reqKey || cacheRef.current.has(reqKey)) {
      return;
    }
    let cancelled = false;
    const params = new URLSearchParams({
      server,
      planHandle,
      includeRawXml: 'false',
    });
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const obs: Observable<FetchResponse<ParsedExecutionPlan>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/queryExecutionPlan?${params.toString()}`,
      });
      sub = obs.subscribe({
        next: (res) => {
          if (!cancelled && res.data) {
            cacheRef.current.set(reqKey, res.data);
            setState({ key: reqKey, plan: res.data, error: null });
          }
        },
        error: (err) => {
          if (!cancelled) {
            const msg = extractErrorMessage(err, 'Execution plan XML is not captured for this plan handle yet');
            setState({ key: reqKey, plan: null, error: msg });
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setState({ key: reqKey, plan: null, error: extractErrorMessage(err, 'Failed to load execution plan') });
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [server, planHandle, reqKey, cacheRef]);

  const plan = cached ?? (state.key === reqKey ? state.plan : null);
  const error = cached ? null : state.key === reqKey ? state.error : null;
  const loading = Boolean(reqKey) && !cached && state.key !== reqKey;
  return { plan, error, loading };
}

const WarningListPanel: React.FC<{ warnings: PlanWarning[]; label: string }> = ({ warnings, label }) => {
  const styles = useStyles2(getStyles);
  const [copiedIdx, setCopiedIdx] = useState<number | null>(null);

  if (warnings.length === 0) {
    return (
      <Alert title={`No warnings in ${label}`} severity="success">
        No missing index hints or plan-affecting implicit conversions detected.
      </Alert>
    );
  }
  return (
    <div>
      {warnings.map((w, idx) => {
        if (w.missing_index) {
          const ddl = buildMissingIndexDDL(w.missing_index);
          return (
            <div key={idx} className={styles.warnBox}>
              <div className={styles.header} style={{ marginBottom: 4 }}>
                <strong>
                  Missing Index on {w.missing_index.schema}.{w.missing_index.table} (Impact {w.missing_index.impact.toFixed(1)}%)
                </strong>
                <Button
                  size="sm"
                  variant="secondary"
                  fill="outline"
                  onClick={async () => {
                    if (await copyToClipboard(ddl)) {
                      setCopiedIdx(idx);
                      setTimeout(() => setCopiedIdx(null), 1600);
                    }
                  }}
                >
                  {copiedIdx === idx ? <Check size={12} /> : <Copy size={12} />}
                  <span style={{ marginLeft: 4 }}>{copiedIdx === idx ? 'Copied' : 'Copy DDL'}</span>
                </Button>
              </div>
              <pre className={styles.pre}>{ddl}</pre>
            </div>
          );
        }
        if (w.convert) {
          return (
            <div key={idx} className={styles.warnBox}>
              <strong>{w.convert.convert_issue || 'Implicit Conversion'}</strong>
              <pre className={styles.pre}>{w.convert.expression}</pre>
            </div>
          );
        }
        return null;
      })}
    </div>
  );
};

export const PlanDiffView: React.FC<{
  server: string;
  handleA: string;
  handleB: string;
  shapeA?: QueryPlanShapeGroup;
  shapeB?: QueryPlanShapeGroup;
  onSwap: () => void;
}> = ({ server, handleA, handleB, shapeA, shapeB, onSwap }) => {
  const styles = useStyles2(getStyles);
  const cacheRef = useRef<Map<string, ParsedExecutionPlan>>(new Map());
  const [subTab, setSubTab] = useState<DiffSubTab>('why');
  const [treeMode, setTreeMode] = useState<'side' | 'compact'>('side');
  const [onlyChanged, setOnlyChanged] = useState(false);
  const [selectedNodeKey, setSelectedNodeKey] = useState<string>('');
  const [downloadingHandle, setDownloadingHandle] = useState<string | null>(null);

  const isSinglePlan = !handleB || handleA === handleB;
  const fetchA = useLazyExecutionPlan(server, handleA, cacheRef);
  const fetchB = useLazyExecutionPlan(server, isSinglePlan ? '' : handleB, cacheRef);

  const diff = useMemo(() => {
    if (!fetchA.plan || !fetchB.plan) {
      return null;
    }
    return diffExecutionPlans(fetchA.plan, fetchB.plan);
  }, [fetchA.plan, fetchB.plan]);

  const activeNodeDiff: AlignedNodeDiff | undefined = useMemo(() => {
    if (!diff || diff.alignedNodes.length === 0) {
      return undefined;
    }
    return (
      diff.alignedNodes.find((n) => n.key === selectedNodeKey) ??
      diff.alignedNodes.find((n) => n.status !== 'same') ??
      diff.alignedNodes[0]
    );
  }, [diff, selectedNodeKey]);

  const handleDownloadXml = (planHandle: string) => {
    if (!server || !planHandle) {
      return;
    }
    setDownloadingHandle(planHandle);
    const params = new URLSearchParams({ server, planHandle, includeRawXml: 'true' });
    getBackendSrv()
      .fetch<ParsedExecutionPlan>({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/queryExecutionPlan?${params.toString()}`,
      })
      .subscribe({
        next: (res) => {
          setDownloadingHandle(null);
          const xml = res.data?.plan?.xml_plan;
          if (xml) {
            const safe = planHandle.replace(/[^a-zA-Z0-9_-]/g, '').slice(0, 16);
            downloadTextFile(`sqlsights-${safe}.sqlplan`, xml, 'application/xml;charset=utf-8');
          }
        },
        error: () => setDownloadingHandle(null),
      });
  };

  if (!handleA) {
    return (
      <Alert title="No captured execution plan handle" severity="info">
        This query has not been linked to a captured Showplan handle yet in the selected time range.
      </Alert>
    );
  }

  const renderSinglePlanDetails = (plan: ParsedExecutionPlan) => (
    <>
      {plan.compile_context && (
        <div className={styles.pane} style={{ marginBottom: 12 }}>
          <h4 className={styles.paneTitle}>Compile Context (Parameters, SET Options &amp; Memory)</h4>
          <div className={styles.deltaGrid} style={{ marginBottom: 0 }}>
            <div className={styles.deltaBox}>
              <div className={styles.deltaLabel}>QueryPlanHash</div>
              <div className={styles.deltaVal}>{plan.compile_context.query_plan_hash || '—'}</div>
            </div>
            <div className={styles.deltaBox}>
              <div className={styles.deltaLabel}>Optimization / Abort</div>
              <div className={styles.deltaVal}>
                {plan.compile_context.optimization_level || '—'}
                {plan.compile_context.early_abort_reason
                  ? ` (${plan.compile_context.early_abort_reason})`
                  : ''}
              </div>
            </div>
            <div className={styles.deltaBox}>
              <div className={styles.deltaLabel}>DOP / Compile</div>
              <div className={styles.deltaVal}>
                DOP {plan.compile_context.degree_of_parallelism || 1} ·{' '}
                {plan.compile_context.compile_time_ms ?? 0} ms
              </div>
            </div>
            {(plan.compile_context.parameters?.length ?? 0) > 0 && (
              <div className={styles.deltaBox}>
                <div className={styles.deltaLabel}>Compiled Params</div>
                <div className={styles.mono}>
                  {plan.compile_context.parameters?.map((p) => `${p.name}=${p.compiled_value}`).join(', ')}
                </div>
              </div>
            )}
          </div>
        </div>
      )}
      <ExecutionPlanViewer executionPlan={plan} />
    </>
  );

  // Single-plan mode: render full ExecutionPlanViewer + CompileContext cleanly
  if (isSinglePlan) {
    return (
      <div className={styles.wrapper}>
        <div className={styles.header}>
          <div className={styles.flex}>
            <strong>Execution Plan</strong>
            <Tooltip content={handleA}>
              <span className={styles.badgeA} title={handleA}>
                <span>{shapeA?.shortLabel || 'Plan'}:</span>
                <span className={styles.truncatedId} style={{ maxWidth: 180 }}>
                  {handleA}
                </span>
              </span>
            </Tooltip>
          </div>
          <Button
            size="sm"
            variant="secondary"
            fill="outline"
            disabled={downloadingHandle === handleA}
            onClick={() => handleDownloadXml(handleA)}
          >
            <Download size={12} />
            <span style={{ marginLeft: 5 }}>{downloadingHandle === handleA ? 'Downloading...' : 'Download .sqlplan'}</span>
          </Button>
        </div>

        {fetchA.loading ? (
          <LoadingPlaceholder text="Loading execution plan..." />
        ) : fetchA.error ? (
          <Alert title="Execution Plan Not Captured Yet" severity="info">
            {fetchA.error}
          </Alert>
        ) : fetchA.plan ? (
          renderSinglePlanDetails(fetchA.plan)
        ) : null}
      </div>
    );
  }

  const labelA = shapeA ? `${shapeA.shortLabel} (${handleA})` : handleA;
  const labelB = shapeB ? `${shapeB.shortLabel} (${handleB})` : handleB;

  const renderKVTable = (rows: KeyValueDiffRow[], emptyMsg: string) => {
    if (rows.length === 0) {
      return <div style={{ fontSize: 12, opacity: 0.7 }}>{emptyMsg}</div>;
    }
    return (
      <table className={styles.table}>
        <thead>
          <tr>
            <th>Property</th>
            <th>Plan A ({shapeA?.shortLabel || 'A'})</th>
            <th>Plan B ({shapeB?.shortLabel || 'B'})</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.label} className={r.changed ? styles.changedRow : undefined}>
              <td className={styles.mono}>{r.label}</td>
              <td className={r.changed ? styles.valA : styles.mono}>{r.valueA}</td>
              <td className={r.changed ? styles.valB : styles.mono}>{r.valueB}</td>
            </tr>
          ))}
        </tbody>
      </table>
    );
  };

  const renderNodeCard = (flat: FlatPlanNode, aligned: AlignedNodeDiff, side: 'A' | 'B') => {
    let statusClass = '';
    if (aligned.status === 'only_a' || aligned.status === 'only_b') {
      statusClass = styles.nodeOnly;
    } else if (aligned.status === 'worse') {
      statusClass = side === 'B' ? styles.nodeWorse : styles.nodeBetter;
    } else if (aligned.status === 'better') {
      statusClass = side === 'B' ? styles.nodeBetter : styles.nodeWorse;
    } else if (aligned.status === 'changed') {
      statusClass = styles.nodeChanged;
    }
    const isSel = activeNodeDiff?.key === aligned.key;
    const d = flat.node.details;

    return (
      <div
        key={`${side}-${aligned.key}`}
        className={`${styles.nodeCard} ${statusClass} ${isSel ? styles.nodeSelected : ''}`}
        style={{ marginLeft: Math.min(flat.depth, 4) * 14 }}
        onClick={() => setSelectedNodeKey(aligned.key)}
      >
        <div className={styles.header} style={{ marginBottom: 4 }}>
          <div className={styles.flex}>
            <strong>{flat.physicalOp}</strong>
            {flat.logicalOp && flat.logicalOp !== flat.physicalOp && (
              <span style={{ fontSize: 11, opacity: 0.75 }}>({flat.logicalOp})</span>
            )}
            {flat.node.header?.parallel === '1' || flat.node.header?.parallel === 'true' ? (
              <span className={styles.pill}>Parallel</span>
            ) : null}
          </div>
          <span className={styles.mono}>
            Cost {flat.node.subtree_cost.toFixed(3)} · Est {Math.round(flat.node.estimated_rows).toLocaleString()}
          </span>
        </div>
        <div className={styles.flex}>
          {flat.objectLabel && (
            <span className={styles.pill}>
              {flat.objectLabel}
              {flat.indexLabel ? ` [${flat.indexLabel}]` : ''}
            </span>
          )}
          {d?.is_lookup && <span className={styles.pill}>Key Lookup</span>}
          {d?.estimate_rows_read && d.estimate_rows_read > flat.node.estimated_rows ? (
            <span className={styles.pill}>Rows Read: {Math.round(d.estimate_rows_read).toLocaleString()}</span>
          ) : null}
          {flat.warnings.map((w) => (
            <span key={w} className={styles.badgeB}>
              {w}
            </span>
          ))}
        </div>
        {(d?.seek_predicates?.length ?? 0) > 0 && (
          <div className={styles.mono} style={{ marginTop: 4 }}>
            Seek: {d?.seek_predicates?.join(' AND ')}
          </div>
        )}
        {d?.predicate && (
          <div className={styles.mono} style={{ marginTop: 2 }}>
            Predicate: {d.predicate}
          </div>
        )}
        {(d?.order_by?.length ?? 0) > 0 && (
          <div className={styles.mono} style={{ marginTop: 2 }}>
            Order By: {d?.order_by?.join(', ')}
          </div>
        )}
      </div>
    );
  };

  const ratioStr = (aVal: number, bVal: number) => {
    if (aVal <= 0) {
      return bVal > 0 ? 'new' : '—';
    }
    return `${(bVal / aVal).toFixed(1)}×`;
  };

  return (
    <div className={styles.wrapper}>
      <div className={styles.header}>
        <div className={styles.flex}>
          <strong>Plan Diff</strong>
          <Tooltip content={handleA}>
            <span className={styles.badgeA} title={handleA}>
              <span>A: {shapeA?.shortLabel || 'Plan'}</span>
              <span className={styles.truncatedId} style={{ maxWidth: 130 }}>
                {handleA}
              </span>
            </span>
          </Tooltip>
          <span style={{ opacity: 0.7 }}>vs</span>
          <Tooltip content={handleB}>
            <span className={styles.badgeB} title={handleB}>
              <span>B: {shapeB?.shortLabel || 'Plan'}</span>
              <span className={styles.truncatedId} style={{ maxWidth: 130 }}>
                {handleB}
              </span>
            </span>
          </Tooltip>
          <Button size="sm" variant="secondary" fill="outline" onClick={onSwap}>
            <ArrowLeftRight size={12} />
            <span style={{ marginLeft: 4 }}>Swap</span>
          </Button>
        </div>
        <div className={styles.flex}>
          <Button
            size="sm"
            variant="secondary"
            fill="outline"
            disabled={downloadingHandle === handleA}
            onClick={() => handleDownloadXml(handleA)}
          >
            <Download size={12} />
            <span style={{ marginLeft: 4 }}>.sqlplan A</span>
          </Button>
          <Button
            size="sm"
            variant="secondary"
            fill="outline"
            disabled={downloadingHandle === handleB}
            onClick={() => handleDownloadXml(handleB)}
          >
            <Download size={12} />
            <span style={{ marginLeft: 4 }}>.sqlplan B</span>
          </Button>
        </div>
      </div>

      {shapeA && shapeB && (
        <div className={styles.deltaGrid}>
          <div className={styles.deltaBox}>
            <div className={styles.deltaLabel}>Avg CPU (A → B)</div>
            <div className={styles.deltaVal}>
              {formatDurationMs(shapeA.avgWorkerMs)} → {formatDurationMs(shapeB.avgWorkerMs)} (
              {ratioStr(shapeA.avgWorkerMs, shapeB.avgWorkerMs)})
            </div>
          </div>
          <div className={styles.deltaBox}>
            <div className={styles.deltaLabel}>Avg Logical Reads</div>
            <div className={styles.deltaVal}>
              {Math.round(shapeA.avgLogicalReads).toLocaleString()} → {Math.round(shapeB.avgLogicalReads).toLocaleString()}{' '}
              ({ratioStr(shapeA.avgLogicalReads, shapeB.avgLogicalReads)})
            </div>
          </div>
          <div className={styles.deltaBox}>
            <div className={styles.deltaLabel}>Avg Memory Grant</div>
            <div className={styles.deltaVal}>
              {Math.round(shapeA.avgGrantKb).toLocaleString()} → {Math.round(shapeB.avgGrantKb).toLocaleString()} KB
            </div>
          </div>
          <div className={styles.deltaBox}>
            <div className={styles.deltaLabel}>TempDB Spills</div>
            <div className={styles.deltaVal}>
              {shapeA.totalSpills.toLocaleString()} → {shapeB.totalSpills.toLocaleString()}
            </div>
          </div>
        </div>
      )}

      {fetchA.loading || fetchB.loading ? (
        <LoadingPlaceholder text="Loading execution plans for comparison..." />
      ) : fetchA.error && fetchB.error ? (
        <Alert title="Cannot Compare Plans" severity="info">
          <div>
            Plan A (<span className={styles.mono}>{handleA}</span>): {fetchA.error}
          </div>
          <div>
            Plan B (<span className={styles.mono}>{handleB}</span>): {fetchB.error}
          </div>
        </Alert>
      ) : fetchA.error && fetchB.plan ? (
        <div>
          <Alert
            title={`Plan A (${shapeA?.shortLabel || 'A'}) is not available — viewing Plan B (${shapeB?.shortLabel || 'B'})`}
            severity="info"
            style={{ marginBottom: 12 }}
          >
            Plan A (<span className={styles.mono}>{handleA}</span>): {fetchA.error}
          </Alert>
          {renderSinglePlanDetails(fetchB.plan)}
        </div>
      ) : fetchB.error && fetchA.plan ? (
        <div>
          <Alert
            title={`Plan B (${shapeB?.shortLabel || 'B'}) is not available — viewing Plan A (${shapeA?.shortLabel || 'A'})`}
            severity="info"
            style={{ marginBottom: 12 }}
          >
            Plan B (<span className={styles.mono}>{handleB}</span>): {fetchB.error}
          </Alert>
          {renderSinglePlanDetails(fetchA.plan)}
        </div>
      ) : diff && fetchA.plan && fetchB.plan ? (
        <>
          <div className={styles.subtabBar}>
            <Button
              size="sm"
              variant={subTab === 'why' ? 'primary' : 'secondary'}
              fill={subTab === 'why' ? 'solid' : 'outline'}
              onClick={() => setSubTab('why')}
            >
              1. Compile Context (Params / SET)
            </Button>
            <Button
              size="sm"
              variant={subTab === 'tree' ? 'primary' : 'secondary'}
              fill={subTab === 'tree' ? 'solid' : 'outline'}
              onClick={() => setSubTab('tree')}
            >
              2. Operator Tree Diff ({diff.changedNodeCount} changed)
            </Button>
            <Button
              size="sm"
              variant={subTab === 'stats' ? 'primary' : 'secondary'}
              fill={subTab === 'stats' ? 'solid' : 'outline'}
              onClick={() => setSubTab('stats')}
            >
              3. Statistics Usage ({diff.statsDiffs.length})
            </Button>
            <Button
              size="sm"
              variant={subTab === 'warnings' ? 'primary' : 'secondary'}
              fill={subTab === 'warnings' ? 'solid' : 'outline'}
              onClick={() => setSubTab('warnings')}
            >
              4. Warnings &amp; Missing Indexes ({fetchA.plan.warnings.length + fetchB.plan.warnings.length})
            </Button>
          </div>

          {subTab === 'why' && (
            <div>
              <div className={styles.paneGrid} style={{ marginBottom: 12 }}>
                <div className={styles.pane}>
                  <h4 className={styles.paneTitle}>Compiled Parameter Values (&lt;ParameterList&gt;)</h4>
                  {renderKVTable(diff.parameterDiffs, 'No compile-time parameters captured in Showplan XML.')}
                </div>
                <div className={styles.pane}>
                  <h4 className={styles.paneTitle}>Session SET Options (&lt;StatementSetOptions&gt;)</h4>
                  {renderKVTable(diff.setOptionDiffs, 'No SET options captured in Showplan XML.')}
                </div>
              </div>
              <div className={styles.pane}>
                <h4 className={styles.paneTitle}>Optimizer &amp; Memory Grant Metadata</h4>
                {renderKVTable(diff.metadataDiffs, 'No optimizer metadata available.')}
              </div>
            </div>
          )}

          {subTab === 'tree' && (
            <div>
              <div className={styles.header}>
                <div className={styles.flex}>
                  <Button
                    size="sm"
                    variant={treeMode === 'side' ? 'primary' : 'secondary'}
                    fill="outline"
                    onClick={() => setTreeMode('side')}
                  >
                    Side-by-Side Tree
                  </Button>
                  <Button
                    size="sm"
                    variant={treeMode === 'compact' ? 'primary' : 'secondary'}
                    fill="outline"
                    onClick={() => setTreeMode('compact')}
                  >
                    Compact Summary
                  </Button>
                </div>
                <label className={styles.flex} style={{ fontSize: 12, cursor: 'pointer' }}>
                  <Switch value={onlyChanged} onChange={(e) => setOnlyChanged(e.currentTarget.checked)} />
                  <span>Show only changed operators</span>
                </label>
              </div>

              {treeMode === 'side' ? (
                <div className={styles.paneGrid}>
                  <div className={styles.pane}>
                    <h4 className={styles.paneTitle}>Plan A — {labelA}</h4>
                    {diff.nodesA
                      .filter((n) => {
                        const al = diff.alignedByKey[n.matchKey];
                        return !onlyChanged || (al && al.status !== 'same');
                      })
                      .map((n) => renderNodeCard(n, diff.alignedByKey[n.matchKey], 'A'))}
                  </div>
                  <div className={styles.pane}>
                    <h4 className={styles.paneTitle}>Plan B — {labelB}</h4>
                    {diff.nodesB
                      .filter((n) => {
                        const al = diff.alignedByKey[n.matchKey];
                        return !onlyChanged || (al && al.status !== 'same');
                      })
                      .map((n) => renderNodeCard(n, diff.alignedByKey[n.matchKey], 'B'))}
                  </div>
                </div>
              ) : (
                <div className={styles.pane}>
                  <table className={styles.table}>
                    <thead>
                      <tr>
                        <th>Aligned Step</th>
                        <th>Plan A</th>
                        <th>Plan B</th>
                        <th>Est. Rows (A → B)</th>
                        <th>Plan B Warnings</th>
                      </tr>
                    </thead>
                    <tbody>
                      {diff.alignedNodes
                        .filter((n) => !onlyChanged || n.status !== 'same')
                        .map((n) => (
                          <tr
                            key={n.key}
                            className={n.status !== 'same' ? styles.changedRow : undefined}
                            style={{ cursor: 'pointer' }}
                            onClick={() => setSelectedNodeKey(n.key)}
                          >
                            <td className={styles.mono}>{n.key}</td>
                            <td className={n.status !== 'same' ? styles.valA : styles.mono}>
                              {n.nodeA ? `${n.nodeA.physicalOp}${n.nodeA.indexLabel ? ` [${n.nodeA.indexLabel}]` : ''}` : '— (absent)'}
                            </td>
                            <td className={n.status !== 'same' ? styles.valB : styles.mono}>
                              {n.nodeB ? `${n.nodeB.physicalOp}${n.nodeB.indexLabel ? ` [${n.nodeB.indexLabel}]` : ''}` : '— (absent)'}
                            </td>
                            <td className={styles.mono}>
                              {n.nodeA ? Math.round(n.nodeA.node.estimated_rows).toLocaleString() : '—'} →{' '}
                              {n.nodeB ? Math.round(n.nodeB.node.estimated_rows).toLocaleString() : '—'}
                            </td>
                            <td className={styles.mono}>{n.nodeB?.warnings.join('; ') || '—'}</td>
                          </tr>
                        ))}
                    </tbody>
                  </table>
                </div>
              )}

              {activeNodeDiff && (
                <div className={styles.pane} style={{ marginTop: 12 }}>
                  <h4 className={styles.paneTitle}>
                    Selected Operator Field Diff (<span className={styles.mono}>{activeNodeDiff.key}</span>)
                  </h4>
                  {renderKVTable(
                    [
                      {
                        label: 'Physical / Logical Op',
                        valueA: activeNodeDiff.nodeA
                          ? `${activeNodeDiff.nodeA.physicalOp} (${activeNodeDiff.nodeA.logicalOp || activeNodeDiff.nodeA.physicalOp})`
                          : 'Absent',
                        valueB: activeNodeDiff.nodeB
                          ? `${activeNodeDiff.nodeB.physicalOp} (${activeNodeDiff.nodeB.logicalOp || activeNodeDiff.nodeB.physicalOp})`
                          : 'Absent',
                      },
                      {
                        label: 'Object / Index',
                        valueA: activeNodeDiff.nodeA
                          ? `${activeNodeDiff.nodeA.objectLabel} ${activeNodeDiff.nodeA.indexLabel ? `[${activeNodeDiff.nodeA.indexLabel}]` : ''}`.trim() || '—'
                          : '—',
                        valueB: activeNodeDiff.nodeB
                          ? `${activeNodeDiff.nodeB.objectLabel} ${activeNodeDiff.nodeB.indexLabel ? `[${activeNodeDiff.nodeB.indexLabel}]` : ''}`.trim() || '—'
                          : '—',
                      },
                      {
                        label: 'Seek Predicates',
                        valueA: activeNodeDiff.nodeA?.node.details?.seek_predicates?.join(' AND ') || '—',
                        valueB: activeNodeDiff.nodeB?.node.details?.seek_predicates?.join(' AND ') || '—',
                      },
                      {
                        label: 'Residual Predicate',
                        valueA: activeNodeDiff.nodeA?.node.details?.predicate || '—',
                        valueB: activeNodeDiff.nodeB?.node.details?.predicate || '—',
                      },
                      {
                        label: 'Order By / Hash Keys',
                        valueA:
                          [
                            activeNodeDiff.nodeA?.node.details?.order_by?.join(', '),
                            activeNodeDiff.nodeA?.node.details?.hash_keys?.join(', '),
                          ]
                            .filter(Boolean)
                            .join(' | ') || '—',
                        valueB:
                          [
                            activeNodeDiff.nodeB?.node.details?.order_by?.join(', '),
                            activeNodeDiff.nodeB?.node.details?.hash_keys?.join(', '),
                          ]
                            .filter(Boolean)
                            .join(' | ') || '—',
                      },
                      {
                        label: 'Est. Rows / Rows Read',
                        valueA: activeNodeDiff.nodeA
                          ? `${Math.round(activeNodeDiff.nodeA.node.estimated_rows).toLocaleString()} / ${Math.round(activeNodeDiff.nodeA.node.details?.estimate_rows_read || 0).toLocaleString()}`
                          : '—',
                        valueB: activeNodeDiff.nodeB
                          ? `${Math.round(activeNodeDiff.nodeB.node.estimated_rows).toLocaleString()} / ${Math.round(activeNodeDiff.nodeB.node.details?.estimate_rows_read || 0).toLocaleString()}`
                          : '—',
                      },
                      {
                        label: 'Warnings',
                        valueA: activeNodeDiff.nodeA?.warnings.join('; ') || '—',
                        valueB: activeNodeDiff.nodeB?.warnings.join('; ') || '—',
                      },
                    ].map((r) => ({ ...r, changed: r.valueA !== r.valueB })),
                    ''
                  )}
                </div>
              )}
            </div>
          )}

          {subTab === 'stats' && (
            <div className={styles.pane}>
              {diff.statsDiffs.length === 0 ? (
                <Alert title="No Statistics Usage Info" severity="info">
                  Neither execution plan reported OptimizerStatsUsage entries.
                </Alert>
              ) : (
                <table className={styles.table}>
                  <thead>
                    <tr>
                      <th>Table / Statistic</th>
                      <th>Plan A (Updated · Mods · Sample %)</th>
                      <th>Plan B (Updated · Mods · Sample %)</th>
                    </tr>
                  </thead>
                  <tbody>
                    {diff.statsDiffs.map((row) => (
                      <tr key={row.key} className={row.changed || row.staleInB ? styles.changedRow : undefined}>
                        <td className={styles.mono}>
                          <strong>{row.table}</strong>
                          <div>{row.statB?.statistics || row.statA?.statistics}</div>
                        </td>
                        <td className={styles.mono}>
                          {row.statA
                            ? `${row.statA.last_update || '—'} · ${row.statA.modification_count.toLocaleString()} mods · ${row.statA.sampling_percent.toFixed(1)}%`
                            : '—'}
                        </td>
                        <td className={row.staleInB ? styles.valB : styles.mono}>
                          {row.statB
                            ? `${row.statB.last_update || '—'} · ${row.statB.modification_count.toLocaleString()} mods · ${row.statB.sampling_percent.toFixed(1)}%`
                            : '—'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </div>
          )}

          {subTab === 'warnings' && (
            <div className={styles.paneGrid}>
              <div className={styles.pane}>
                <h4 className={styles.paneTitle}>Plan A Warnings ({fetchA.plan.warnings.length})</h4>
                <WarningListPanel warnings={fetchA.plan.warnings} label={labelA} />
              </div>
              <div className={styles.pane}>
                <h4 className={styles.paneTitle}>Plan B Warnings ({fetchB.plan.warnings.length})</h4>
                <WarningListPanel warnings={fetchB.plan.warnings} label={labelB} />
              </div>
            </div>
          )}
        </>
      ) : null}
    </div>
  );
};
