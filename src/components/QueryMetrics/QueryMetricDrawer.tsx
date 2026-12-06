import React, { useEffect, useMemo, useState } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2, TimeRange } from '@grafana/data';
import { FetchResponse, getBackendSrv } from '@grafana/runtime';
import { Alert, Button, Card, Grid, LoadingPlaceholder, Tab, TabsBar, Tooltip, useStyles2 } from '@grafana/ui';
import { Activity, Check, Copy, ExternalLink, FileSearch, ShieldAlert } from 'lucide-react';
import { Observable } from 'rxjs';
import {
  getMetricIssueMeta,
  groupPlansByShape,
  QueryMetricItem,
  QueryPlansResponse,
  QueryPlanSummary,
} from './types';
import { DeadlockItem, DeadlocksResponse } from '../Deadlocks/types';
import { QueryHistoryChart } from './QueryHistoryChart';
import { QueryPlansPanel } from './QueryPlansPanel';
import { QuerySamplesPanel } from './QuerySamplesPanel';
import { copyToClipboard, formatDurationMs } from '../../utils/sqlHelpers';
import { SqlQueryCard } from '../SqlQueryCard';
import { NavLinkButton } from '../NavLinkButton';
import { extractErrorMessage, resolveTimeRange } from '../../utils/urlState';

export type QueryMetricDrawerTab = 'plans' | 'waits' | 'samples' | 'deadlocks' | 'details';

const getStyles = (theme: GrafanaTheme2) => ({
  headerActions: css`
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(2)};
  `,
  section: css`
    margin-bottom: ${theme.spacing(2)};
  `,
  kpiGrid: css`
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(135px, 1fr));
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(2)};
  `,
  kpiBox: css`
    padding: ${theme.spacing(1, 1.5)};
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
  `,
  metaLabel: css`
    color: ${theme.colors.text.secondary};
    font-size: ${theme.typography.bodySmall.fontSize};
    margin: 0 0 2px 0;
  `,
  metaValue: css`
    color: ${theme.colors.text.primary};
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: ${theme.typography.bodySmall.fontSize};
    word-break: break-all;
    margin: 0;
  `,
  issueList: css`
    display: flex;
    flex-direction: column;
    gap: ${theme.spacing(1)};
  `,
  issueItem: css`
    padding: ${theme.spacing(1, 1.25)};
    border-radius: ${theme.shape.radius.default};
    border: 1px solid ${theme.colors.border.weak};
    background: ${theme.colors.background.secondary};
    font-size: ${theme.typography.bodySmall.fontSize};
  `,
  tabBody: css`
    margin-top: ${theme.spacing(2)};
  `,
  hashBadge: css`
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 3px 8px;
    border-radius: ${theme.shape.radius.default};
    border: 1px solid ${theme.colors.border.medium};
    background: ${theme.colors.background.secondary};
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
    color: ${theme.colors.text.secondary};
  `,
  dlTable: css`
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
      padding: 6px 8px;
      border-bottom: 1px solid ${theme.colors.border.weak};
      vertical-align: middle;
    }
  `,
  dlCard: css`
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1.5)};
    overflow-x: auto;
  `,
});

export const QueryMetricDrawer: React.FC<{
  metric: QueryMetricItem | null;
  queryHash?: string;
  database?: string;
  metricLoading?: boolean;
  server: string;
  timeRange: TimeRange;
  activeTab?: QueryMetricDrawerTab;
  onTabChange?: (tab: QueryMetricDrawerTab) => void;
  navSlot?: React.ReactNode;
  getPlanAnalysisUrl: (item: QueryMetricItem) => string;
  getSnapshotsUrl: (item: QueryMetricItem) => string;
  getSnapshotSampleUrl?: (snapId: string, sampleId: string, tab?: 'overview' | 'blocking') => string;
  getDeadlocksUrl?: (queryHash: string, deadlockId?: string) => string;
}> = ({
  metric,
  queryHash,
  database,
  metricLoading = false,
  server,
  timeRange,
  activeTab: controlledTab,
  onTabChange,
  navSlot,
  getPlanAnalysisUrl,
  getSnapshotsUrl,
  getSnapshotSampleUrl,
  getDeadlocksUrl,
}) => {
  const styles = useStyles2(getStyles);
  const [localTab, setLocalTab] = useState<QueryMetricDrawerTab>('details');
  const activeTab = controlledTab ?? localTab;
  const setActiveTab = (tab: QueryMetricDrawerTab) => {
    setLocalTab(tab);
    onTabChange?.(tab);
  };
  const [highlightedShapeKey, setHighlightedShapeKey] = useState<string | null>(null);
  const [samplePlanFilter, setSamplePlanFilter] = useState<string>('');
  const [copiedHash, setCopiedHash] = useState(false);

  const resolvedQueryHash = metric?.query_hash || queryHash || '';
  const resolvedDatabase = metric?.database || database || '';

  const navMetric = useMemo<QueryMetricItem>(
    () =>
      metric ?? {
        query_hash: resolvedQueryHash,
        text: '',
        database: resolvedDatabase,
        last_execution_time: '',
        last_elapsed_ms: 0,
        execution_count: 0,
        total_elapsed_ms: 0,
        avg_elapsed_ms: 0,
        total_worker_ms: 0,
        avg_worker_ms: 0,
        total_clr_ms: 0,
        total_logical_reads: 0,
        avg_logical_reads: 0,
        total_physical_reads: 0,
        avg_physical_reads: 0,
        total_logical_writes: 0,
        avg_logical_writes: 0,
        total_rows: 0,
        avg_rows: 0,
        total_spills: 0,
        avg_spills: 0,
        total_grant_kb: 0,
        avg_grant_kb: 0,
        avg_used_grant_kb: 0,
        avg_ideal_grant_kb: 0,
        memory_grant_waste_pct: 0,
        avg_dop: 0,
        cpu_share_pct: 0,
        elapsed_share_pct: 0,
        reads_share_pct: 0,
        issue_flags: [],
      },
    [metric, resolvedQueryHash, resolvedDatabase]
  );

  const resolvedRange = useMemo(() => resolveTimeRange(timeRange), [timeRange]);
  const startIso = resolvedRange.from.toISOString();
  const endIso = resolvedRange.to.toISOString();
  const plansReqKey = server && resolvedQueryHash ? `${server}\0${resolvedQueryHash}\0${startIso}\0${endIso}` : '';

  const [plansState, setPlansState] = useState<{
    key: string;
    plans: QueryPlanSummary[];
    error: string | null;
  }>({ key: '', plans: [], error: null });

  useEffect(() => {
    if (!plansReqKey) {
      return;
    }
    let cancelled = false;
    const params = new URLSearchParams({
      server,
      queryHash: resolvedQueryHash,
      start: startIso,
      end: endIso,
    });
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const obs: Observable<FetchResponse<QueryPlansResponse>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/queryPlans?${params.toString()}`,
      });
      sub = obs.subscribe({
        next: (res) => {
          if (!cancelled) {
            setPlansState({ key: plansReqKey, plans: res.data?.plans || [], error: null });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setPlansState({
              key: plansReqKey,
              plans: [],
              error: extractErrorMessage(err, 'Failed to load query plans'),
            });
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setPlansState({
            key: plansReqKey,
            plans: [],
            error: extractErrorMessage(err, 'Failed to load query plans'),
          });
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [server, resolvedQueryHash, startIso, endIso, plansReqKey]);

  const rawPlans = useMemo(
    () => (plansReqKey && plansState.key === plansReqKey ? plansState.plans : []),
    [plansReqKey, plansState]
  );
  const plansLoading = Boolean(plansReqKey) && plansState.key !== plansReqKey;
  const plansError = plansReqKey && plansState.key === plansReqKey ? plansState.error : null;

  const [deadlocksState, setDeadlocksState] = useState<{
    key: string;
    deadlocks: DeadlockItem[];
    error: string | null;
  }>({ key: '', deadlocks: [], error: null });

  useEffect(() => {
    if (!plansReqKey) {
      return;
    }
    let cancelled = false;
    const params = new URLSearchParams({
      server,
      queryHash: resolvedQueryHash,
      start: startIso,
      end: endIso,
    });
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const obs: Observable<FetchResponse<DeadlocksResponse>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/deadlocks?${params.toString()}`,
      });
      sub = obs.subscribe({
        next: (res) => {
          if (!cancelled) {
            setDeadlocksState({ key: plansReqKey, deadlocks: res.data?.deadlocks || [], error: null });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setDeadlocksState({
              key: plansReqKey,
              deadlocks: [],
              error: extractErrorMessage(err, 'Failed to load deadlocks'),
            });
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setDeadlocksState({
            key: plansReqKey,
            deadlocks: [],
            error: extractErrorMessage(err, 'Failed to load deadlocks'),
          });
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [server, resolvedQueryHash, startIso, endIso, plansReqKey]);

  const queryDeadlocks = useMemo(
    () => (plansReqKey && deadlocksState.key === plansReqKey ? deadlocksState.deadlocks : []),
    [plansReqKey, deadlocksState]
  );
  const victimDeadlockCount = useMemo(
    () =>
      queryDeadlocks.filter(
        (dl) =>
          (dl.victim_query_hashes ?? []).includes(resolvedQueryHash) ||
          (dl.processes ?? []).some((p) => p.is_victim && p.query_hash === resolvedQueryHash)
      ).length,
    [queryDeadlocks, resolvedQueryHash]
  );
  const deadlocksLoading = Boolean(plansReqKey) && deadlocksState.key !== plansReqKey;
  const deadlocksError = plansReqKey && deadlocksState.key === plansReqKey ? deadlocksState.error : null;

  const shapes = useMemo(() => groupPlansByShape(rawPlans), [rawPlans]);

  const { planColors, planLabels } = useMemo(() => {
    const colors: Record<string, string> = {};
    const labels: Record<string, string> = {};
    for (const s of shapes) {
      const id = s.queryPlanHash || s.representativeHandle || 'legacy';
      const lbl = `${s.shortLabel} (${id})`;
      colors[s.shapeKey] = s.color;
      labels[s.shapeKey] = lbl;
      if (s.queryPlanHash) {
        colors[s.queryPlanHash] = s.color;
        labels[s.queryPlanHash] = lbl;
      }
      for (const h of s.handles) {
        if (h.plan_handle) {
          colors[h.plan_handle] = s.color;
          labels[h.plan_handle] = lbl;
        }
      }
    }
    return { planColors: colors, planLabels: labels };
  }, [shapes]);

  const handleHighlightShape = (shapeKey: string | null) => {
    setHighlightedShapeKey(shapeKey);
    if (!shapeKey) {
      setSamplePlanFilter('');
    } else {
      const sh = shapes.find((s) => s.shapeKey === shapeKey);
      if (sh?.representativeHandle) {
        setSamplePlanFilter(sh.representativeHandle);
      }
    }
  };

  return (
    <div>
      <div className={styles.headerActions}>
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
          {navSlot}
          <NavLinkButton size="sm" variant="secondary" fill="outline" to={getPlanAnalysisUrl(navMetric)}>
            <FileSearch size={13} />
            <span style={{ marginLeft: 6 }}>View in Plan Analysis</span>
          </NavLinkButton>
          <NavLinkButton size="sm" variant="secondary" fill="outline" to={getSnapshotsUrl(navMetric)}>
            <Activity size={13} />
            <span style={{ marginLeft: 6 }}>View Snapshots</span>
          </NavLinkButton>
          {getDeadlocksUrl && resolvedQueryHash && (
            <NavLinkButton
              size="sm"
              variant={queryDeadlocks.length > 0 ? 'destructive' : 'secondary'}
              fill="outline"
              to={getDeadlocksUrl(resolvedQueryHash)}
            >
              <ShieldAlert size={13} />
              <span style={{ marginLeft: 6 }}>
                View Deadlocks{queryDeadlocks.length > 0 ? ` (${queryDeadlocks.length})` : ''}
              </span>
            </NavLinkButton>
          )}
        </div>
        {resolvedQueryHash && (
          <div className={styles.hashBadge}>
            <span>Query Hash:</span>
            <Tooltip content={resolvedQueryHash}>
              <strong style={{ color: 'inherit' }} title={resolvedQueryHash}>
                {resolvedQueryHash}
              </strong>
            </Tooltip>
            <Button
              size="sm"
              variant="secondary"
              fill="text"
              onClick={async () => {
                if (await copyToClipboard(resolvedQueryHash)) {
                  setCopiedHash(true);
                  setTimeout(() => setCopiedHash(false), 1500);
                }
              }}
              aria-label="Copy Query Hash"
            >
              {copiedHash ? <Check size={12} /> : <Copy size={12} />}
            </Button>
          </div>
        )}
      </div>

      <div className={styles.kpiGrid}>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Executions</div>
          <div className={styles.metaValue}>
            {metric ? metric.execution_count.toLocaleString() : metricLoading ? '...' : '-'}
          </div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Avg / Total Duration</div>
          <div className={styles.metaValue}>
            {metric
              ? `${formatDurationMs(metric.avg_elapsed_ms)} / ${formatDurationMs(metric.total_elapsed_ms)}`
              : metricLoading
                ? '...'
                : '-'}
          </div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Avg / Total CPU</div>
          <div className={styles.metaValue}>
            {metric
              ? `${formatDurationMs(metric.avg_worker_ms)} / ${formatDurationMs(metric.total_worker_ms)}`
              : metricLoading
                ? '...'
                : '-'}
          </div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Avg Logical Reads</div>
          <div className={styles.metaValue}>
            {metric ? Math.round(metric.avg_logical_reads).toLocaleString() : metricLoading ? '...' : '-'}
          </div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>TempDB Spills</div>
          <div
            className={styles.metaValue}
            style={{ color: metric && metric.total_spills > 0 ? '#e02f44' : undefined }}
          >
            {metric ? metric.total_spills.toLocaleString() : metricLoading ? '...' : '-'}
          </div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Plan Shapes / Handles</div>
          <div className={styles.metaValue} style={{ color: shapes.length > 1 ? '#ff9830' : undefined }}>
            {plansLoading ? '...' : `${shapes.length} / ${rawPlans.length}`}
          </div>
        </div>
        <div
          className={styles.kpiBox}
          style={{ cursor: queryDeadlocks.length > 0 ? 'pointer' : undefined }}
          onClick={() => {
            if (queryDeadlocks.length > 0) {
              setActiveTab('deadlocks');
            }
          }}
        >
          <div className={styles.metaLabel}>Deadlocks (Victim / Total)</div>
          <div
            className={styles.metaValue}
            style={{ color: victimDeadlockCount > 0 ? '#e02f44' : queryDeadlocks.length > 0 ? '#ff9830' : undefined }}
          >
            {deadlocksLoading ? '...' : `${victimDeadlockCount.toLocaleString()} / ${queryDeadlocks.length.toLocaleString()}`}
          </div>
        </div>
      </div>

      {(metric?.issue_flags ?? []).length > 0 && (
        <div className={styles.section}>
          <Card>
            <Card.Heading>Detected Issues ({metric!.issue_flags.length})</Card.Heading>
            <Card.Description>
              <div className={styles.issueList}>
                {metric!.issue_flags.map((flag) => {
                  const meta = getMetricIssueMeta(flag);
                  return (
                    <div key={flag} className={styles.issueItem}>
                      <strong>{meta.label}:</strong> {meta.description}
                    </div>
                  );
                })}
              </div>
            </Card.Description>
          </Card>
        </div>
      )}

      <div className={styles.section}>
        <Card>
          <Card.Heading>Execution History Over Time</Card.Heading>
          <Card.Description>
            <QueryHistoryChart
              server={server}
              queryHash={resolvedQueryHash}
              timeRange={timeRange}
              initialMetric="duration_cpu"
              height={240}
              splitByPlan={true}
              highlightedPlanKey={highlightedShapeKey}
              planColors={planColors}
              planLabels={planLabels}
              showThroughputStrip={true}
            />
          </Card.Description>
        </Card>
      </div>

      <TabsBar>
        <Tab
          label="SQL & Resource Breakdown"
          active={activeTab === 'details'}
          onChangeTab={() => setActiveTab('details')}
        />
        <Tab
          label={`Plans & Diff (${shapes.length})`}
          active={activeTab === 'plans'}
          onChangeTab={() => setActiveTab('plans')}
        />
        <Tab
          label="Wait Events & Callers"
          active={activeTab === 'waits'}
          onChangeTab={() => setActiveTab('waits')}
        />
        <Tab
          label="Active Samples & Traces"
          active={activeTab === 'samples'}
          onChangeTab={() => setActiveTab('samples')}
        />
        <Tab
          label={`Deadlocks (${queryDeadlocks.length})`}
          active={activeTab === 'deadlocks'}
          onChangeTab={() => setActiveTab('deadlocks')}
        />
      </TabsBar>

      <div className={styles.tabBody}>
        {activeTab === 'plans' && (
          <QueryPlansPanel
            server={server}
            timeRange={timeRange}
            rawPlans={rawPlans}
            shapes={shapes}
            loading={plansLoading}
            error={plansError}
            highlightedShapeKey={highlightedShapeKey}
            onHighlightShape={handleHighlightShape}
          />
        )}

        {activeTab === 'waits' && (
          <QuerySamplesPanel
            server={server}
            queryHash={resolvedQueryHash}
            timeRange={timeRange}
            mode="waits_callers"
            shapes={shapes}
            filterPlanHandle={samplePlanFilter}
            onFilterPlanHandle={setSamplePlanFilter}
          />
        )}

        {activeTab === 'samples' && (
          <QuerySamplesPanel
            server={server}
            queryHash={resolvedQueryHash}
            timeRange={timeRange}
            mode="samples"
            shapes={shapes}
            filterPlanHandle={samplePlanFilter}
            onFilterPlanHandle={setSamplePlanFilter}
            getSnapshotSampleUrl={getSnapshotSampleUrl}
          />
        )}

        {activeTab === 'deadlocks' && (
          <div>
            {deadlocksLoading ? (
              <LoadingPlaceholder text="Loading deadlocks involving this query..." />
            ) : deadlocksError ? (
              <Alert title="Failed to load deadlocks" severity="error">
                {deadlocksError}
              </Alert>
            ) : queryDeadlocks.length === 0 ? (
              <Alert title="No Deadlocks Recorded" severity="info">
                No captured Error 1205 deadlocks in the selected time range reference this query hash.
              </Alert>
            ) : (
              <div className={styles.dlCard}>
                <div
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    flexWrap: 'wrap',
                    gap: 8,
                    marginBottom: 10,
                  }}
                >
                  <strong style={{ fontSize: 13 }}>
                    Deadlocks Involving This Query ({queryDeadlocks.length})
                  </strong>
                  {getDeadlocksUrl && (
                    <NavLinkButton
                      size="sm"
                      variant="secondary"
                      fill="outline"
                      to={getDeadlocksUrl(resolvedQueryHash)}
                    >
                      <ShieldAlert size={12} />
                      <span style={{ marginLeft: 5 }}>Filter in Deadlocks Explorer</span>
                    </NavLinkButton>
                  )}
                </div>
                <table className={styles.dlTable}>
                  <thead>
                    <tr>
                      <th>Timestamp</th>
                      <th>Role</th>
                      <th>Pattern</th>
                      <th>Contested Objects</th>
                      <th style={{ textAlign: 'right' }}>Max Wait</th>
                      {getDeadlocksUrl && <th>Graph</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {queryDeadlocks.map((dl) => {
                      const matchingProcs = (dl.processes ?? []).filter((p) => p.query_hash === resolvedQueryHash);
                      const isVictim =
                        (dl.victim_query_hashes ?? []).includes(resolvedQueryHash) ||
                        matchingProcs.some((p) => p.is_victim);
                      const isSurvivor = matchingProcs.some((p) => !p.is_victim);
                      const roleLabel =
                        isVictim && isSurvivor
                          ? 'Victim & Survivor'
                          : isVictim
                            ? 'Victim (1205)'
                            : isSurvivor
                              ? 'Survivor'
                              : 'Participant';
                      const objects = Array.from(
                        new Set(
                          (dl.resources ?? [])
                            .map((r) => r.short_object || r.object_name)
                            .filter(Boolean)
                        )
                      ).slice(0, 3);
                      return (
                        <tr key={dl.id}>
                          <td className={styles.metaValue} style={{ whiteSpace: 'nowrap' }}>
                            {new Date(dl.timestamp).toLocaleString()}
                          </td>
                          <td
                            className={styles.metaValue}
                            style={{ color: isVictim ? '#e02f44' : undefined, whiteSpace: 'nowrap' }}
                          >
                            {roleLabel}
                          </td>
                          <td>{dl.diagnosis?.pattern_label || 'Deadlock'}</td>
                          <td className={styles.metaValue}>{objects.join(', ') || '—'}</td>
                          <td className={styles.metaValue} style={{ textAlign: 'right', whiteSpace: 'nowrap' }}>
                            {formatDurationMs(dl.max_wait_ms)}
                          </td>
                          {getDeadlocksUrl && (
                            <td style={{ whiteSpace: 'nowrap' }}>
                              <NavLinkButton
                                size="sm"
                                variant="secondary"
                                fill="outline"
                                to={getDeadlocksUrl(resolvedQueryHash, dl.id)}
                              >
                                <ExternalLink size={12} />
                                <span style={{ marginLeft: 5 }}>View Graph</span>
                              </NavLinkButton>
                            </td>
                          )}
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}

        {activeTab === 'details' && (
          <div>
            {!metric ? (
              metricLoading ? (
                <LoadingPlaceholder text="Loading SQL statement and resource breakdown..." />
              ) : (
                <Alert title="No Aggregated Query Metrics in Window" severity="info">
                  No aggregated query stats were captured for query hash <code>{resolvedQueryHash}</code> in the
                  selected time range. Check the Plans, Active Samples, or Deadlocks tabs or widen the time range.
                </Alert>
              )
            ) : (
              <>
                <div className={styles.section}>
                  <SqlQueryCard sql={metric.text} heading="SQL Statement" />
                </div>

                <Card>
                  <Card.Heading>Resource &amp; Execution Breakdown</Card.Heading>
                  <Card.Description>
                    <Grid columns={3}>
                      <div>
                        <p className={styles.metaLabel}>Database</p>
                        <p className={styles.metaValue}>{metric.database || '-'}</p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Query Hash</p>
                        <p className={styles.metaValue}>{metric.query_hash}</p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Workload Share</p>
                        <p className={styles.metaValue}>
                          CPU {metric.cpu_share_pct.toFixed(1)}% · Reads {metric.reads_share_pct.toFixed(1)}%
                        </p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Last Executed</p>
                        <p className={styles.metaValue}>
                          {metric.last_execution_time ? new Date(metric.last_execution_time).toLocaleString() : '-'}
                        </p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Total Logical / Physical Reads</p>
                        <p className={styles.metaValue}>
                          {metric.total_logical_reads.toLocaleString()} / {metric.total_physical_reads.toLocaleString()}
                        </p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Total / Avg Logical Writes</p>
                        <p className={styles.metaValue}>
                          {metric.total_logical_writes.toLocaleString()} / {metric.avg_logical_writes.toFixed(1)}
                        </p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Avg Rows / Avg DOP</p>
                        <p className={styles.metaValue}>
                          {metric.avg_rows.toFixed(1)} / {metric.avg_dop.toFixed(1)}
                        </p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Avg Memory Grant (KB)</p>
                        <p className={styles.metaValue}>{metric.avg_grant_kb.toFixed(1)}</p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Avg Used / Ideal Grant (KB)</p>
                        <p className={styles.metaValue}>
                          {metric.avg_used_grant_kb.toFixed(1)} / {metric.avg_ideal_grant_kb.toFixed(1)} (
                          {metric.memory_grant_waste_pct.toFixed(1)}% waste)
                        </p>
                      </div>
                    </Grid>
                  </Card.Description>
                </Card>
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
