import React, { useEffect, useMemo, useState } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2, TimeRange } from '@grafana/data';
import { FetchResponse, getBackendSrv } from '@grafana/runtime';
import { Button, Card, Grid, Tab, TabsBar, Tooltip, useStyles2 } from '@grafana/ui';
import { Activity, Check, Copy, FileSearch } from 'lucide-react';
import { Observable } from 'rxjs';
import {
  getMetricIssueMeta,
  groupPlansByShape,
  QueryMetricItem,
  QueryPlansResponse,
  QueryPlanSummary,
} from './types';
import { QueryHistoryChart } from './QueryHistoryChart';
import { QueryPlansPanel } from './QueryPlansPanel';
import { QuerySamplesPanel } from './QuerySamplesPanel';
import { copyToClipboard, formatDurationMs } from '../../utils/sqlHelpers';
import { SqlQueryCard } from '../SqlQueryCard';
import { extractErrorMessage, resolveTimeRange } from '../../utils/urlState';

type ProfileTab = 'plans' | 'waits' | 'samples' | 'details';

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
});

export const QueryMetricDrawer: React.FC<{
  metric: QueryMetricItem;
  server: string;
  timeRange: TimeRange;
  onOpenPlanAnalysis: (item: QueryMetricItem) => void;
  onOpenSnapshots: (item: QueryMetricItem) => void;
  onOpenSnapshotSample?: (snapId: string, sampleId: string, tab?: 'overview' | 'blocking') => void;
}> = ({ metric, server, timeRange, onOpenPlanAnalysis, onOpenSnapshots, onOpenSnapshotSample }) => {
  const styles = useStyles2(getStyles);
  const [activeTab, setActiveTab] = useState<ProfileTab>('details');
  const [highlightedShapeKey, setHighlightedShapeKey] = useState<string | null>(null);
  const [samplePlanFilter, setSamplePlanFilter] = useState<string>('');
  const [copiedHash, setCopiedHash] = useState(false);

  const resolvedRange = useMemo(() => resolveTimeRange(timeRange), [timeRange]);
  const startIso = resolvedRange.from.toISOString();
  const endIso = resolvedRange.to.toISOString();
  const plansReqKey = server && metric.query_hash ? `${server}\0${metric.query_hash}\0${startIso}\0${endIso}` : '';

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
      queryHash: metric.query_hash,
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
  }, [server, metric.query_hash, startIso, endIso, plansReqKey]);

  const rawPlans = useMemo(
    () => (plansReqKey && plansState.key === plansReqKey ? plansState.plans : []),
    [plansReqKey, plansState]
  );
  const plansLoading = Boolean(plansReqKey) && plansState.key !== plansReqKey;
  const plansError = plansReqKey && plansState.key === plansReqKey ? plansState.error : null;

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
          <Button size="sm" variant="secondary" fill="outline" onClick={() => onOpenPlanAnalysis(metric)}>
            <FileSearch size={13} />
            <span style={{ marginLeft: 6 }}>View in Plan Analysis</span>
          </Button>
          <Button size="sm" variant="secondary" fill="outline" onClick={() => onOpenSnapshots(metric)}>
            <Activity size={13} />
            <span style={{ marginLeft: 6 }}>View Snapshots</span>
          </Button>
        </div>
        {metric.query_hash && (
          <div className={styles.hashBadge}>
            <span>Query Hash:</span>
            <Tooltip content={metric.query_hash}>
              <strong style={{ color: 'inherit' }} title={metric.query_hash}>
                {metric.query_hash}
              </strong>
            </Tooltip>
            <Button
              size="sm"
              variant="secondary"
              fill="text"
              onClick={async () => {
                if (await copyToClipboard(metric.query_hash)) {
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
          <div className={styles.metaValue}>{metric.execution_count.toLocaleString()}</div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Avg / Total Duration</div>
          <div className={styles.metaValue}>
            {formatDurationMs(metric.avg_elapsed_ms)} / {formatDurationMs(metric.total_elapsed_ms)}
          </div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Avg / Total CPU</div>
          <div className={styles.metaValue}>
            {formatDurationMs(metric.avg_worker_ms)} / {formatDurationMs(metric.total_worker_ms)}
          </div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Avg Logical Reads</div>
          <div className={styles.metaValue}>{Math.round(metric.avg_logical_reads).toLocaleString()}</div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>TempDB Spills</div>
          <div className={styles.metaValue} style={{ color: metric.total_spills > 0 ? '#e02f44' : undefined }}>
            {metric.total_spills.toLocaleString()}
          </div>
        </div>
        <div className={styles.kpiBox}>
          <div className={styles.metaLabel}>Plan Shapes / Handles</div>
          <div className={styles.metaValue} style={{ color: shapes.length > 1 ? '#ff9830' : undefined }}>
            {plansLoading ? '...' : `${shapes.length} / ${rawPlans.length}`}
          </div>
        </div>
      </div>

      {(metric.issue_flags ?? []).length > 0 && (
        <div className={styles.section}>
          <Card>
            <Card.Heading>Detected Issues ({metric.issue_flags.length})</Card.Heading>
            <Card.Description>
              <div className={styles.issueList}>
                {metric.issue_flags.map((flag) => {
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
              queryHash={metric.query_hash}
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
            queryHash={metric.query_hash}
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
            queryHash={metric.query_hash}
            timeRange={timeRange}
            mode="samples"
            shapes={shapes}
            filterPlanHandle={samplePlanFilter}
            onFilterPlanHandle={setSamplePlanFilter}
            onOpenSnapshotSample={onOpenSnapshotSample}
          />
        )}

        {activeTab === 'details' && (
          <div>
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
          </div>
        )}
      </div>
    </div>
  );
};
