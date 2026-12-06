import React, { useEffect, useMemo, useState } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2, TimeRange } from '@grafana/data';
import { FetchResponse, getBackendSrv } from '@grafana/runtime';
import { Alert, Button, LoadingPlaceholder, Tooltip, useStyles2 } from '@grafana/ui';
import { ExternalLink } from 'lucide-react';
import { Observable } from 'rxjs';
import { TempoTraceLink } from '../TempoTraceLink';
import { NavLinkButton } from '../NavLinkButton';
import { QueryPlanShapeGroup, QuerySamplesByHashResponse } from './types';
import { formatDurationMs } from '../../utils/sqlHelpers';
import { extractErrorMessage, resolveTimeRange } from '../../utils/urlState';
import { getWaitEventColor } from '../../utils/wait_event_colors';

const getStyles = (theme: GrafanaTheme2) => ({
  grid2: css`
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: ${theme.spacing(1.5)};
    @media (max-width: 960px) {
      grid-template-columns: 1fr;
    }
  `,
  card: css`
    background: ${theme.colors.background.secondary};
    border: 1px solid ${theme.colors.border.weak};
    border-radius: ${theme.shape.radius.default};
    padding: ${theme.spacing(1.5)};
    overflow-x: auto;
  `,
  header: css`
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: ${theme.spacing(1)};
    margin-bottom: ${theme.spacing(1.25)};
  `,
  flex: css`
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  `,
  stackBar: css`
    display: flex;
    height: 14px;
    border-radius: 4px;
    overflow: hidden;
    gap: 2px;
    margin-bottom: ${theme.spacing(1.25)};
  `,
  barTrack: css`
    height: 6px;
    border-radius: 3px;
    background: ${theme.colors.background.canvas};
    overflow: hidden;
    margin-top: 3px;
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
      padding: 6px 8px;
      border-bottom: 1px solid ${theme.colors.border.weak};
      vertical-align: middle;
    }
  `,
  mono: css`
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
  `,
  truncatedId: css`
    font-family: ${theme.typography.fontFamilyMonospace};
    font-size: 11px;
    display: inline-block;
    max-width: 140px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  `,
  num: css`
    text-align: right;
    font-family: ${theme.typography.fontFamilyMonospace};
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  `,
  dot: css`
    width: 9px;
    height: 9px;
    border-radius: 50%;
    display: inline-block;
  `,
  pill: css`
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 6px;
    border-radius: 999px;
    font-size: 10px;
    font-family: ${theme.typography.fontFamilyMonospace};
    border: 1px solid ${theme.colors.border.medium};
    background: ${theme.colors.background.primary};
  `,
});

export const QuerySamplesPanel: React.FC<{
  server: string;
  queryHash: string;
  timeRange: TimeRange;
  mode: 'waits_callers' | 'samples';
  shapes: QueryPlanShapeGroup[];
  filterPlanHandle: string;
  onFilterPlanHandle: (handle: string) => void;
  getSnapshotSampleUrl?: (snapId: string, sampleId: string, tab?: 'overview' | 'blocking') => string;
}> = ({
  server,
  queryHash,
  timeRange,
  mode,
  shapes,
  filterPlanHandle,
  onFilterPlanHandle,
  getSnapshotSampleUrl,
}) => {
  const styles = useStyles2(getStyles);
  const resolved = useMemo(() => resolveTimeRange(timeRange), [timeRange]);
  const startIso = resolved.from.toISOString();
  const endIso = resolved.to.toISOString();
  const requestKey =
    server && queryHash ? `${server}\0${queryHash}\0${startIso}\0${endIso}\0${filterPlanHandle}` : '';

  const [state, setState] = useState<{
    key: string;
    data: QuerySamplesByHashResponse | null;
    error: string | null;
  }>({ key: '', data: null, error: null });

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
      limit: '100',
    });
    if (filterPlanHandle) {
      params.set('planHandle', filterPlanHandle);
    }
    let sub: { unsubscribe: () => void } | undefined;
    try {
      const obs: Observable<FetchResponse<QuerySamplesByHashResponse>> = getBackendSrv().fetch({
        url: `/api/plugins/guilhermearpassos-sqlsights-app/resources/querySamples?${params.toString()}`,
      });
      sub = obs.subscribe({
        next: (res) => {
          if (!cancelled) {
            setState({ key: requestKey, data: res.data || null, error: null });
          }
        },
        error: (err) => {
          if (!cancelled) {
            setState({ key: requestKey, data: null, error: extractErrorMessage(err, 'Failed to load query samples') });
          }
        },
      });
    } catch (err) {
      Promise.resolve().then(() => {
        if (!cancelled) {
          setState({ key: requestKey, data: null, error: extractErrorMessage(err, 'Failed to load query samples') });
        }
      });
    }
    return () => {
      cancelled = true;
      sub?.unsubscribe();
    };
  }, [server, queryHash, startIso, endIso, filterPlanHandle, requestKey]);

  const shapeByHandle = useMemo(() => {
    const map = new Map<string, QueryPlanShapeGroup>();
    for (const s of shapes) {
      for (const h of s.handles) {
        if (h.plan_handle) {
          map.set(h.plan_handle, s);
        }
      }
    }
    return map;
  }, [shapes]);

  const loading = Boolean(requestKey) && state.key !== requestKey;
  const error = state.key === requestKey ? state.error : null;
  const data = state.key === requestKey ? state.data : null;

  const filterBar = (
    <div className={styles.header}>
      <div className={styles.flex}>
        <strong style={{ fontSize: 12 }}>
          Scope:{' '}
          {filterPlanHandle ? (
            <>
              {shapeByHandle.get(filterPlanHandle)?.shortLabel || 'Plan'} (
              <Tooltip content={filterPlanHandle}>
                <span className={styles.truncatedId} title={filterPlanHandle}>
                  {filterPlanHandle}
                </span>
              </Tooltip>
              )
            </>
          ) : (
            `All Plans (${data?.total_samples ?? 0} samples)`
          )}
        </strong>
      </div>
      <div className={styles.flex}>
        <Button
          size="sm"
          variant={!filterPlanHandle ? 'primary' : 'secondary'}
          fill="outline"
          onClick={() => onFilterPlanHandle('')}
        >
          All
        </Button>
        {shapes
          .filter((s) => s.representativeHandle)
          .map((s) => (
            <Button
              key={s.shapeKey}
              size="sm"
              variant={filterPlanHandle === s.representativeHandle ? 'primary' : 'secondary'}
              fill="outline"
              onClick={() => onFilterPlanHandle(s.representativeHandle)}
            >
              <span className={styles.dot} style={{ background: s.color, marginRight: 5 }} />
              {s.shortLabel}
            </Button>
          ))}
      </div>
    </div>
  );

  if (loading) {
    return (
      <div>
        {filterBar}
        <LoadingPlaceholder text="Loading query-scoped samples, wait events, and callers..." />
      </div>
    );
  }
  if (error) {
    return (
      <div>
        {filterBar}
        <Alert title="Failed to load samples" severity="error">
          {error}
        </Alert>
      </div>
    );
  }
  if (!data || data.total_samples === 0) {
    return (
      <div>
        {filterBar}
        <Alert title="No Active Samples Captured" severity="info">
          This query did not appear in a 10-second active snapshot during the selected window (fast queries often finish
          between snapshot polls).
        </Alert>
      </div>
    );
  }

  if (mode === 'waits_callers') {
    return (
      <div>
        {filterBar}
        <div className={styles.grid2}>
          <div className={styles.card}>
            <div className={styles.header}>
              <strong style={{ fontSize: 13 }}>Wait Events ({data.total_samples} samples)</strong>
            </div>
            <div className={styles.stackBar}>
              {data.wait_events.map((w) => (
                <div
                  key={w.wait_type}
                  style={{
                    width: `${Math.max(2, w.share_pct)}%`,
                    background: `rgba(${getWaitEventColor(w.wait_type)})`,
                  }}
                  title={`${w.wait_type}: ${w.share_pct.toFixed(1)}%`}
                />
              ))}
            </div>
            {data.wait_events.map((w) => (
              <div key={w.wait_type} style={{ marginBottom: 8 }}>
                <div className={styles.header} style={{ marginBottom: 0 }}>
                  <span className={styles.flex}>
                    <span className={styles.dot} style={{ background: `rgba(${getWaitEventColor(w.wait_type)})` }} />
                    <span className={styles.mono}>{w.wait_type}</span>
                  </span>
                  <span className={styles.mono}>
                    <strong>{w.share_pct.toFixed(1)}%</strong> ({w.sample_count} · avg {formatDurationMs(w.avg_wait_ms)})
                  </span>
                </div>
                <div className={styles.barTrack}>
                  <div
                    style={{
                      width: `${w.share_pct}%`,
                      height: '100%',
                      background: `rgba(${getWaitEventColor(w.wait_type)})`,
                    }}
                  />
                </div>
              </div>
            ))}
          </div>

          <div className={styles.card}>
            <div className={styles.header}>
              <strong style={{ fontSize: 13 }}>Calling Applications &amp; Logins ({data.callers.length})</strong>
            </div>
            <table className={styles.table}>
              <thead>
                <tr>
                  <th>Program / Host</th>
                  <th>DB / Login</th>
                  <th>Plans</th>
                  <th className={styles.num}>Samples</th>
                  <th className={styles.num}>Avg Elapsed</th>
                </tr>
              </thead>
              <tbody>
                {data.callers.map((c, idx) => (
                  <tr key={`${c.program_name}-${c.login_name}-${idx}`}>
                    <td>
                      <div className={styles.mono}>
                        <strong>{c.program_name}</strong>
                      </div>
                      {c.host_name && (
                        <div className={styles.mono} style={{ opacity: 0.7 }}>
                          {c.host_name}
                        </div>
                      )}
                    </td>
                    <td className={styles.mono}>
                      {c.database_name || '—'} · {c.login_name || '—'}
                    </td>
                    <td>
                      <div className={styles.flex}>
                        {c.plan_handles.slice(0, 4).map((h) => {
                          const sh = shapeByHandle.get(h);
                          return (
                            <Tooltip key={h} content={h}>
                              <span
                                className={styles.pill}
                                style={{ cursor: 'pointer' }}
                                title={h}
                                onClick={() => onFilterPlanHandle(h)}
                              >
                                {sh && <span className={styles.dot} style={{ background: sh.color }} />}
                                {sh ? (
                                  sh.shortLabel
                                ) : (
                                  <span className={styles.truncatedId} style={{ maxWidth: 100 }}>
                                    {h}
                                  </span>
                                )}
                              </span>
                            </Tooltip>
                          );
                        })}
                      </div>
                    </td>
                    <td className={styles.num}>{c.sample_count}</td>
                    <td className={styles.num}>{formatDurationMs(c.avg_elapsed_ms)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div>
      {filterBar}
      <div className={styles.card}>
        <div className={styles.header}>
          <strong style={{ fontSize: 13 }}>
            Recent Active Samples (showing {data.samples.length} of {data.total_samples})
          </strong>
        </div>
        <table className={styles.table}>
          <thead>
            <tr>
              <th>Timestamp</th>
              <th>Plan</th>
              <th>SPID / Status</th>
              <th>Wait Event</th>
              <th className={styles.num}>Elapsed</th>
              <th>Caller</th>
              <th>Tempo Trace</th>
              {getSnapshotSampleUrl && <th>Snapshot</th>}
            </tr>
          </thead>
          <tbody>
            {data.samples.map((s) => {
              const sh = shapeByHandle.get(s.plan_handle);
              const hasBlocking = Boolean(s.is_blocked || s.is_blocker);
              return (
                <tr key={`${s.snap_id}-${s.sample_id}`}>
                  <td className={styles.mono}>{new Date(s.timestamp).toLocaleTimeString()}</td>
                  <td>
                    {s.plan_handle ? (
                      <Tooltip content={s.plan_handle}>
                        <span className={styles.pill} title={s.plan_handle}>
                          {sh && <span className={styles.dot} style={{ background: sh.color }} />}
                          {sh ? (
                            sh.shortLabel
                          ) : (
                            <span className={styles.truncatedId} style={{ maxWidth: 110 }}>
                              {s.plan_handle}
                            </span>
                          )}
                        </span>
                      </Tooltip>
                    ) : (
                      '—'
                    )}
                  </td>
                  <td className={styles.mono}>
                    SPID {s.session_id} · {s.status}
                    {s.is_blocked ? ` (blocked by ${s.blocked_by})` : ''}
                    {s.is_blocker ? ' (BLOCKER)' : ''}
                  </td>
                  <td className={styles.mono}>{s.wait_event || 'RUNNING'}</td>
                  <td className={styles.num}>{formatDurationMs(s.elapsed_ms)}</td>
                  <td className={styles.mono}>{s.program_name || s.host_name || '—'}</td>
                  <td>{s.trace_id ? <TempoTraceLink traceId={s.trace_id} timeRange={timeRange} compact /> : '—'}</td>
                  {getSnapshotSampleUrl && (
                    <td style={{ whiteSpace: 'nowrap' }}>
                      {s.snap_id && s.sample_id ? (
                        <NavLinkButton
                          size="sm"
                          variant={hasBlocking ? 'destructive' : 'secondary'}
                          fill="outline"
                          to={getSnapshotSampleUrl(s.snap_id, s.sample_id, hasBlocking ? 'blocking' : 'overview')}
                        >
                          <ExternalLink size={12} />
                          <span style={{ marginLeft: 5 }}>{hasBlocking ? 'Blocking Chain' : 'Open Snapshot'}</span>
                        </NavLinkButton>
                      ) : (
                        '—'
                      )}
                    </td>
                  )}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
};
