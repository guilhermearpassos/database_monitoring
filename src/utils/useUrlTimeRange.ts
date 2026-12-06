import { useCallback, useState } from 'react';
import { TimeRange } from '@grafana/data';
import {
  applyTimeRangeToSearchParams,
  parseTimeRangeFromSearchParams,
  resolveTimeRange,
  serializeTimeRangePoint,
} from './urlState';

function getUrlRangeKey(params: URLSearchParams): string {
  const from = params.get('from') || 'now-1h';
  const to = params.get('to') || 'now';
  return `${from}\0${to}`;
}

/**
 * Manages a Grafana TimeRange synced with URL `from`/`to` search params.
 * - Re-syncs automatically when `from`/`to` change externally (e.g., browser Back/Forward or SPA deep links).
 * - Preserves exact resolved timestamps across unrelated URL param changes (drawers, sorting, filters)
 *   so tables never spuriously re-fetch.
 */
export function useUrlTimeRange(
  searchParams: URLSearchParams,
  updateParams: (mutator: (next: URLSearchParams) => void) => void
) {
  const urlKey = getUrlRangeKey(searchParams);
  const [state, setState] = useState<{ urlKey: string; range: TimeRange }>(() => ({
    urlKey,
    range: parseTimeRangeFromSearchParams(searchParams),
  }));

  if (state.urlKey !== urlKey) {
    setState({
      urlKey,
      range: parseTimeRangeFromSearchParams(searchParams),
    });
  }

  const handleTimeRangeChange = useCallback(
    (next: TimeRange, onBeforeUpdate?: (params: URLSearchParams) => void) => {
      const nextKey = `${serializeTimeRangePoint(next.raw.from, next.from)}\0${serializeTimeRangePoint(next.raw.to, next.to)}`;
      setState({ urlKey: nextKey, range: next });
      updateParams((p) => {
        applyTimeRangeToSearchParams(p, next);
        onBeforeUpdate?.(p);
      });
    },
    [updateParams]
  );

  const refreshTimeRange = useCallback(() => {
    setState((prev) => ({
      ...prev,
      range: resolveTimeRange(prev.range),
    }));
  }, []);

  return {
    timeRange: state.range,
    handleTimeRangeChange,
    refreshTimeRange,
  };
}
