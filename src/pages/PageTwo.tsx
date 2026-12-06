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
import { Activity, BarChart3, RefreshCw, Search, ShieldAlert, X } from 'lucide-react';
import { DetailsTabId, QueryDetailsComponent } from '../components/QueryDetails/Details';
import { DrawerNavControls } from '../components/DrawerNavControls';
import { NavLinkButton } from '../components/NavLinkButton';
import { PlanAnalysisItem, PlanAnalysisResponse } from '../components/PlanAnalysis/types';
import {
  PlanAnalysisTable,
  PlanSortField,
  SortDirection,
  sortPlanAnalysisItems,
} from '../components/PlanAnalysis/PlanAnalysisTable';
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

const ISSUE_TYPE_OPTIONS: Array<ComboboxOption<string>> = [
  { label: 'Implicit Conversion (Seek Plan)', value: 'seek_plan_convert' },
  { label: 'Missing Index', value: 'missing_index' },
  { label: 'Implicit Conversion (Cardinality)', value: 'cardinality_convert' },
  { label: 'Implicit Conversion (Any)', value: 'implicit_conversion' },
  { label: 'Large Table Scan', value: 'large_table_scan' },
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
    flex-wrap: wrap;
    align-items: flex-end;
    gap: ${theme.spacing(1.5)};
  `,
  filterField: css`
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 180px;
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

const PageTwo = () => {
  const styles = useStyles2(getStyles);
  const [searchParams, setSearchParams] = useSearchParams();

  // URL-derived state
  const selectedServer = searchParams.get('server') || '';
  const dbParam = searchParams.get('db') || '';
  const issuesParam = searchParams.get('issues') || '';
  const selectedDatabases = useMemo(() => parseCSVString(dbParam), [dbParam]);
  const selectedIssues = useMemo(() => parseCSVString(issuesParam), [issuesParam]);
  const onlyWithLocks = searchParams.get('onlyLocks') === '1';
  const searchQuery = searchParams.get('q') || '';
  const sortField = (searchParams.get('sort') as PlanSortField) || 'related_lock_count';
  const sortDir: SortDirection = searchParams.get('dir') === 'asc' ? 'asc' : 'desc';
  const drawerSnapId = searchParams.get('snapId') || '';
  const drawerSampleId = searchParams.get('sampleId') || '';
  const rawDrawerTab = searchParams.get('tab');
  const drawerInitialTab: DetailsTabId =
    rawDrawerTab === 'overview' || rawDrawerTab === 'blocking' || rawDrawerTab === 'history' ? rawDrawerTab : 'plan';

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
  const plansRequestKey = selectedServer
    ? `${selectedServer}\0${startIso}\0${endIso}\0${dbParam}\0${issuesParam}\0${refreshCounter}`
    : '';

  const [serversState, setServersState] = useState<{
    key: string;
    servers: Array<ComboboxOption<string>>;
    error: string | null;
  }>({ key: '', servers: [], error: null });
  const [plansState, setPlansState] = useState<{
    key: string;
    plans: PlanAnalysisItem[];
    availableDatabases: string[];
    error: string | null;
  }>({ key: '', plans: [], availableDatabases: [], error: null });

  const servers = serversState.servers;
  const serversError = serversState.key === serversRequestKey ? serversState.error : null;
  const plans = useMemo(
    () => (plansRequestKey && plansState.key === plansRequestKey ? plansState.plans : []),
    [plansRequestKey, plansState]
  );
  const availableDatabases = useMemo(
    () => (plansRequestKey && plansState.key === plansRequestKey ? plansState.availableDatabases : []),
    [plansRequestKey, plansState]
  );
  const loading = Boolean(plansRequestKey) && plansState.key !== plansRequestKey;
  const error = plansRequestKey && plansState.key === plansRequestKey ? plansState.error : null;

  const handleRefresh = useCallback(() => {
    refreshTimeRange();
    setRefreshCounter((c) => c + 1);
  }, [refreshTimeRange]);

  // Load servers for time range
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

  // Auto-select single server if none is chosen
  useEffect(() => {
    if (!selectedServer && servers.length === 1) {
      updateParams((p) => p.set('server', servers[0].value));
    }
  }, [selectedServer, servers, updateParams]);

  // Load plan analysis items
  useEffect(() => {
    if (!plansRequestKey) {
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
    if (selectedIssues.length > 0) {
      params.set('issueTags', selectedIssues.join(','));
    }
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const response: Observable<FetchResponse<PlanAnalysisResponse>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/planAnalysis?${params.toString()}`,
      });
      sub = response.subscribe({
        next: (result) => {
          if (!cancelled) {
            setPlansState({
              key: plansRequestKey,
              plans: result.data?.plans || [],
              availableDatabases: result.data?.available_databases || [],
              error: null,
            });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setPlansState((prev) => ({
              ...prev,
              key: plansRequestKey,
              plans: [],
              error: extractErrorMessage(err, 'Failed to load execution plans'),
            }));
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setPlansState((prev) => ({
            ...prev,
            key: plansRequestKey,
            plans: [],
            error: extractErrorMessage(err, 'Failed to load execution plans'),
          }));
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [selectedServer, startIso, endIso, selectedDatabases, selectedIssues, plansRequestKey]);

  // Client-side refinements (locks toggle + search across SQL / convert expression / missing index table)
  const filteredPlans = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return plans.filter((item) => {
      if (onlyWithLocks && item.related_lock_count <= 0) {
        return false;
      }
      if (q) {
        const haystacks = [
          item.text,
          item.database,
          item.query_hash,
          item.trace_id || '',
          ...(item.converts ?? []).map((c) => `${c.convert_issue} ${c.expression}`),
          ...(item.missing_indexes ?? []).map((m) => `${m.schema}.${m.table} ${(m.equality_columns ?? []).join(' ')}`),
        ];
        if (!haystacks.some((h) => h.toLowerCase().includes(q))) {
          return false;
        }
      }
      return true;
    });
  }, [plans, onlyWithLocks, searchQuery]);

  const sortedFilteredPlans = useMemo(
    () => sortPlanAnalysisItems(filteredPlans, sortField, sortDir),
    [filteredPlans, sortField, sortDir]
  );

  const currentPlanIndex = useMemo(() => {
    if (!drawerSnapId || !drawerSampleId) {
      return -1;
    }
    return sortedFilteredPlans.findIndex((p) => p.snap_id === drawerSnapId && p.sample_id === drawerSampleId);
  }, [sortedFilteredPlans, drawerSnapId, drawerSampleId]);

  // KPI summary over currently filtered plans
  const kpis = useMemo(() => {
    let seekPlanCount = 0;
    let missingIndexCount = 0;
    let totalLocks = 0;
    for (const p of filteredPlans) {
      if ((p.issue_tags ?? []).includes('seek_plan_convert')) {
        seekPlanCount++;
      }
      if ((p.issue_tags ?? []).includes('missing_index')) {
        missingIndexCount++;
      }
      totalLocks += p.related_lock_count || 0;
    }
    return {
      total: filteredPlans.length,
      seekPlanCount,
      missingIndexCount,
      totalLocks,
    };
  }, [filteredPlans]);

  const dbOptions = useMemo<Array<ComboboxOption<string>>>(() => {
    const merged = new Set([...availableDatabases, ...selectedDatabases]);
    return Array.from(merged)
      .sort()
      .map((db) => ({ label: db, value: db }));
  }, [availableDatabases, selectedDatabases]);

  const handleSortChange = (field: PlanSortField) => {
    updateParams((p) => {
      if (sortField === field) {
        p.set('dir', sortDir === 'desc' ? 'asc' : 'desc');
      } else {
        p.set('sort', field);
        p.set('dir', 'desc');
      }
    });
  };

  const hasActiveFilters =
    selectedDatabases.length > 0 || selectedIssues.length > 0 || onlyWithLocks || searchQuery.length > 0;

  return (
    <PluginPage>
      <div className={styles.headerRow}>
        <div>
          <h2 style={{ margin: '0 0 4px 0' }}>Plan Analysis Explorer</h2>
          <p style={{ margin: 0 }}>
            Filter problematic execution plans by database, Seek Plan implicit conversions, missing indexes, and lock impact.
          </p>
        </div>

        <div className={styles.headerRight}>
          <NavLinkButton
            variant="secondary"
            fill="outline"
            to={`${prefixRoute(ROUTES.Snapshots)}${buildPreservedNavSearch(searchParams)}`}
          >
            <Activity size={14} />
            <span style={{ marginLeft: 6 }}>Snapshots View</span>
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
              width={28}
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
            <span className={styles.filterLabel}>Database(s)</span>
            <MultiCombobox<string>
              width={32}
              options={dbOptions}
              value={selectedDatabases}
              onChange={(opts) => updateParams((p) => setCSVParam(p, 'db', opts.map((o) => o.value)))}
              placeholder={selectedServer ? 'All databases' : 'Select server first'}
              disabled={!selectedServer}
            />
          </div>

          <div className={styles.filterField}>
            <span className={styles.filterLabel}>Issue Types</span>
            <MultiCombobox<string>
              width={36}
              options={ISSUE_TYPE_OPTIONS}
              value={selectedIssues}
              onChange={(opts) => updateParams((p) => setCSVParam(p, 'issues', opts.map((o) => o.value)))}
              placeholder="All issue types"
            />
          </div>

          <div className={styles.filterField} style={{ flex: 1, minWidth: 220 }}>
            <span className={styles.filterLabel}>Search SQL / Expression / Table</span>
            <Input
              prefix={<Search size={14} />}
              value={searchQuery}
              onChange={(e) => updateParams((p) => setOptionalParam(p, 'q', e.currentTarget.value))}
              placeholder="Filter by SQL text, CONVERT_IMPLICIT, table..."
            />
          </div>
        </div>

        <div className={styles.quickRow}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 16, flexWrap: 'wrap' }}>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
              <Switch
                value={onlyWithLocks}
                onChange={(e) => updateParams((p) => setOptionalParam(p, 'onlyLocks', e.currentTarget.checked ? '1' : null))}
              />
              <span>Only plans with related locks</span>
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
                  p.delete('onlyLocks');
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
          Select a SQL Server instance above to analyze execution plans.
        </div>
      ) : loading && plans.length === 0 ? (
        <LoadingPlaceholder text="Analyzing execution plans..." />
      ) : (
        <>
          <div className={styles.kpiGrid}>
            <div className={styles.kpiCard}>
              <div className={styles.kpiLabel}>Problematic Plans</div>
              <div className={styles.kpiValue}>{kpis.total}</div>
            </div>
            <button
              type="button"
              className={`${styles.kpiCardBtn} ${selectedIssues.includes('seek_plan_convert') ? styles.kpiCardActive : ''}`}
              aria-pressed={selectedIssues.includes('seek_plan_convert')}
              title="Click to filter by Seek Plan implicit conversions"
              onClick={() => updateParams((p) => toggleCSVParam(p, 'issues', 'seek_plan_convert'))}
            >
              <div className={styles.kpiLabel}>Seek Plan Conversions</div>
              <div className={styles.kpiValue} style={{ color: kpis.seekPlanCount > 0 ? '#e02f44' : undefined }}>
                {kpis.seekPlanCount}
              </div>
            </button>
            <button
              type="button"
              className={`${styles.kpiCardBtn} ${selectedIssues.includes('missing_index') ? styles.kpiCardActive : ''}`}
              aria-pressed={selectedIssues.includes('missing_index')}
              title="Click to filter by Missing Index warnings"
              onClick={() => updateParams((p) => toggleCSVParam(p, 'issues', 'missing_index'))}
            >
              <div className={styles.kpiLabel}>Missing Indexes</div>
              <div className={styles.kpiValue} style={{ color: kpis.missingIndexCount > 0 ? '#ff9830' : undefined }}>
                {kpis.missingIndexCount}
              </div>
            </button>
            <button
              type="button"
              className={`${styles.kpiCardBtn} ${onlyWithLocks ? styles.kpiCardActive : ''}`}
              aria-pressed={onlyWithLocks}
              title="Click to toggle plans with related locks"
              onClick={() => updateParams((p) => setOptionalParam(p, 'onlyLocks', onlyWithLocks ? null : '1'))}
            >
              <div className={styles.kpiLabel}>Related Lock Events</div>
              <div className={styles.kpiValue} style={{ color: kpis.totalLocks > 0 ? '#e02f44' : undefined }}>
                {kpis.totalLocks}
              </div>
            </button>
          </div>

          <PlanAnalysisTable
            plans={filteredPlans}
            sortField={sortField}
            sortDir={sortDir}
            onSortChange={handleSortChange}
            onSelectPlan={(item) =>
              updateParams(
                (p) => {
                  p.set('snapId', item.snap_id);
                  p.set('sampleId', item.sample_id);
                },
                { push: true }
              )
            }
            getSnapshotUrl={(snapId, sampleId) =>
              `${prefixRoute(ROUTES.Snapshots)}${buildPreservedNavSearch(searchParams, {
                snapId,
                sampleId,
              })}`
            }
            getQueryMetricsUrl={(queryHash, database) =>
              `${prefixRoute(ROUTES.QueryMetrics)}${buildPreservedNavSearch(searchParams, {
                queryHash,
                queryDb: database || null,
                db: null,
              })}`
            }
            selectedDatabases={selectedDatabases}
            selectedIssues={selectedIssues}
            onToggleDatabase={(db) => updateParams((p) => toggleCSVParam(p, 'db', db))}
            onToggleIssue={(issue) => updateParams((p) => toggleCSVParam(p, 'issues', issue))}
            filterKey={`${selectedServer}\0${dbParam}\0${issuesParam}\0${onlyWithLocks ? '1' : '0'}\0${searchQuery}`}
            timeRange={timeRange}
          />
        </>
      )}

      {drawerSnapId && drawerSampleId && (
        <Drawer
          title="Query & Execution Plan Details"
          size="lg"
          onClose={() =>
            updateParams((p) => {
              p.delete('snapId');
              p.delete('sampleId');
              p.delete('tab');
            })
          }
        >
          <div className={styles.drawerContent}>
            <QueryDetailsComponent
              snapID={drawerSnapId}
              sampleID={drawerSampleId}
              timeRange={timeRange}
              server={selectedServer}
              initialTab={drawerInitialTab}
              onTabChange={(tab) => updateParams((p) => setOptionalParam(p, 'tab', tab === 'plan' ? null : tab))}
              navSlot={
                <DrawerNavControls
                  currentIndex={currentPlanIndex}
                  total={sortedFilteredPlans.length}
                  itemLabel="plan"
                  onPrev={() => {
                    const prev = sortedFilteredPlans[currentPlanIndex - 1];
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
                    const next = sortedFilteredPlans[currentPlanIndex + 1];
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
              getSnapshotUrl={(snapId, sampleId) =>
                `${prefixRoute(ROUTES.Snapshots)}${buildPreservedNavSearch(searchParams, {
                  snapId,
                  sampleId: sampleId || null,
                })}`
              }
              getQueryMetricsUrl={(queryHash, database) =>
                `${prefixRoute(ROUTES.QueryMetrics)}${buildPreservedNavSearch(searchParams, {
                  queryHash,
                  queryDb: database || null,
                  db: null,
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

export default PageTwo;
