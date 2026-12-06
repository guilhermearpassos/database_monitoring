import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { FetchResponse, getBackendSrv, PluginPage } from '@grafana/runtime';
import { Observable } from 'rxjs';
import {
  Alert,
  Button,
  Card,
  Combobox,
  ComboboxOption,
  Drawer,
  Input,
  LoadingPlaceholder,
  MultiCombobox,
  RadioButtonGroup,
  Switch,
  TimeRangePicker,
  Tooltip,
  useStyles2,
} from '@grafana/ui';
import {
  DataFrame,
  EventBusSrv,
  FieldType,
  GrafanaTheme2,
  LoadingState,
  MutableDataFrame,
  TimeRange,
} from '@grafana/data';
import { css } from '@emotion/css';
import { BarChart3, FileSearch, RefreshCw, Search, ShieldAlert, X } from 'lucide-react';
import { MyGraph } from './graph';
import { DetailsTabId, QueryDetailsComponent } from '../components/QueryDetails/Details';
import { DrawerNavControls } from '../components/DrawerNavControls';
import { NavLinkButton } from '../components/NavLinkButton';
import { SnapshotSampleItem, SnapshotSummaryItem } from '../components/Snapshots/types';
import {
  SnapshotSampleFilters,
  SnapshotSampleTab,
  SnapshotSortField,
  SnapshotsTable,
  SortDirection,
} from '../components/Snapshots/SnapshotsTable';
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

const DEFAULT_SAMPLE_STATUSES = ['background', 'runnable', 'running', 'sleeping', 'suspended'];

const AUTO_REFRESH_OPTIONS: Array<ComboboxOption<number>> = [
  { label: 'Auto-refresh: Off', value: 0 },
  { label: 'Every 10s', value: 10000 },
  { label: 'Every 30s', value: 30000 },
  { label: 'Every 1m', value: 60000 },
];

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
    align-items: flex-end;
    flex-wrap: wrap;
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
  section: css`
    margin-bottom: ${theme.spacing(2.5)};
  `,
  chartContainer: css`
    height: 40vh;
    min-height: 280px;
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

function buildActivityDataFrame(
  summaries: SnapshotSummaryItem[],
  timeRange: TimeRange,
  metric: 'connections' | 'wait_time_ms'
): DataFrame[] {
  if (summaries.length === 0) {
    return [];
  }
  const MAX_POINTS = 1000;
  const fromMs = timeRange.from.valueOf();
  const toMs = timeRange.to.valueOf();
  const spanMs = Math.max(0, toMs - fromMs);
  const intervalMs = Math.max(60_000, Math.ceil(spanMs / Math.max(1, MAX_POINTS - 1)));
  const points = Math.min(MAX_POINTS, Math.max(1, Math.floor(spanMs / intervalMs) + 1));

  const times: number[] = [];
  for (let i = 0; i < points; i++) {
    times.push(fromMs + i * intervalMs);
  }

  const seriesByWait = new Map<string, number[]>();
  for (const sum of summaries) {
    const tsMs = new Date(sum.timestamp).getTime();
    if (!Number.isFinite(tsMs)) {
      continue;
    }
    const idx = Math.floor((tsMs - fromMs) / intervalMs);
    if (!Number.isFinite(idx) || idx < 0 || idx >= points) {
      continue;
    }
    const source = metric === 'wait_time_ms' ? sum.time_ms_by_wait_event : sum.connections_by_wait_event;
    for (const [rawWait, val] of Object.entries(source || {})) {
      const key = rawWait === '' ? 'cpu' : rawWait;
      let arr = seriesByWait.get(key);
      if (!arr) {
        arr = new Array<number>(points).fill(0);
        seriesByWait.set(key, arr);
      }
      arr[idx] = Math.max(arr[idx], val);
    }
  }

  const frame = new MutableDataFrame({
    name: metric === 'wait_time_ms' ? 'Wait Time (ms) by Wait Event' : 'Active Connections by Wait Event',
    fields: [{ name: 'time', type: FieldType.time, values: times }],
  });

  for (const [waitKey, values] of seriesByWait.entries()) {
    frame.addField({ name: waitKey, type: FieldType.number, values });
  }

  return [frame];
}

const PageOne = () => {
  const styles = useStyles2(getStyles);
  const [searchParams, setSearchParams] = useSearchParams();
  const panelEventBus = useMemo(() => new EventBusSrv(), []);

  // URL-derived state
  const selectedServer = searchParams.get('server') || '';
  const dbParam = searchParams.get('db') || '';
  const selectedDatabases = useMemo(() => parseCSVString(dbParam), [dbParam]);
  const sampleStatus = searchParams.get('sampleStatus') || '';
  const sampleQuery = searchParams.get('q') || '';
  const onlyLockingSamples = searchParams.get('onlyLocking') === '1';
  const sampleTab: SnapshotSampleTab = searchParams.get('sampleTab') === 'blocking' ? 'blocking' : 'samples';
  const expandedSnapId = searchParams.get('snapId') || null;
  const drawerSampleId = searchParams.get('sampleId') || '';
  const rawDrawerTab = searchParams.get('tab');
  const drawerInitialTab: DetailsTabId =
    rawDrawerTab === 'plan' || rawDrawerTab === 'blocking' || rawDrawerTab === 'history' ? rawDrawerTab : 'overview';
  const onlyBlocking = searchParams.get('onlyBlocking') === '1';
  const waitFilter = searchParams.get('wait') || '';
  const chartMetric: 'connections' | 'wait_time_ms' =
    searchParams.get('metric') === 'wait_time_ms' ? 'wait_time_ms' : 'connections';
  const sortField = (searchParams.get('sort') as SnapshotSortField) || 'timestamp';
  const sortDir: SortDirection = searchParams.get('dir') === 'asc' ? 'asc' : 'desc';

  const [discoveredSampleMeta, setDiscoveredSampleMeta] = useState<{
    server: string;
    databases: string[];
    statuses: string[];
  }>({ server: '', databases: [], statuses: [] });
  const [visibleSamples, setVisibleSamples] = useState<SnapshotSampleItem[]>([]);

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
  const summariesRequestKey = selectedServer ? `${selectedServer}\0${startIso}\0${endIso}\0${refreshCounter}` : '';

  const [serversState, setServersState] = useState<{
    key: string;
    servers: Array<ComboboxOption<string>>;
    error: string | null;
  }>({ key: '', servers: [], error: null });
  const [summariesState, setSummariesState] = useState<{
    key: string;
    data: SnapshotSummaryItem[];
    error: string | null;
  }>({ key: '', data: [], error: null });

  const servers = serversState.servers;
  const serversError = serversState.key === serversRequestKey ? serversState.error : null;
  const summaries = useMemo(
    () => (summariesRequestKey && summariesState.key === summariesRequestKey ? summariesState.data : []),
    [summariesRequestKey, summariesState]
  );
  const loading = Boolean(summariesRequestKey) && summariesState.key !== summariesRequestKey;
  const error = summariesRequestKey && summariesState.key === summariesRequestKey ? summariesState.error : null;

  const handleRefresh = useCallback(() => {
    refreshTimeRange();
    setRefreshCounter((c) => c + 1);
  }, [refreshTimeRange]);

  // Auto-refresh interval
  useEffect(() => {
    if (!autoRefreshMs || !selectedServer) {
      return;
    }
    const id = window.setInterval(() => {
      handleRefresh();
    }, autoRefreshMs);
    return () => window.clearInterval(id);
  }, [autoRefreshMs, selectedServer, handleRefresh]);

  // Load servers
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

  // Auto-select single server if none chosen
  useEffect(() => {
    if (!selectedServer && servers.length === 1) {
      updateParams((p) => p.set('server', servers[0].value));
    }
  }, [selectedServer, servers, updateParams]);

  // Load snapshot summaries (used for both chart and table -> single round trip!)
  useEffect(() => {
    if (!summariesRequestKey) {
      return;
    }
    let cancelled = false;
    const params = new URLSearchParams({
      server: selectedServer,
      start: startIso,
      end: endIso,
    });
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const response: Observable<FetchResponse<SnapshotSummaryItem[]>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/snapshotSummaries?${params.toString()}`,
      });
      sub = response.subscribe({
        next: (result) => {
          if (!cancelled) {
            setSummariesState({ key: summariesRequestKey, data: result.data || [], error: null });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setSummariesState({
              key: summariesRequestKey,
              data: [],
              error: extractErrorMessage(err, 'Failed to load snapshots'),
            });
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setSummariesState({
            key: summariesRequestKey,
            data: [],
            error: extractErrorMessage(err, 'Failed to load snapshots'),
          });
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [selectedServer, startIso, endIso, summariesRequestKey]);

  const waitEventOptions = useMemo<Array<ComboboxOption<string>>>(() => {
    const set = new Set<string>();
    for (const s of summaries) {
      for (const rawKey of Object.keys(s.connections_by_wait_event || {})) {
        set.add(rawKey === '' ? 'cpu' : rawKey);
      }
    }
    return Array.from(set)
      .sort()
      .map((w) => ({ label: w, value: w }));
  }, [summaries]);

  const handleDiscoveredSampleMeta = useCallback(
    (databases: string[], statuses: string[]) => {
      setDiscoveredSampleMeta((prev) => {
        if (
          prev.server === selectedServer &&
          prev.databases.join('\0') === databases.join('\0') &&
          prev.statuses.join('\0') === statuses.join('\0')
        ) {
          return prev;
        }
        return { server: selectedServer, databases, statuses };
      });
    },
    [selectedServer]
  );

  const dbOptions = useMemo<Array<ComboboxOption<string>>>(() => {
    const discovered = discoveredSampleMeta.server === selectedServer ? discoveredSampleMeta.databases : [];
    const merged = new Set([...discovered, ...selectedDatabases]);
    return Array.from(merged)
      .sort()
      .map((db) => ({ label: db, value: db }));
  }, [discoveredSampleMeta, selectedServer, selectedDatabases]);

  const statusOptions = useMemo<Array<ComboboxOption<string>>>(() => {
    const discovered = discoveredSampleMeta.server === selectedServer ? discoveredSampleMeta.statuses : [];
    const merged = new Set([...DEFAULT_SAMPLE_STATUSES, ...discovered, ...(sampleStatus ? [sampleStatus] : [])]);
    return Array.from(merged)
      .sort()
      .map((s) => ({ label: s, value: s }));
  }, [discoveredSampleMeta, selectedServer, sampleStatus]);

  const sampleFilters = useMemo<SnapshotSampleFilters>(
    () => ({
      databases: selectedDatabases,
      status: sampleStatus,
      onlyLocking: onlyLockingSamples,
      text: sampleQuery,
    }),
    [selectedDatabases, sampleStatus, onlyLockingSamples, sampleQuery]
  );

  const handleVisibleSamplesChange = useCallback((samples: SnapshotSampleItem[]) => {
    setVisibleSamples((prev) => {
      if (prev.length === samples.length && prev.every((s, i) => s.sample_id === samples[i].sample_id && s.snap_id === samples[i].snap_id)) {
        return prev;
      }
      return samples;
    });
  }, []);

  const activeSampleList = useMemo(
    () => (expandedSnapId ? visibleSamples.filter((s) => s.snap_id === expandedSnapId) : []),
    [visibleSamples, expandedSnapId]
  );
  const currentSampleIndex = useMemo(
    () => (drawerSampleId ? activeSampleList.findIndex((s) => s.sample_id === drawerSampleId) : -1),
    [activeSampleList, drawerSampleId]
  );

  const handleClearSampleFilters = useCallback(() => {
    updateParams((p) => {
      p.delete('db');
      p.delete('sampleStatus');
      p.delete('onlyLocking');
      p.delete('q');
    });
  }, [updateParams]);

  const filteredSummaries = useMemo(() => {
    return summaries.filter((s) => {
      if (onlyBlocking && s.blockers <= 0 && s.waiters <= 0) {
        return false;
      }
      if (waitFilter) {
        const key = waitFilter === 'cpu' ? '' : waitFilter;
        const hasWait =
          (s.connections_by_wait_event && (s.connections_by_wait_event[key] ?? s.connections_by_wait_event[waitFilter] ?? 0) > 0);
        if (!hasWait) {
          return false;
        }
      }
      return true;
    });
  }, [summaries, onlyBlocking, waitFilter]);

  const chartFrames = useMemo(
    () => buildActivityDataFrame(filteredSummaries, timeRange, chartMetric),
    [filteredSummaries, timeRange, chartMetric]
  );

  const handleSortChange = (field: SnapshotSortField) => {
    updateParams((p) => {
      if (sortField === field) {
        p.set('dir', sortDir === 'desc' ? 'asc' : 'desc');
      } else {
        p.set('sort', field);
        p.set('dir', 'desc');
      }
    });
  };

  const hasFilters =
    onlyBlocking ||
    Boolean(waitFilter) ||
    selectedDatabases.length > 0 ||
    Boolean(sampleStatus) ||
    onlyLockingSamples ||
    sampleQuery.length > 0;

  return (
    <PluginPage>
      <div className={styles.headerRow}>
        <div>
          <h2 style={{ margin: '0 0 4px 0' }}>SQL Database Monitoring</h2>
          <p style={{ margin: 0 }}>
            Monitor active sessions, wait events, blocking chains, and execution plans across your SQL Server instances.
          </p>
        </div>

        <div className={styles.headerRight}>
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
            to={`${prefixRoute(ROUTES.QueryMetrics)}${buildPreservedNavSearch(searchParams)}`}
          >
            <BarChart3 size={14} />
            <span style={{ marginLeft: 6 }}>Query Metrics</span>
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
        <Alert title="Error" severity="error" className={styles.section}>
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
                  p.delete('snapId');
                  p.delete('sampleId');
                })
              }
              placeholder="Select a server..."
              isClearable
            />
          </div>

          <div className={styles.filterField}>
            <Tooltip content="Filters samples inside every opened snapshot (persists across snapshots and page navigation)">
              <span className={styles.filterLabel}>Database(s)</span>
            </Tooltip>
            <MultiCombobox<string>
              width={28}
              options={dbOptions}
              value={selectedDatabases}
              onChange={(opts) => updateParams((p) => setCSVParam(p, 'db', opts.map((o) => o.value)))}
              placeholder={selectedServer ? 'All databases' : 'Select server first'}
              disabled={!selectedServer}
              createCustomValue
              isClearable
            />
          </div>

          <div className={styles.filterField}>
            <span className={styles.filterLabel}>Wait Event</span>
            <Combobox<string>
              width={24}
              options={waitEventOptions}
              value={waitFilter || null}
              onChange={(opt) => updateParams((p) => setOptionalParam(p, 'wait', opt?.value))}
              placeholder="All wait events"
              disabled={!selectedServer}
              isClearable
            />
          </div>

          <div className={styles.filterField}>
            <span className={styles.filterLabel}>Sample Status</span>
            <Combobox<string>
              width={20}
              options={statusOptions}
              value={sampleStatus || null}
              onChange={(opt) => updateParams((p) => setOptionalParam(p, 'sampleStatus', opt?.value))}
              placeholder="All statuses"
              disabled={!selectedServer}
              createCustomValue
              isClearable
            />
          </div>

          <div className={styles.filterField} style={{ flex: 1, minWidth: 220 }}>
            <span className={styles.filterLabel}>Search Samples</span>
            <Input
              prefix={<Search size={14} />}
              value={sampleQuery}
              onChange={(e) => updateParams((p) => setOptionalParam(p, 'q', e.currentTarget.value))}
              placeholder="Search SQL, session, user, wait, traceId..."
              disabled={!selectedServer}
            />
          </div>
        </div>

        <div className={styles.quickRow}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 16, flexWrap: 'wrap' }}>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
              <Switch
                value={onlyBlocking}
                onChange={(e) =>
                  updateParams((p) => setOptionalParam(p, 'onlyBlocking', e.currentTarget.checked ? '1' : null))
                }
              />
              <span>Only snapshots with blockers / waiters</span>
            </label>

            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
              <Switch
                value={onlyLockingSamples}
                onChange={(e) =>
                  updateParams((p) => setOptionalParam(p, 'onlyLocking', e.currentTarget.checked ? '1' : null))
                }
                disabled={!selectedServer}
              />
              <span>Blocking / Blocked samples only</span>
            </label>
          </div>

          {hasFilters && (
            <Button
              size="sm"
              variant="secondary"
              fill="text"
              onClick={() =>
                updateParams((p) => {
                  p.delete('onlyBlocking');
                  p.delete('wait');
                  p.delete('db');
                  p.delete('sampleStatus');
                  p.delete('onlyLocking');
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
          Select a SQL Server instance above to view database activity and snapshots.
        </div>
      ) : (
        <>
          <div className={styles.section}>
            <Card>
              <Card.Heading>Database Activity Over Time</Card.Heading>
              <Card.Actions>
                <RadioButtonGroup<'connections' | 'wait_time_ms'>
                  size="sm"
                  options={[
                    { label: 'Active Connections', value: 'connections' },
                    { label: 'Wait Time (ms)', value: 'wait_time_ms' },
                  ]}
                  value={chartMetric}
                  onChange={(val) => updateParams((p) => setOptionalParam(p, 'metric', val === 'connections' ? null : val))}
                />
              </Card.Actions>
              <Card.Description>
                <div className={styles.chartContainer}>
                  {loading && summaries.length === 0 ? (
                    <LoadingPlaceholder text="Loading activity chart..." />
                  ) : chartFrames.length > 0 ? (
                    <MyGraph
                      data={chartFrames}
                      loadingState={loading ? LoadingState.Loading : LoadingState.Done}
                      eventBus={panelEventBus}
                      timeRange={timeRange}
                      onTimeRangeChange={handleTimeRangeChange}
                      unit={chartMetric === 'wait_time_ms' ? 'ms' : 'short'}
                    />
                  ) : (
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', height: '100%' }}>
                      <p>No activity data available for the selected range.</p>
                    </div>
                  )}
                </div>
              </Card.Description>
            </Card>
          </div>

          <div className={styles.section}>
            {loading && summaries.length === 0 ? (
              <LoadingPlaceholder text="Loading snapshots..." />
            ) : (
              <SnapshotsTable
                key={selectedServer}
                summaries={filteredSummaries}
                sortField={sortField}
                sortDir={sortDir}
                onSortChange={handleSortChange}
                expandedSnapId={expandedSnapId}
                onToggleExpand={(snapId) =>
                  updateParams((p) => {
                    if (expandedSnapId === snapId) {
                      p.delete('snapId');
                    } else {
                      p.set('snapId', snapId);
                    }
                  })
                }
                onSelectSample={(snapId, sampleId) =>
                  updateParams(
                    (p) => {
                      p.set('snapId', snapId);
                      p.set('sampleId', sampleId);
                    },
                    { push: true }
                  )
                }
                timeRange={timeRange}
                sampleFilters={sampleFilters}
                sampleTab={sampleTab}
                onSampleTabChange={(tab) =>
                  updateParams((p) => setOptionalParam(p, 'sampleTab', tab === 'samples' ? null : tab))
                }
                onClearSampleFilters={handleClearSampleFilters}
                onDiscoveredSampleMeta={handleDiscoveredSampleMeta}
                activeWaitFilter={waitFilter}
                onToggleWaitFilter={(w) =>
                  updateParams((p) => setOptionalParam(p, 'wait', waitFilter === w ? null : w))
                }
                onToggleDatabase={(db) => updateParams((p) => toggleCSVParam(p, 'db', db))}
                onVisibleSamplesChange={handleVisibleSamplesChange}
                filterKey={`${onlyBlocking ? '1' : '0'}\0${waitFilter}`}
                getQueryMetricsUrl={(queryHash, database) =>
                  `${prefixRoute(ROUTES.QueryMetrics)}${buildPreservedNavSearch(searchParams, {
                    queryHash,
                    queryDb: database || null,
                    db: null,
                  })}`
                }
              />
            )}
          </div>
        </>
      )}

      {expandedSnapId && drawerSampleId && (
        <Drawer
          title="Query Sample Details"
          size="lg"
          onClose={() =>
            updateParams((p) => {
              p.delete('sampleId');
              p.delete('tab');
            })
          }
        >
          <div className={styles.drawerContent}>
            <QueryDetailsComponent
              snapID={expandedSnapId}
              sampleID={drawerSampleId}
              timeRange={timeRange}
              server={selectedServer}
              initialTab={drawerInitialTab}
              onTabChange={(tab) =>
                updateParams((p) => setOptionalParam(p, 'tab', tab === 'overview' ? null : tab))
              }
              navSlot={
                <DrawerNavControls
                  currentIndex={currentSampleIndex}
                  total={activeSampleList.length}
                  itemLabel="sample"
                  onPrev={() => {
                    const prev = activeSampleList[currentSampleIndex - 1];
                    if (prev) {
                      updateParams(
                        (p) => {
                          p.set('snapId', prev.snap_id);
                          p.set('sampleId', prev.sample_id);
                        },
                        { push: true }
                      );
                    }
                  }}
                  onNext={() => {
                    const next = activeSampleList[currentSampleIndex + 1];
                    if (next) {
                      updateParams(
                        (p) => {
                          p.set('snapId', next.snap_id);
                          p.set('sampleId', next.sample_id);
                        },
                        { push: true }
                      );
                    }
                  }}
                />
              }
              onSelectSample={(snapId, sampleId) =>
                updateParams(
                  (p) => {
                    p.set('snapId', snapId);
                    p.set('sampleId', sampleId);
                  },
                  { push: true }
                )
              }
              getQueryMetricsUrl={(queryHash, database) =>
                `${prefixRoute(ROUTES.QueryMetrics)}${buildPreservedNavSearch(searchParams, {
                  queryHash,
                  queryDb: database || null,
                  db: null,
                })}`
              }
              getPlanAnalysisUrl={(queryHash, database) =>
                `${prefixRoute(ROUTES.PlanAnalysis)}${buildPreservedNavSearch(searchParams, {
                  q: queryHash,
                  db: database || null,
                })}`
              }
              getDeadlocksUrl={(queryHash) =>
                `${prefixRoute(ROUTES.Deadlocks)}${buildPreservedNavSearch(searchParams, {
                  queryHash,
                  db: null,
                })}`
              }
            />
          </div>
        </Drawer>
      )}
    </PluginPage>
  );
};

export default PageOne;
