export interface QueryMetricItem {
  query_hash: string;
  text: string;
  database: string;
  last_execution_time: string;
  last_elapsed_ms: number;
  execution_count: number;
  total_elapsed_ms: number;
  avg_elapsed_ms: number;
  total_worker_ms: number;
  avg_worker_ms: number;
  total_clr_ms: number;
  total_logical_reads: number;
  avg_logical_reads: number;
  total_physical_reads: number;
  avg_physical_reads: number;
  total_logical_writes: number;
  avg_logical_writes: number;
  total_rows: number;
  avg_rows: number;
  total_spills: number;
  avg_spills: number;
  total_grant_kb: number;
  avg_grant_kb: number;
  avg_used_grant_kb: number;
  avg_ideal_grant_kb: number;
  memory_grant_waste_pct: number;
  avg_dop: number;
  cpu_share_pct: number;
  elapsed_share_pct: number;
  reads_share_pct: number;
  issue_flags: string[];
}

export interface QueryMetricsResponse {
  metrics: QueryMetricItem[];
  available_databases: string[];
}

export interface QueryMetricsSeriesPoint {
  timestamp: string;
  query_plan_hash?: string;
  plan_handle?: string;
  execution_count: number;
  total_elapsed_ms: number;
  avg_elapsed_ms: number;
  total_worker_ms: number;
  avg_worker_ms: number;
  total_logical_reads: number;
  avg_logical_reads: number;
  avg_physical_reads: number;
  avg_logical_writes: number;
  avg_rows: number;
  total_spills: number;
  avg_spills: number;
  avg_grant_kb: number;
  avg_used_grant_kb: number;
}

export interface QueryPlanSummary {
  plan_handle: string;
  query_plan_hash: string;
  first_seen?: string;
  last_seen?: string;
  sample_count: number;
  has_xml: boolean;
  analyzed: boolean;
  missing_indexes: number;
  implicit_conversions: number;
  large_table_scans: number;
  has_problems: boolean;
  execution_count: number;
  total_worker_ms: number;
  avg_worker_ms: number;
  total_elapsed_ms: number;
  avg_elapsed_ms: number;
  total_logical_reads: number;
  avg_logical_reads: number;
  total_spills: number;
  avg_grant_kb: number;
  avg_used_grant_kb: number;
  avg_dop: number;
}

export interface QueryPlansResponse {
  plans: QueryPlanSummary[];
}

export interface QueryPlanShapeGroup {
  shapeKey: string;
  shortLabel: string;
  queryPlanHash: string;
  color: string;
  representativeHandle: string;
  handles: QueryPlanSummary[];
  firstSeen?: string;
  lastSeen?: string;
  sampleCount: number;
  hasXml: boolean;
  executionCount: number;
  totalWorkerMs: number;
  avgWorkerMs: number;
  totalElapsedMs: number;
  avgElapsedMs: number;
  totalLogicalReads: number;
  avgLogicalReads: number;
  totalSpills: number;
  avgGrantKb: number;
  avgUsedGrantKb: number;
  avgDop: number;
  missingIndexes: number;
  implicitConversions: number;
  largeTableScans: number;
  hasProblems: boolean;
}

export interface QueryWaitEventStat {
  wait_type: string;
  sample_count: number;
  total_wait_ms: number;
  avg_wait_ms: number;
  share_pct: number;
}

export interface QueryCallerStat {
  program_name: string;
  login_name: string;
  host_name: string;
  database_name: string;
  plan_handles: string[];
  sample_count: number;
  avg_elapsed_ms: number;
}

export interface QuerySampleBrief {
  sample_id: string;
  snap_id: string;
  timestamp: string;
  session_id: string;
  status: string;
  wait_event: string;
  wait_time_ms: number;
  elapsed_ms: number;
  plan_handle: string;
  database: string;
  program_name: string;
  host_name: string;
  login_name: string;
  is_blocked: boolean;
  is_blocker: boolean;
  blocked_by: string;
  trace_id: string;
}

export interface QuerySamplesByHashResponse {
  samples: QuerySampleBrief[];
  wait_events: QueryWaitEventStat[];
  callers: QueryCallerStat[];
  total_samples: number;
}

export const PLAN_SHAPE_COLORS = [
  '#73bf69',
  '#5794f2',
  '#b877d9',
  '#f2495c',
  '#ff9830',
  '#56c2d6',
  '#fade2a',
  '#f29191',
];

function normalizePlanHash(hash?: string): string {
  const trimmed = (hash ?? '').trim();
  if (/^0x/i.test(trimmed)) {
    return `0x${trimmed.slice(2).toUpperCase()}`;
  }
  return trimmed;
}

export function groupPlansByShape(plans: QueryPlanSummary[]): QueryPlanShapeGroup[] {
  const byKey = new Map<string, QueryPlanSummary[]>();
  for (const p of plans) {
    const normalizedHash = normalizePlanHash(p.query_plan_hash);
    const key = normalizedHash || p.plan_handle || 'legacy';
    const existing = byKey.get(key);
    if (existing) {
      existing.push(p);
    } else {
      byKey.set(key, [p]);
    }
  }

  const groups: QueryPlanShapeGroup[] = [];
  for (const [shapeKey, handles] of byKey.entries()) {
    let firstSeen: string | undefined;
    let lastSeen: string | undefined;
    let sampleCount = 0;
    let executionCount = 0;
    let totalWorkerMs = 0;
    let totalElapsedMs = 0;
    let totalLogicalReads = 0;
    let totalSpills = 0;
    let weightedGrantKb = 0;
    let weightedUsedGrantKb = 0;
    let weightedDop = 0;
    let missingIndexes = 0;
    let implicitConversions = 0;
    let largeTableScans = 0;
    let hasProblems = false;
    let hasXml = false;
    let repHandle = '';
    let queryPlanHash = '';

    for (const h of handles) {
      if (h.first_seen && (!firstSeen || h.first_seen < firstSeen)) {
        firstSeen = h.first_seen;
      }
      if (h.last_seen && (!lastSeen || h.last_seen > lastSeen)) {
        lastSeen = h.last_seen;
      }
      if (!queryPlanHash && h.query_plan_hash) {
        queryPlanHash = normalizePlanHash(h.query_plan_hash);
      }
      sampleCount += h.sample_count;
      executionCount += h.execution_count;
      totalWorkerMs += h.total_worker_ms;
      totalElapsedMs += h.total_elapsed_ms;
      totalLogicalReads += h.total_logical_reads;
      totalSpills += h.total_spills;
      const w = h.execution_count > 0 ? h.execution_count : 1;
      weightedGrantKb += h.avg_grant_kb * w;
      weightedUsedGrantKb += h.avg_used_grant_kb * w;
      weightedDop += h.avg_dop * w;
      missingIndexes = Math.max(missingIndexes, h.missing_indexes);
      implicitConversions = Math.max(implicitConversions, h.implicit_conversions);
      largeTableScans = Math.max(largeTableScans, h.large_table_scans);
      if (h.has_problems) {
        hasProblems = true;
      }
      if (h.has_xml) {
        hasXml = true;
        if (!repHandle) {
          repHandle = h.plan_handle;
        }
      } else if (!repHandle && h.plan_handle) {
        repHandle = h.plan_handle;
      }
    }

    const denom = executionCount > 0 ? executionCount : Math.max(1, handles.length);
    groups.push({
      shapeKey,
      shortLabel: '',
      queryPlanHash,
      color: PLAN_SHAPE_COLORS[0],
      representativeHandle: repHandle,
      handles,
      firstSeen,
      lastSeen,
      sampleCount,
      hasXml,
      executionCount,
      totalWorkerMs,
      avgWorkerMs: executionCount > 0 ? totalWorkerMs / executionCount : 0,
      totalElapsedMs,
      avgElapsedMs: executionCount > 0 ? totalElapsedMs / executionCount : 0,
      totalLogicalReads,
      avgLogicalReads: executionCount > 0 ? totalLogicalReads / executionCount : 0,
      totalSpills,
      avgGrantKb: weightedGrantKb / denom,
      avgUsedGrantKb: weightedUsedGrantKb / denom,
      avgDop: weightedDop / denom,
      missingIndexes,
      implicitConversions,
      largeTableScans,
      hasProblems,
    });
  }

  // Sort fastest/healthiest or highest-volume consistently: best avgWorkerMs first (or most samples if no execs)
  groups.sort((a, b) => {
    if (a.executionCount > 0 && b.executionCount > 0 && a.avgWorkerMs !== b.avgWorkerMs) {
      return a.avgWorkerMs - b.avgWorkerMs;
    }
    if (b.executionCount !== a.executionCount) {
      return b.executionCount - a.executionCount;
    }
    return b.sampleCount - a.sampleCount;
  });

  return groups.map((g, i) => ({
    ...g,
    shortLabel: `S${i + 1}`,
    color: PLAN_SHAPE_COLORS[i % PLAN_SHAPE_COLORS.length],
  }));
}

export type QueryMetricsAggregationMode = 'total' | 'avg';

export type QueryMetricsSortField =
  | 'total_elapsed_ms'
  | 'avg_elapsed_ms'
  | 'total_worker_ms'
  | 'avg_worker_ms'
  | 'execution_count'
  | 'total_logical_reads'
  | 'avg_logical_reads'
  | 'total_physical_reads'
  | 'total_spills'
  | 'avg_spills'
  | 'total_grant_kb'
  | 'avg_grant_kb'
  | 'avg_rows'
  | 'last_execution_time';

const TOTAL_TO_AVG_SORT: Partial<Record<QueryMetricsSortField, QueryMetricsSortField>> = {
  total_elapsed_ms: 'avg_elapsed_ms',
  total_worker_ms: 'avg_worker_ms',
  total_logical_reads: 'avg_logical_reads',
  total_spills: 'avg_spills',
  total_grant_kb: 'avg_grant_kb',
};

const AVG_TO_TOTAL_SORT: Partial<Record<QueryMetricsSortField, QueryMetricsSortField>> = {
  avg_elapsed_ms: 'total_elapsed_ms',
  avg_worker_ms: 'total_worker_ms',
  avg_logical_reads: 'total_logical_reads',
  avg_spills: 'total_spills',
  avg_grant_kb: 'total_grant_kb',
};

export function mapSortFieldToAggregationMode(
  field: QueryMetricsSortField,
  mode: QueryMetricsAggregationMode
): QueryMetricsSortField {
  return (mode === 'avg' ? TOTAL_TO_AVG_SORT[field] : AVG_TO_TOTAL_SORT[field]) ?? field;
}

export type SortDirection = 'asc' | 'desc';

export interface MetricIssueMeta {
  value: string;
  label: string;
  shortLabel: string;
  severity: 'error' | 'warning' | 'info';
  description: string;
}

export const METRIC_ISSUE_FLAGS: MetricIssueMeta[] = [
  {
    value: 'spills',
    label: 'TempDB Spills',
    shortLabel: 'Spills',
    severity: 'error',
    description: 'Sort or hash operators spilled to TempDB (insufficient memory grant or bad row estimate).',
  },
  {
    value: 'memory_overgrant',
    label: 'Severe Memory Over-Grant',
    shortLabel: 'Mem Overgrant',
    severity: 'warning',
    description: 'Granted >=10 MB per execution with >=80% unused memory (severe cardinality overestimate).',
  },
];

const ISSUE_META_MAP: Record<string, MetricIssueMeta> = Object.fromEntries(
  METRIC_ISSUE_FLAGS.map((m) => [m.value, m])
);

export function getMetricIssueMeta(flag: string): MetricIssueMeta {
  return (
    ISSUE_META_MAP[flag] ?? {
      value: flag,
      label: flag,
      shortLabel: flag,
      severity: 'info',
      description: flag,
    }
  );
}
