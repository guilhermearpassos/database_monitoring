import React, { useEffect, useState } from 'react';
import { css } from '@emotion/css';
import {
  Alert,
  Button,
  Card,
  Grid,
  LoadingPlaceholder,
  Tab,
  TabsBar,
  Tooltip,
  useStyles2,
} from '@grafana/ui';
import { Observable } from 'rxjs';
import { FetchResponse, getBackendSrv } from '@grafana/runtime';
import { GrafanaTheme2, TimeRange } from '@grafana/data';
import { ArrowLeft, BarChart3, Check, Copy, ExternalLink, FileSearch, RefreshCw, ShieldAlert } from 'lucide-react';
import { ExecutionPlanViewer } from '../ExecutionPlanTree/plan';
import { BlockingChainComponent } from './blockingChain';
import { QueryDetails } from './types';
import { TempoTraceLink } from '../TempoTraceLink';
import { QueryHistoryChart } from '../QueryMetrics/QueryHistoryChart';
import { SqlQueryCard } from '../SqlQueryCard';
import { NavLinkButton } from '../NavLinkButton';
import { copyToClipboard } from '../../utils/sqlHelpers';
import { extractErrorMessage } from '../../utils/urlState';

export type DetailsTabId = 'overview' | 'plan' | 'blocking' | 'history';

const getDrawerStyles = (theme: GrafanaTheme2) => ({
  headerBar: css`
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(2)};
  `,
  headerActions: css`
    display: flex;
    align-items: center;
    gap: ${theme.spacing(1)};
    flex-wrap: wrap;
  `,
  tabContent: css`
    margin-top: ${theme.spacing(2)};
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
    margin: 0 0 ${theme.spacing(1)} 0;
  `,
  sectionGap: css`
    margin-bottom: ${theme.spacing(2)};
  `,
  kpiRow: css`
    display: flex;
    flex-wrap: wrap;
    gap: ${theme.spacing(1.5)};
    margin-bottom: ${theme.spacing(2)};
  `,
  kpiPill: css`
    padding: ${theme.spacing(1, 1.5)};
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    min-width: 110px;
  `,
  contextStrip: css`
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    padding: ${theme.spacing(0.75, 1.25)};
    margin-bottom: ${theme.spacing(1.5)};
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    font-size: ${theme.typography.bodySmall.fontSize};
    color: ${theme.colors.text.secondary};
  `,
  contextItem: css`
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-family: ${theme.typography.fontFamilyMonospace};
    color: ${theme.colors.text.primary};
  `,
  contextSep: css`
    opacity: 0.35;
  `,
  idValueRow: css`
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0 0 ${theme.spacing(1)} 0;
  `,
  copyIconBtn: css`
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: none;
    border: none;
    padding: 2px;
    border-radius: ${theme.shape.radius.default};
    color: ${theme.colors.text.secondary};
    cursor: pointer;
    flex-shrink: 0;

    &:hover {
      color: ${theme.colors.text.primary};
      background: ${theme.colors.action.hover};
    }
  `,
});

const CopyIdButton: React.FC<{ value?: string; label: string }> = ({ value, label }) => {
  const styles = useStyles2(getDrawerStyles);
  const [copied, setCopied] = useState(false);

  if (!value) {
    return null;
  }

  return (
    <Tooltip content={copied ? 'Copied!' : `Copy ${label}`}>
      <button
        type="button"
        className={styles.copyIconBtn}
        aria-label={`Copy ${label}`}
        onClick={async () => {
          if (await copyToClipboard(value)) {
            setCopied(true);
            window.setTimeout(() => setCopied(false), 1500);
          }
        }}
      >
        {copied ? <Check size={12} /> : <Copy size={12} />}
      </button>
    </Tooltip>
  );
};

export const QueryDetailsComponent: React.FC<{
  sampleID: string;
  snapID: string;
  timeRange: TimeRange;
  server: string;
  initialTab?: DetailsTabId;
  onTabChange?: (tab: DetailsTabId) => void;
  navSlot?: React.ReactNode;
  onSelectSample?: (snapId: string, sampleId: string) => void;
  getSnapshotUrl?: (snapId: string, sampleId?: string) => string;
  getQueryMetricsUrl?: (queryHash: string, database?: string) => string;
  getPlanAnalysisUrl?: (queryHash: string, database?: string) => string;
  getDeadlocksUrl?: (queryHash: string) => string;
}> = ({
  sampleID,
  snapID,
  timeRange,
  server,
  initialTab = 'overview',
  onTabChange,
  navSlot,
  onSelectSample,
  getSnapshotUrl,
  getQueryMetricsUrl,
  getPlanAnalysisUrl,
  getDeadlocksUrl,
}) => {
  const styles = useStyles2(getDrawerStyles);

  const incomingTargetKey = `${snapID}\0${sampleID}`;
  const [navState, setNavState] = useState<{
    lastTargetKey: string;
    lastInitialTab: DetailsTabId;
    activeTarget: { snapId: string; sampleId: string };
    historyStack: Array<{ snapId: string; sampleId: string }>;
    activeTab: DetailsTabId;
    pendingInternalKey: string | null;
  }>({
    lastTargetKey: incomingTargetKey,
    lastInitialTab: initialTab,
    activeTarget: { snapId: snapID, sampleId: sampleID },
    historyStack: [],
    activeTab: initialTab,
    pendingInternalKey: null,
  });

  // Sync when external selection or tab changes (preserve historyStack during internal blocking-chain steps or tab switches)
  if (navState.lastTargetKey !== incomingTargetKey) {
    if (navState.pendingInternalKey === incomingTargetKey) {
      setNavState((prev) => ({
        ...prev,
        lastTargetKey: incomingTargetKey,
        lastInitialTab: initialTab,
        pendingInternalKey: null,
      }));
    } else {
      setNavState({
        lastTargetKey: incomingTargetKey,
        lastInitialTab: initialTab,
        activeTarget: { snapId: snapID, sampleId: sampleID },
        historyStack: [],
        activeTab: initialTab,
        pendingInternalKey: null,
      });
    }
  } else if (navState.lastInitialTab !== initialTab) {
    setNavState((prev) => ({
      ...prev,
      lastInitialTab: initialTab,
      activeTab: initialTab,
    }));
  }

  const { activeTarget, historyStack, activeTab } = navState;
  const setActiveTab = (tab: DetailsTabId) => {
    setNavState((prev) => ({ ...prev, activeTab: tab }));
    onTabChange?.(tab);
  };

  const [refreshCounter, setRefreshCounter] = useState(0);
  const detailsRequestKey =
    activeTarget.sampleId && activeTarget.snapId
      ? `${activeTarget.snapId}\0${activeTarget.sampleId}\0${refreshCounter}`
      : '';
  const [detailsState, setDetailsState] = useState<{
    key: string;
    data: QueryDetails | null;
    error: string | null;
  }>({ key: '', data: null, error: null });

  const queryDetails = detailsState.data;
  const detailsLoading = Boolean(detailsRequestKey) && detailsState.key !== detailsRequestKey;
  const detailsError = detailsRequestKey && detailsState.key === detailsRequestKey ? detailsState.error : null;

  useEffect(() => {
    if (!detailsRequestKey) {
      return;
    }
    let cancelled = false;
    const params = new URLSearchParams({
      sampleId: activeTarget.sampleId,
      snapId: activeTarget.snapId,
    });
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const response: Observable<FetchResponse<QueryDetails>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/getQueryDetails?${params.toString()}`,
      });
      sub = response.subscribe({
        next: (result) => {
          if (!cancelled) {
            setDetailsState({ key: detailsRequestKey, data: result.data, error: null });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setDetailsState({
              key: detailsRequestKey,
              data: null,
              error: extractErrorMessage(err, 'Failed to load query details'),
            });
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setDetailsState({
            key: detailsRequestKey,
            data: null,
            error: extractErrorMessage(err, 'Failed to load query details'),
          });
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [activeTarget.sampleId, activeTarget.snapId, detailsRequestKey]);

  const fetchDetails = () => setRefreshCounter((c) => c + 1);

  const handleNavigateInChain = (nextSnapId: string, nextSampleId: string) => {
    const nextTarget = { snapId: nextSnapId, sampleId: nextSampleId };
    setNavState((prev) => ({
      ...prev,
      historyStack: [...prev.historyStack, prev.activeTarget],
      activeTarget: nextTarget,
      pendingInternalKey: `${nextSnapId}\0${nextSampleId}`,
    }));
    onSelectSample?.(nextSnapId, nextSampleId);
  };

  const handleBack = () => {
    if (historyStack.length === 0) {
      return;
    }
    const prevTarget = historyStack[historyStack.length - 1];
    setNavState((prev) => ({
      ...prev,
      historyStack: prev.historyStack.slice(0, -1),
      activeTarget: prevTarget,
      pendingInternalKey: `${prevTarget.snapId}\0${prevTarget.sampleId}`,
    }));
    onSelectSample?.(prevTarget.snapId, prevTarget.sampleId);
  };

  const warningsCount = queryDetails?.plan?.warnings?.length ?? 0;
  const blockingRootsCount = queryDetails?.blocking_chain?.roots?.length ?? 0;
  const sample = queryDetails?.query_sample;

  return (
    <div>
      <div className={styles.headerBar}>
        <div className={styles.headerActions}>
          {navSlot}
          {historyStack.length > 0 && (
            <Button size="sm" variant="secondary" onClick={handleBack}>
              <ArrowLeft size={14} />
              <span style={{ marginLeft: 4 }}>Back</span>
            </Button>
          )}
          {sample?.trace_id && <TempoTraceLink traceId={sample.trace_id} timeRange={timeRange} />}
        </div>
        <div className={styles.headerActions}>
          {getQueryMetricsUrl && sample?.query_hash && (
            <NavLinkButton
              size="sm"
              variant="secondary"
              fill="outline"
              to={getQueryMetricsUrl(sample.query_hash, sample.database)}
            >
              <BarChart3 size={13} />
              <span style={{ marginLeft: 4 }}>Query Profile</span>
            </NavLinkButton>
          )}
          {getPlanAnalysisUrl && sample?.query_hash && (
            <NavLinkButton
              size="sm"
              variant="secondary"
              fill="outline"
              to={getPlanAnalysisUrl(sample.query_hash, sample.database)}
            >
              <FileSearch size={13} />
              <span style={{ marginLeft: 4 }}>Plan Analysis</span>
            </NavLinkButton>
          )}
          {getDeadlocksUrl && sample?.query_hash && (
            <NavLinkButton size="sm" variant="secondary" fill="outline" to={getDeadlocksUrl(sample.query_hash)}>
              <ShieldAlert size={13} />
              <span style={{ marginLeft: 4 }}>Deadlocks</span>
            </NavLinkButton>
          )}
          {getSnapshotUrl && activeTarget.snapId && (
            <NavLinkButton
              size="sm"
              variant="secondary"
              fill="outline"
              to={getSnapshotUrl(activeTarget.snapId, activeTarget.sampleId)}
            >
              <ExternalLink size={13} />
              <span style={{ marginLeft: 4 }}>Open Snapshot</span>
            </NavLinkButton>
          )}
          <Button size="sm" variant="secondary" fill="outline" onClick={fetchDetails} disabled={detailsLoading}>
            <RefreshCw size={13} />
            <span style={{ marginLeft: 4 }}>Refresh</span>
          </Button>
        </div>
      </div>

      {detailsError && (
        <Alert title="Error loading sample details" severity="error" className={styles.sectionGap}>
          <div>{detailsError}</div>
          <Button size="sm" variant="secondary" onClick={fetchDetails} style={{ marginTop: 8 }}>
            Retry
          </Button>
        </Alert>
      )}

      {detailsLoading && !queryDetails && <LoadingPlaceholder text="Loading sample details..." />}

      {queryDetails && sample && (
        <>
          <div className={styles.contextStrip}>
            <span className={styles.contextItem}>
              <span style={{ opacity: 0.7 }}>DB:</span> {sample.database || '-'}
            </span>
            <span className={styles.contextSep}>·</span>
            <span className={styles.contextItem}>
              <span style={{ opacity: 0.7 }}>SID:</span> {sample.sid}
            </span>
            <span className={styles.contextSep}>·</span>
            <span className={styles.contextItem}>
              <span style={{ opacity: 0.7 }}>Wait:</span> {sample.wait_event || 'CPU'}
            </span>
            <span className={styles.contextSep}>·</span>
            <span className={styles.contextItem}>
              <span style={{ opacity: 0.7 }}>Elapsed:</span> {sample.execution_time || '-'}
            </span>
            {sample.query_hash && (
              <>
                <span className={styles.contextSep}>·</span>
                <span className={styles.contextItem}>
                  <span style={{ opacity: 0.7 }}>Hash:</span> {sample.query_hash}
                  <CopyIdButton value={sample.query_hash} label="Query Hash" />
                </span>
              </>
            )}
          </div>

          <TabsBar>
            <Tab label="Overview" active={activeTab === 'overview'} onChangeTab={() => setActiveTab('overview')} />
            <Tab
              label="Execution Plan"
              counter={warningsCount > 0 ? warningsCount : undefined}
              active={activeTab === 'plan'}
              onChangeTab={() => setActiveTab('plan')}
            />
            <Tab
              label="Blocking Chain"
              counter={blockingRootsCount > 0 ? blockingRootsCount : undefined}
              active={activeTab === 'blocking'}
              onChangeTab={() => setActiveTab('blocking')}
            />
            <Tab label="History" active={activeTab === 'history'} onChangeTab={() => setActiveTab('history')} />
          </TabsBar>

          <div className={styles.tabContent}>
            {activeTab === 'overview' && (
              <div>
                <div className={styles.kpiRow}>
                  <div className={styles.kpiPill}>
                    <p className={styles.metaLabel}>Database</p>
                    <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                      {sample.database || '-'}
                    </p>
                  </div>
                  <div className={styles.kpiPill}>
                    <p className={styles.metaLabel}>Status</p>
                    <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                      {sample.status || '-'}
                    </p>
                  </div>
                  <div className={styles.kpiPill}>
                    <p className={styles.metaLabel}>Elapsed</p>
                    <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                      {sample.execution_time || '-'}
                    </p>
                  </div>
                  <div className={styles.kpiPill}>
                    <p className={styles.metaLabel}>Wait Event</p>
                    <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                      {sample.wait_event || 'CPU / Running'}
                    </p>
                  </div>
                  <div className={styles.kpiPill}>
                    <p className={styles.metaLabel}>Session ID</p>
                    <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                      {sample.sid}
                    </p>
                  </div>
                </div>

                <SqlQueryCard sql={sample.query} heading="SQL Query" className={styles.sectionGap} />

                <Card className={styles.sectionGap}>
                  <Card.Heading>Session & Client Metadata</Card.Heading>
                  <Card.Description>
                    <Grid columns={3}>
                      <div>
                        <p className={styles.metaLabel}>Login</p>
                        <p className={styles.metaValue}>{sample.user || '-'}</p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Program Name</p>
                        <p className={styles.metaValue}>{sample.session_program_name || '-'}</p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Session Status</p>
                        <p className={styles.metaValue}>{sample.session_status || '-'}</p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Client Host</p>
                        <p className={styles.metaValue}>{sample.session_host || '-'}</p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Client IP</p>
                        <p className={styles.metaValue}>{sample.session_client_ip || '-'}</p>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Login Time</p>
                        <p className={styles.metaValue}>{sample.session_login_time || '-'}</p>
                      </div>
                    </Grid>
                  </Card.Description>
                </Card>

                <Card>
                  <Card.Heading>Identifiers</Card.Heading>
                  <Card.Description>
                    <Grid columns={2}>
                      <div>
                        <p className={styles.metaLabel}>Snapshot ID</p>
                        <div className={styles.idValueRow}>
                          <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                            {sample.snap_id}
                          </p>
                          <CopyIdButton value={sample.snap_id} label="Snapshot ID" />
                        </div>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Sample ID</p>
                        <div className={styles.idValueRow}>
                          <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                            {sample.sample_id}
                          </p>
                          <CopyIdButton value={sample.sample_id} label="Sample ID" />
                        </div>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>Query Hash</p>
                        <div className={styles.idValueRow}>
                          <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                            {sample.query_hash || '-'}
                          </p>
                          <CopyIdButton value={sample.query_hash} label="Query Hash" />
                        </div>
                      </div>
                      <div>
                        <p className={styles.metaLabel}>SQL Handle</p>
                        <div className={styles.idValueRow}>
                          <p className={styles.metaValue} style={{ marginBottom: 0 }}>
                            {sample.sql_handle || '-'}
                          </p>
                          <CopyIdButton value={sample.sql_handle} label="SQL Handle" />
                        </div>
                      </div>
                    </Grid>
                  </Card.Description>
                </Card>
              </div>
            )}

            {activeTab === 'plan' && (
              <div>
                {queryDetails.plan ? (
                  <ExecutionPlanViewer executionPlan={queryDetails.plan} />
                ) : (
                  <Alert title="No Execution Plan" severity="info">
                    No execution plan was found for this sample.
                  </Alert>
                )}
              </div>
            )}

            {activeTab === 'blocking' && (
              <div>
                {queryDetails.blocking_chain && blockingRootsCount > 0 ? (
                  <BlockingChainComponent
                    chain={queryDetails.blocking_chain}
                    currentSampleId={activeTarget.sampleId}
                    timeRange={timeRange}
                    onSelectSample={handleNavigateInChain}
                  />
                ) : (
                  <Alert title="No Blocking Chain" severity="info">
                    This sample is neither blocking other sessions nor blocked by another session.
                  </Alert>
                )}
              </div>
            )}

            {activeTab === 'history' && (
              <Card>
                <Card.Heading>Executions &amp; Performance History</Card.Heading>
                <Card.Description>
                  {sample.query_hash ? (
                    <QueryHistoryChart
                      server={server}
                      queryHash={sample.query_hash}
                      timeRange={timeRange}
                      initialMetric="execution_count"
                      height={260}
                      getQueryMetricsUrl={
                        getQueryMetricsUrl ? (qh) => getQueryMetricsUrl(qh, sample.database) : undefined
                      }
                    />
                  ) : (
                    <Alert title="No Query Hash" severity="info">
                      This sample does not have a SQL Server query hash (for example, a sleeping session or utility
                      command), so execution counter history is unavailable.
                    </Alert>
                  )}
                </Card.Description>
              </Card>
            )}
          </div>
        </>
      )}
    </div>
  );
};
