import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { FetchResponse, getBackendSrv, PluginPage } from '@grafana/runtime';
import { Observable } from 'rxjs';
import {
  Alert,
  Button,
  Combobox,
  ComboboxOption,
  Drawer,
  Input,
  LoadingPlaceholder,
  MultiCombobox,
  Switch,
  TimeRangePicker,
  Tooltip,
  useStyles2,
} from '@grafana/ui';
import { GrafanaTheme2 } from '@grafana/data';
import { css } from '@emotion/css';
import { Activity, FileSearch, RefreshCw, Search, ShieldAlert, X } from 'lucide-react';
import {
  mapSortFieldToAggregationMode,
  METRIC_ISSUE_FLAGS,
  QueryMetricItem,
  QueryMetricsAggregationMode,
  QueryMetricsResponse,
  QueryMetricsSortField,
  SortDirection,
} from '../components/QueryMetrics/types';
import { QueryMetricsTable, sortQueryMetricItems } from '../components/QueryMetrics/QueryMetricsTable';
import { QueryMetricDrawer, QueryMetricDrawerTab } from '../components/QueryMetrics/QueryMetricDrawer';
import { DrawerNavControls } from '../components/DrawerNavControls';
import { NavLinkButton } from '../components/NavLinkButton';
import {
  buildPreservedNavSearch,
  extractErrorMessage,
  parseCSVString,
  setCSVParam,
  setOptionalParam,
  shiftTimeRange,
  toggleCSVParam,
  zoomOutTimeRange,
} from '../utils/urlState';
import { useUrlTimeRange } from '../utils/useUrlTimeRange';
import { ROUTES } from '../constants';
import { prefixRoute } from '../utils/utils.routing';
import { formatDurationMs } from '../utils/sqlHelpers';

const AUTO_REFRESH_OPTIONS: Array<ComboboxOption<number>> = [
  { label: 'Auto-refresh: Off', value: 0 },
  { label: 'Every 10s', value: 10000 },
  { label: 'Every 30s', value: 30000 },
  { label: 'Every 1m', value: 60000 },
];

const ISSUE_OPTIONS: Array<ComboboxOption<string>> = METRIC_ISSUE_FLAGS.map((f) => ({
  label: f.label,
  value: f.value,
  description: f.description,
}));

const getStyles = (theme: GrafanaTheme2) => ({
  headerRow: css`
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: ${theme.spacing(2)};
    flex-wrap: wrap;
    margin-bottom: ${theme.spacing(2)};
  `,
  headerRight: css`
    display: flex;
    align-items: center;
    gap: ${theme.spacing(1)};
    flex-wrap: wrap;
  `,
  filterCard: css`
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(2)};
    margin-bottom: ${theme.spacing(2)};
  `,
  filterGrid: css`
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: ${theme.spacing(1.5)};
  `,
  filterField: css`
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 170px;
  `,
  filterLabel: css`
    font-size: ${theme.typography.bodySmall.fontSize};
    color: ${theme.colors.text.secondary};
    font-weight: ${theme.typography.fontWeightMedium};
  `,
  quickRow: css`
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: ${theme.spacing(1.5)};
    margin-top: ${theme.spacing(1.5)};
    padding-top: ${theme.spacing(1.5)};
    border-top: 1px solid ${theme.colors.border.weak};
  `,
  kpiGrid: css`
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: ${theme.spacing(1.5)};
    margin-bottom: ${theme.spacing(2)};
  `,
  kpiCard: css`
    background: ${theme.colors.background.primary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1.5, 2)};
  `,
  kpiCardBtn: css`
    background: ${theme.colors.background.primary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1.5, 2)};
    text-align: left;
    width: 100%;
    cursor: pointer;
    transition: border-color 0.12s ease, background-color 0.12s ease;

    &:hover {
      border-color: ${theme.colors.primary.border};
      background: ${theme.colors.action.hover};
    }
  `,
  kpiCardActive: css`
    border-color: ${theme.colors.primary.main};
    background: ${theme.colors.primary.transparent};
  `,
  kpiLabel: css`
    font-size: ${theme.typography.bodySmall.fontSize};
    color: ${theme.colors.text.secondary};
    margin-bottom: 4px;
  `,
  kpiValue: css`
    font-size: ${theme.typography.h2.fontSize};
    font-weight: ${theme.typography.fontWeightBold};
    color: ${theme.colors.text.primary};
  `,
  drawerContent: css`
    overflow-y: auto;
    padding: ${theme.spacing(2)};
    box-sizing: border-box;
  `,
  emptyPrompt: css`
    padding: ${theme.spacing(5)};
    text-align: center;
    background: ${theme.colors.background.secondary};
    border: 1px dashed ${theme.colors.border.medium};
    border-radius: ${theme.shape.radius.default};
    color: ${theme.colors.text.secondary};
  `,
});

const PageThree = () => {
  const styles = useStyles2(getStyles);
  const [searchParams, setSearchParams] = useSearchParams();

  // URL-synced state
  const selectedServer = searchParams.get('server') || '';
  const dbParam = searchParams.get('db') || '';
  const issuesParam = searchParams.get('issues') || '';
  const selectedDatabases = useMemo(() => parseCSVString(dbParam), [dbParam]);
  const selectedIssues = useMemo(() => parseCSVString(issuesParam), [issuesParam]);
  const onlyWithIssues = searchParams.get('onlyIssues') === '1';
  const minExecs = Number(searchParams.get('minExecs') || '0') || 0;
  const searchQuery = searchParams.get('q') || '';
  const aggMode: QueryMetricsAggregationMode = searchParams.get('agg') === 'avg' ? 'avg' : 'total';
  const defaultSortField: QueryMetricsSortField = aggMode === 'avg' ? 'avg_elapsed_ms' : 'total_elapsed_ms';
  const sortField = (searchParams.get('sort') as QueryMetricsSortField) || defaultSortField;
  const sortDir: SortDirection = searchParams.get('dir') === 'asc' ? 'asc' : 'desc';
  const selectedQueryHash = searchParams.get('queryHash') || '';
  const selectedQueryDb = searchParams.get('queryDb') || '';
  const rawDrawerTab = searchParams.get('tab');
  const drawerTab: QueryMetricDrawerTab =
    rawDrawerTab === 'plans' ||
    rawDrawerTab === 'waits' ||
    rawDrawerTab === 'samples' ||
    rawDrawerTab === 'deadlocks'
      ? rawDrawerTab
      : 'details';

  const [autoRefreshMs, setAutoRefreshMs] = useState<number>(0);
  const [refreshCounter, setRefreshCounter] = useState(0);

  const updateParams = useCallback(
    (mutator: (next: URLSearchParams) => void, options?: { push?: boolean }) => {
      const next = new URLSearchParams(searchParams);
      mutator(next);
      if (next.toString() === searchParams.toString()) {
        return;
      }
      setSearchParams(next, { replace: !options?.push });
    },
    [searchParams, setSearchParams]
  );

  const { timeRange, handleTimeRangeChange, refreshTimeRange } = useUrlTimeRange(searchParams, updateParams);

  const startIso = timeRange.from.toISOString();
  const endIso = timeRange.to.toISOString();
  const serversRequestKey = `${startIso}\0${endIso}\0${refreshCounter}`;
  const metricsRequestKey = selectedServer ? `${selectedServer}\0${startIso}\0${endIso}\0${dbParam}\0${refreshCounter}` : '';

  const [serversState, setServersState] = useState<{
    key: string;
    servers: Array<ComboboxOption<string>>;
    error: string | null;
  }>({ key: '', servers: [], error: null });
  const [metricsState, setMetricsState] = useState<{
    key: string;
    metrics: QueryMetricItem[];
    availableDatabases: string[];
    error: string | null;
  }>({ key: '', metrics: [], availableDatabases: [], error: null });

  const servers = serversState.servers;
  const serversError = serversState.key === serversRequestKey ? serversState.error : null;
  const metrics = useMemo(
    () => (metricsRequestKey && metricsState.key === metricsRequestKey ? metricsState.metrics : []),
    [metricsRequestKey, metricsState]
  );
  const availableDatabases = useMemo(
    () => (metricsRequestKey && metricsState.key === metricsRequestKey ? metricsState.availableDatabases : []),
    [metricsRequestKey, metricsState]
  );
  const loading = Boolean(metricsRequestKey) && metricsState.key !== metricsRequestKey;
  const error = metricsRequestKey && metricsState.key === metricsRequestKey ? metricsState.error : null;

  const handleRefresh = useCallback(() => {
    refreshTimeRange();
    setRefreshCounter((c) => c + 1);
  }, [refreshTimeRange]);

  useEffect(() => {
    if (!autoRefreshMs || !selectedServer) {
      return;
    }
    const id = window.setInterval(() => {
      handleRefresh();
    }, autoRefreshMs);
    return () => window.clearInterval(id);
  }, [autoRefreshMs, selectedServer, handleRefresh]);

  useEffect(() => {
    let cancelled = false;
    const params = new URLSearchParams({
      start: startIso,
      end: endIso,
      type: 'databases',
    });
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const response: Observable<FetchResponse<Array<{ label: string; value: string }>>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/datasource-options?${params.toString()}`,
      });
      sub = response.subscribe({
        next: (result) => {
          if (!cancelled) {
            setServersState({
              key: serversRequestKey,
              servers: (result.data || []).map((s) => ({ label: s.label, value: s.value })),
              error: null,
            });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setServersState((prev) => ({
              ...prev,
              key: serversRequestKey,
              error: extractErrorMessage(err, 'Failed to load servers'),
            }));
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setServersState((prev) => ({
            ...prev,
            key: serversRequestKey,
            error: extractErrorMessage(err, 'Failed to load servers'),
          }));
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [startIso, endIso, serversRequestKey]);

  useEffect(() => {
    if (!selectedServer && servers.length === 1) {
      updateParams((p) => p.set('server', servers[0].value));
    }
  }, [selectedServer, servers, updateParams]);

  useEffect(() => {
    if (!metricsRequestKey) {
      return;
    }
    let cancelled = false;
    const params = new URLSearchParams({
      server: selectedServer,
      start: startIso,
      end: endIso,
    });
    if (selectedDatabases.length > 0) {
      params.set('databases', selectedDatabases.join(','));
    }
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const response: Observable<FetchResponse<QueryMetricsResponse>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/queryMetrics?${params.toString()}`,
      });
      sub = response.subscribe({
        next: (result) => {
          if (!cancelled) {
            setMetricsState({
              key: metricsRequestKey,
              metrics: result.data?.metrics || [],
              availableDatabases: result.data?.available_databases || [],
              error: null,
            });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setMetricsState((prev) => ({
              ...prev,
              key: metricsRequestKey,
              metrics: [],
              error: extractErrorMessage(err, 'Failed to load query metrics'),
            }));
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setMetricsState((prev) => ({
            ...prev,
            key: metricsRequestKey,
            metrics: [],
            error: extractErrorMessage(err, 'Failed to load query metrics'),
          }));
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [selectedServer, startIso, endIso, selectedDatabases, metricsRequestKey]);

  const filteredMetrics = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return metrics.filter((m) => {
      if (onlyWithIssues && (m.issue_flags ?? []).length === 0) {
        return false;
      }
      if (selectedIssues.length > 0) {
        const flags = m.issue_flags ?? [];
        if (!selectedIssues.some((want) => flags.includes(want))) {
          return false;
        }
      }
      if (minExecs > 0 && m.execution_count < minExecs) {
        return false;
      }
      if (q) {
        const hay = `${m.text} ${m.database} ${m.query_hash}`.toLowerCase();
        if (!hay.includes(q)) {
          return false;
        }
      }
      return true;
    });
  }, [metrics, onlyWithIssues, selectedIssues, minExecs, searchQuery]);

  const sortedFilteredMetrics = useMemo(
    () => sortQueryMetricItems(filteredMetrics, sortField, sortDir),
    [filteredMetrics, sortField, sortDir]
  );

  const currentMetricIndex = useMemo(() => {
    if (!selectedQueryHash) {
      return -1;
    }
    if (selectedQueryDb) {
      const exactIdx = sortedFilteredMetrics.findIndex(
        (m) => m.query_hash === selectedQueryHash && m.database === selectedQueryDb
      );
      if (exactIdx >= 0) {
        return exactIdx;
      }
    }
    return sortedFilteredMetrics.findIndex((m) => m.query_hash === selectedQueryHash);
  }, [sortedFilteredMetrics, selectedQueryHash, selectedQueryDb]);

  const kpis = useMemo(() => {
    let totalExecs = 0;
    let totalCpuMs = 0;
    let totalReads = 0;
    let spillQueries = 0;
    let flaggedQueries = 0;
    for (const m of filteredMetrics) {
      totalExecs += m.execution_count;
      totalCpuMs += m.total_worker_ms;
      totalReads += m.total_logical_reads;
      if (m.total_spills > 0) {
        spillQueries++;
      }
      if ((m.issue_flags ?? []).length > 0) {
        flaggedQueries++;
      }
    }
    return {
      totalQueries: filteredMetrics.length,
      totalExecs,
      totalCpuMs,
      totalReads,
      spillQueries,
      flaggedQueries,
    };
  }, [filteredMetrics]);

  const dbOptions = useMemo<Array<ComboboxOption<string>>>(() => {
    const merged = new Set([...availableDatabases, ...selectedDatabases]);
    return Array.from(merged)
      .sort()
      .map((db) => ({ label: db, value: db }));
  }, [availableDatabases, selectedDatabases]);

  const listMetric = useMemo(() => {
    if (!selectedQueryHash) {
      return null;
    }
    if (selectedQueryDb) {
      const exact = metrics.find((m) => m.query_hash === selectedQueryHash && m.database === selectedQueryDb);
      if (exact) {
        return exact;
      }
    }
    return metrics.find((m) => m.query_hash === selectedQueryHash) ?? null;
  }, [metrics, selectedQueryHash, selectedQueryDb]);

  const directMetricKey =
    selectedServer && selectedQueryHash && !listMetric
      ? `${selectedServer}\0${selectedQueryHash}\0${startIso}\0${endIso}\0${refreshCounter}`
      : '';
  const [directMetricState, setDirectMetricState] = useState<{
    key: string;
    metric: QueryMetricItem | null;
  }>({ key: '', metric: null });

  useEffect(() => {
    if (!directMetricKey) {
      return;
    }
    let cancelled = false;
    const params = new URLSearchParams({
      server: selectedServer,
      queryHash: selectedQueryHash,
      start: startIso,
      end: endIso,
    });
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const response: Observable<FetchResponse<QueryMetricItem>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/queryMetric?${params.toString()}`,
      });
      sub = response.subscribe({
        next: (result) => {
          if (!cancelled) {
            setDirectMetricState({ key: directMetricKey, metric: result.data || null });
          }
        },
        error: () => {
          if (!cancelled) {
            setDirectMetricState({ key: directMetricKey, metric: null });
          }
        },
      });
    } catch {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setDirectMetricState({ key: directMetricKey, metric: null });
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [selectedServer, selectedQueryHash, startIso, endIso, directMetricKey]);

  const directMetric =
    directMetricKey && directMetricState.key === directMetricKey ? directMetricState.metric : null;
  const selectedMetric = listMetric ?? directMetric;
  const metricSummaryLoading =
    Boolean(selectedServer && selectedQueryHash) &&
    !selectedMetric &&
    Boolean(directMetricKey) &&
    directMetricState.key !== directMetricKey;

  const handleAggModeChange = (nextMode: QueryMetricsAggregationMode) => {
    updateParams((p) => {
      setOptionalParam(p, 'agg', nextMode === 'total' ? null : nextMode);
      const currentSort = (p.get('sort') as QueryMetricsSortField) || defaultSortField;
      const mappedSort = mapSortFieldToAggregationMode(currentSort, nextMode);
      const nextDefault: QueryMetricsSortField = nextMode === 'avg' ? 'avg_elapsed_ms' : 'total_elapsed_ms';
      if (mappedSort === nextDefault && !p.get('sort')) {
        p.delete('sort');
      } else {
        p.set('sort', mappedSort);
      }
    });
  };

  const handleSortChange = (field: QueryMetricsSortField) => {
    updateParams((p) => {
      if (sortField === field) {
        p.set('dir', sortDir === 'desc' ? 'asc' : 'desc');
      } else {
        p.set('sort', field);
        p.set('dir', 'desc');
      }
    });
  };

  const getPlanAnalysisUrl = (item: QueryMetricItem) =>
    `${prefixRoute(ROUTES.PlanAnalysis)}${buildPreservedNavSearch(searchParams, {
      q: item.query_hash,
      db: item.database || null,
    })}`;

  const getSnapshotsUrl = (item: QueryMetricItem) =>
    `${prefixRoute(ROUTES.Snapshots)}${buildPreservedNavSearch(searchParams, {
      db: item.database || null,
      q: item.query_hash || null,
    })}`;

  const getSnapshotSampleUrl = (snapId: string, sampleId: string, tab?: 'overview' | 'blocking') =>
    `${prefixRoute(ROUTES.Snapshots)}${buildPreservedNavSearch(searchParams, {
      snapId,
      sampleId,
      tab: tab && tab !== 'overview' ? tab : null,
    })}`;

  const getDeadlocksUrl = (queryHash: string, deadlockId?: string) =>
    `${prefixRoute(ROUTES.Deadlocks)}${buildPreservedNavSearch(searchParams, {
      queryHash: deadlockId ? null : queryHash || null,
      deadlockId: deadlockId || null,
    })}`;

  const hasActiveFilters =
    selectedDatabases.length > 0 ||
    selectedIssues.length > 0 ||
    onlyWithIssues ||
    minExecs > 0 ||
    searchQuery.length > 0;

  return (
    <PluginPage>
      <div className={styles.headerRow}>
        <div>
          <h2 style={{ margin: '0 0 4px 0' }}>Query Metrics &amp; Workload Stats</h2>
          <p style={{ margin: 0 }}>
            Inspect aggregated SQL Server query performance counters (CPU, duration, logical/physical reads, TempDB
            spills, memory grants) and pinpoint resource-heavy statements.
          </p>
        </div>

        <div className={styles.headerRight}>
          <NavLinkButton
            variant="secondary"
            fill="outline"
            to={`${prefixRoute(ROUTES.Snapshots)}${buildPreservedNavSearch(searchParams)}`}
          >
            <Activity size={14} />
            <span style={{ marginLeft: 6 }}>Snapshots</span>
          </NavLinkButton>
          <NavLinkButton
            variant="secondary"
            fill="outline"
            to={`${prefixRoute(ROUTES.PlanAnalysis)}${buildPreservedNavSearch(searchParams)}`}
          >
            <FileSearch size={14} />
            <span style={{ marginLeft: 6 }}>Plan Analysis</span>
          </NavLinkButton>
          <NavLinkButton
            variant="secondary"
            fill="outline"
            to={`${prefixRoute(ROUTES.Deadlocks)}${buildPreservedNavSearch(searchParams)}`}
          >
            <ShieldAlert size={14} />
            <span style={{ marginLeft: 6 }}>Deadlocks</span>
          </NavLinkButton>
          <Combobox<number>
            width={20}
            options={AUTO_REFRESH_OPTIONS}
            value={autoRefreshMs}
            onChange={(opt) => setAutoRefreshMs(opt?.value ?? 0)}
          />
          <Tooltip content="Refresh">
            <Button
              variant="secondary"
              fill="outline"
              aria-label="Refresh"
              onClick={handleRefresh}
              disabled={loading}
            >
              <RefreshCw size={14} />
            </Button>
          </Tooltip>
          <TimeRangePicker
            value={timeRange}
            onChange={handleTimeRangeChange}
            timeZone="browser"
            onChangeTimeZone={() => {}}
            onZoom={() => handleTimeRangeChange(zoomOutTimeRange(timeRange))}
            onMoveBackward={() => handleTimeRangeChange(shiftTimeRange(timeRange, -1))}
            onMoveForward={() => handleTimeRangeChange(shiftTimeRange(timeRange, 1))}
          />
        </div>
      </div>

      {(error || serversError) && (
        <Alert title="Error" severity="error" style={{ marginBottom: 16 }}>
          <div>{error || serversError}</div>
          <Button size="sm" variant="secondary" onClick={handleRefresh} style={{ marginTop: 8 }}>
            Retry
          </Button>
        </Alert>
      )}

      <div className={styles.filterCard}>
        <div className={styles.filterGrid}>
          <div className={styles.filterField}>
            <span className={styles.filterLabel}>SQL Server Instance</span>
            <Combobox<string>
              width={26}
              options={servers}
              value={selectedServer || null}
              onChange={(opt) =>
                updateParams((p) => {
                  setOptionalParam(p, 'server', opt?.value);
                  p.delete('db');
                  p.delete('queryHash');
                })
              }
              placeholder="Select a server..."
              isClearable
            />
          </div>

          <div className={styles.filterField}>
            <span className={styles.filterLabel}>Database(s)</span>
            <MultiCombobox<string>
              width={30}
              options={dbOptions}
              value={selectedDatabases}
              onChange={(opts) => updateParams((p) => setCSVParam(p, 'db', opts.map((o) => o.value)))}
              placeholder={selectedServer ? 'All databases' : 'Select server first'}
              disabled={!selectedServer}
            />
          </div>

          <div className={styles.filterField}>
            <span className={styles.filterLabel}>Issues</span>
            <MultiCombobox<string>
              width={30}
              options={ISSUE_OPTIONS}
              value={selectedIssues}
              onChange={(opts) => updateParams((p) => setCSVParam(p, 'issues', opts.map((o) => o.value)))}
              placeholder="All queries"
            />
          </div>

          <div className={styles.filterField} style={{ minWidth: 110 }}>
            <span className={styles.filterLabel}>Min Execs</span>
            <Input
              type="number"
              width={14}
              min={0}
              value={minExecs || ''}
              onChange={(e) => {
                const v = Number(e.currentTarget.value);
                updateParams((p) => setOptionalParam(p, 'minExecs', v > 0 ? String(v) : null));
              }}
              placeholder="0"
            />
          </div>

          <div className={styles.filterField} style={{ flex: 1, minWidth: 220 }}>
            <span className={styles.filterLabel}>Search SQL / Query Hash</span>
            <Input
              prefix={<Search size={14} />}
              value={searchQuery}
              onChange={(e) => updateParams((p) => setOptionalParam(p, 'q', e.currentTarget.value))}
              placeholder="Filter by SQL text, table, query hash..."
            />
          </div>
        </div>

        <div className={styles.quickRow}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 16, flexWrap: 'wrap' }}>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
              <Switch
                value={onlyWithIssues}
                onChange={(e) => updateParams((p) => setOptionalParam(p, 'onlyIssues', e.currentTarget.checked ? '1' : null))}
              />
              <span>Only queries with issues</span>
            </label>
          </div>

          {hasActiveFilters && (
            <Button
              size="sm"
              variant="secondary"
              fill="text"
              onClick={() =>
                updateParams((p) => {
                  p.delete('db');
                  p.delete('issues');
                  p.delete('onlyIssues');
                  p.delete('minExecs');
                  p.delete('q');
                })
              }
            >
              <X size={13} />
              <span style={{ marginLeft: 4 }}>Clear Filters</span>
            </Button>
          )}
        </div>
      </div>

      {!selectedServer ? (
        <div className={styles.emptyPrompt}>
          Select a SQL Server instance above to explore query execution metrics.
        </div>
      ) : loading && metrics.length === 0 ? (
        <LoadingPlaceholder text="Loading query metrics..." />
      ) : (
        <>
          <div className={styles.kpiGrid}>
            <div className={styles.kpiCard}>
              <div className={styles.kpiLabel}>Distinct Queries</div>
              <div className={styles.kpiValue}>{kpis.totalQueries.toLocaleString()}</div>
            </div>
            <div className={styles.kpiCard}>
              <div className={styles.kpiLabel}>Total Executions</div>
              <div className={styles.kpiValue}>{kpis.totalExecs.toLocaleString()}</div>
            </div>
            <div className={styles.kpiCard}>
              <div className={styles.kpiLabel}>Total CPU Time</div>
              <div className={styles.kpiValue}>{formatDurationMs(kpis.totalCpuMs)}</div>
            </div>
            <div className={styles.kpiCard}>
              <div className={styles.kpiLabel}>Total Logical Reads</div>
              <div className={styles.kpiValue}>{kpis.totalReads.toLocaleString()}</div>
            </div>
            <button
              type="button"
              className={`${styles.kpiCardBtn} ${onlyWithIssues ? styles.kpiCardActive : ''}`}
              aria-pressed={onlyWithIssues}
              title="Click to toggle queries with detected issues"
              onClick={() => updateParams((p) => setOptionalParam(p, 'onlyIssues', onlyWithIssues ? null : '1'))}
            >
              <div className={styles.kpiLabel}>Flagged / Spilling Queries</div>
              <div className={styles.kpiValue} style={{ color: kpis.spillQueries > 0 ? '#e02f44' : undefined }}>
                {kpis.flaggedQueries} / {kpis.spillQueries}
              </div>
            </button>
          </div>

          <QueryMetricsTable
            metrics={filteredMetrics}
            aggMode={aggMode}
            onAggModeChange={handleAggModeChange}
            sortField={sortField}
            sortDir={sortDir}
            onSortChange={handleSortChange}
            onSelectMetric={(item) =>
              updateParams(
                (p) => {
                  p.set('queryHash', item.query_hash);
                  setOptionalParam(p, 'queryDb', item.database || null);
                },
                { push: true }
              )
            }
            getPlanAnalysisUrl={getPlanAnalysisUrl}
            getSnapshotsUrl={getSnapshotsUrl}
            selectedDatabases={selectedDatabases}
            selectedIssues={selectedIssues}
            onToggleDatabase={(db) => updateParams((p) => toggleCSVParam(p, 'db', db))}
            onToggleIssue={(issue) => updateParams((p) => toggleCSVParam(p, 'issues', issue))}
            filterKey={`${selectedServer}\0${dbParam}\0${issuesParam}\0${onlyWithIssues ? '1' : '0'}\0${minExecs}\0${searchQuery}`}
          />
        </>
      )}

      {selectedServer && selectedQueryHash && (
        <Drawer
          title="Query Metrics & Execution History"
          size="lg"
          onClose={() =>
            updateParams((p) => {
              p.delete('queryHash');
              p.delete('queryDb');
              p.delete('tab');
            })
          }
        >
          <div className={styles.drawerContent}>
            <QueryMetricDrawer
              queryHash={selectedQueryHash}
              database={selectedQueryDb}
              metric={selectedMetric}
              metricLoading={metricSummaryLoading}
              server={selectedServer}
              timeRange={timeRange}
              activeTab={drawerTab}
              onTabChange={(tab) => updateParams((p) => setOptionalParam(p, 'tab', tab === 'details' ? null : tab))}
              navSlot={
                <DrawerNavControls
                  currentIndex={currentMetricIndex}
                  total={sortedFilteredMetrics.length}
                  itemLabel="query"
                  onPrev={() => {
                    const prev = sortedFilteredMetrics[currentMetricIndex - 1];
                    if (prev) {
                      updateParams(
                        (p) => {
                          p.set('queryHash', prev.query_hash);
                          setOptionalParam(p, 'queryDb', prev.database || null);
                        },
                        { push: true }
                      );
                    }
                  }}
                  onNext={() => {
                    const next = sortedFilteredMetrics[currentMetricIndex + 1];
                    if (next) {
                      updateParams(
                        (p) => {
                          p.set('queryHash', next.query_hash);
                          setOptionalParam(p, 'queryDb', next.database || null);
                        },
                        { push: true }
                      );
                    }
                  }}
                />
              }
              getPlanAnalysisUrl={getPlanAnalysisUrl}
              getSnapshotsUrl={getSnapshotsUrl}
              getSnapshotSampleUrl={getSnapshotSampleUrl}
              getDeadlocksUrl={getDeadlocksUrl}
            />
          </div>
        </Drawer>
      )}
    </PluginPage>
  );
};

export default PageThree;
