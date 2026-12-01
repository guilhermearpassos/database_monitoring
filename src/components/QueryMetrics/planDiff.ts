import { ParsedExecutionPlan, StatisticsInfo } from '../ExecutionPlanTree/plan';
import { PlanNode } from '../ExecutionPlanTree/planNode';

export interface FlatPlanNode {
  matchKey: string;
  depth: number;
  node: PlanNode;
  physicalOp: string;
  logicalOp: string;
  objectLabel: string;
  indexLabel: string;
  warnings: string[];
}

export type NodeDiffStatus = 'same' | 'changed' | 'worse' | 'better' | 'only_a' | 'only_b';

export interface AlignedNodeDiff {
  key: string;
  status: NodeDiffStatus;
  nodeA?: FlatPlanNode;
  nodeB?: FlatPlanNode;
}

export interface KeyValueDiffRow {
  label: string;
  valueA: string;
  valueB: string;
  changed: boolean;
}

export interface StatDiffRow {
  key: string;
  table: string;
  statA?: StatisticsInfo;
  statB?: StatisticsInfo;
  changed: boolean;
  staleInB: boolean;
}

export interface ExecutionPlanDiffResult {
  nodesA: FlatPlanNode[];
  nodesB: FlatPlanNode[];
  alignedNodes: AlignedNodeDiff[];
  alignedByKey: Record<string, AlignedNodeDiff>;
  changedNodeCount: number;
  parameterDiffs: KeyValueDiffRow[];
  setOptionDiffs: KeyValueDiffRow[];
  metadataDiffs: KeyValueDiffRow[];
  statsDiffs: StatDiffRow[];
}

function formatObjectLabel(node: PlanNode): string {
  const d = node.details;
  if (!d) {
    return '';
  }
  if (d.remote_object) {
    return d.remote_object;
  }
  const parts = [d.schema, d.table].filter(Boolean);
  return parts.join('.');
}

function collectSubtreeObjects(node: PlanNode, out: Set<string>): void {
  const obj = formatObjectLabel(node);
  if (obj) {
    out.add(obj);
  }
  for (const child of node.nodes ?? []) {
    collectSubtreeObjects(child, out);
  }
}

export function flattenPlanNodes(roots: PlanNode[]): FlatPlanNode[] {
  const out: FlatPlanNode[] = [];
  const keyCounts = new Map<string, number>();

  const walk = (node: PlanNode, depth: number) => {
    const physicalOp = node.header?.physical_op || node.name || 'Operator';
    const logicalOp = node.header?.logical_op || '';
    const objectLabel = formatObjectLabel(node);
    const indexLabel = node.details?.index || '';
    const warnings = node.details?.warnings ?? [];

    // Anchor non-table operators by the sorted set of tables in their subtree so
    // join-input swaps (e.g. Left Outer Join <-> Right Outer Join) still match
    // identical subtrees 1:1 instead of flagging false-positive diffs.
    let baseKey: string;
    if (objectLabel) {
      baseKey = `obj:${objectLabel}${node.details?.is_lookup ? ':lookup' : ''}`;
    } else {
      const subObjs = new Set<string>();
      collectSubtreeObjects(node, subObjs);
      const scope = subObjs.size > 0 ? `@${Array.from(subObjs).sort().join('+')}` : '';
      if (/join|nested loops|hash match|merge join/i.test(physicalOp)) {
        baseKey = `op:join${scope}`;
      } else if (/sort/i.test(physicalOp)) {
        baseKey = `op:sort${scope}`;
      } else if (/parallelism/i.test(physicalOp)) {
        baseKey = `op:parallelism${scope}`;
      } else if (/aggregate/i.test(physicalOp)) {
        baseKey = `op:aggregate${scope}`;
      } else {
        baseKey = `op:${physicalOp.toLowerCase()}${scope}`;
      }
    }

    const occ = (keyCounts.get(baseKey) ?? 0) + 1;
    keyCounts.set(baseKey, occ);
    const matchKey = occ === 1 ? baseKey : `${baseKey}#${occ}`;

    out.push({
      matchKey,
      depth,
      node,
      physicalOp,
      logicalOp,
      objectLabel,
      indexLabel,
      warnings,
    });

    for (const child of node.nodes ?? []) {
      walk(child, depth + 1);
    }
  };

  for (const r of roots ?? []) {
    walk(r, 0);
  }
  return out;
}

function classifyNodePair(a?: FlatPlanNode, b?: FlatPlanNode): NodeDiffStatus {
  if (a && !b) {
    return 'only_a';
  }
  if (!a && b) {
    return 'only_b';
  }
  if (!a || !b) {
    return 'same';
  }
  const opChanged = a.physicalOp !== b.physicalOp || a.indexLabel !== b.indexLabel;
  if (opChanged) {
    return b.node.subtree_cost > a.node.subtree_cost * 1.05
      ? 'worse'
      : b.node.subtree_cost < a.node.subtree_cost * 0.95
        ? 'better'
        : 'changed';
  }
  const logicalChanged = a.logicalOp !== b.logicalOp;
  const rowsA = a.node.estimated_rows || 0;
  const rowsB = b.node.estimated_rows || 0;
  const rowsShifted = Math.abs(rowsB - rowsA) / Math.max(1, rowsA) > 0.5;
  const warnChanged = a.warnings.join('|') !== b.warnings.join('|');
  const predChanged = (a.node.details?.predicate || '') !== (b.node.details?.predicate || '');
  const seekChanged = (a.node.details?.seek_predicates ?? []).join('|') !== (b.node.details?.seek_predicates ?? []).join('|');
  if (logicalChanged || rowsShifted || warnChanged || predChanged || seekChanged) {
    return 'changed';
  }
  return 'same';
}

function formatKb(kb?: number): string {
  if (!kb || kb <= 0) {
    return '0 KB';
  }
  if (kb >= 1024) {
    return `${(kb / 1024).toFixed(1)} MB`;
  }
  return `${kb.toLocaleString()} KB`;
}

export function diffExecutionPlans(planA: ParsedExecutionPlan, planB: ParsedExecutionPlan): ExecutionPlanDiffResult {
  const flatA = flattenPlanNodes(planA.nodes ?? []);
  const flatB = flattenPlanNodes(planB.nodes ?? []);

  const mapA = new Map(flatA.map((n) => [n.matchKey, n]));
  const mapB = new Map(flatB.map((n) => [n.matchKey, n]));
  const orderedKeys: string[] = [];
  const seen = new Set<string>();
  for (const n of flatA) {
    if (!seen.has(n.matchKey)) {
      seen.add(n.matchKey);
      orderedKeys.push(n.matchKey);
    }
  }
  for (const n of flatB) {
    if (!seen.has(n.matchKey)) {
      seen.add(n.matchKey);
      orderedKeys.push(n.matchKey);
    }
  }

  const alignedNodes: AlignedNodeDiff[] = orderedKeys.map((key) => {
    const nodeA = mapA.get(key);
    const nodeB = mapB.get(key);
    return {
      key,
      status: classifyNodePair(nodeA, nodeB),
      nodeA,
      nodeB,
    };
  });
  const changedNodeCount = alignedNodes.filter((n) => n.status !== 'same').length;

  // Compile-time parameters diff
  const ccA = planA.compile_context;
  const ccB = planB.compile_context;
  const paramsA = new Map((ccA?.parameters ?? []).map((p) => [p.name, p]));
  const paramsB = new Map((ccB?.parameters ?? []).map((p) => [p.name, p]));
  const paramNames = Array.from(new Set([...paramsA.keys(), ...paramsB.keys()])).sort();
  const parameterDiffs: KeyValueDiffRow[] = paramNames.map((name) => {
    const pa = paramsA.get(name);
    const pb = paramsB.get(name);
    const va = pa ? `${pa.compiled_value || '(empty)'}${pa.data_type ? ` (${pa.data_type})` : ''}` : '—';
    const vb = pb ? `${pb.compiled_value || '(empty)'}${pb.data_type ? ` (${pb.data_type})` : ''}` : '—';
    return { label: name, valueA: va, valueB: vb, changed: va !== vb };
  });

  // Session SET options diff
  const optsA = ccA?.set_options ?? {};
  const optsB = ccB?.set_options ?? {};
  const optNames = Array.from(new Set([...Object.keys(optsA), ...Object.keys(optsB)])).sort();
  const setOptionDiffs: KeyValueDiffRow[] = optNames.map((name) => {
    const va = name in optsA ? (optsA[name] ? 'ON' : 'OFF') : '—';
    const vb = name in optsB ? (optsB[name] ? 'ON' : 'OFF') : '—';
    return { label: name, valueA: va, valueB: vb, changed: va !== vb };
  });

  // Optimizer & memory metadata diff
  const makeRow = (label: string, va: string, vb: string): KeyValueDiffRow => ({
    label,
    valueA: va || '—',
    valueB: vb || '—',
    changed: (va || '—') !== (vb || '—'),
  });
  const metadataDiffs: KeyValueDiffRow[] = [
    makeRow('QueryPlanHash', ccA?.query_plan_hash || '—', ccB?.query_plan_hash || '—'),
    makeRow('Optimization Level', ccA?.optimization_level || '—', ccB?.optimization_level || '—'),
    makeRow('Early Termination', ccA?.early_abort_reason || 'None', ccB?.early_abort_reason || 'None'),
    makeRow(
      'Compile Time / CPU',
      ccA ? `${ccA.compile_time_ms ?? 0} ms / ${ccA.compile_cpu_ms ?? 0} ms` : '—',
      ccB ? `${ccB.compile_time_ms ?? 0} ms / ${ccB.compile_cpu_ms ?? 0} ms` : '—'
    ),
    makeRow('Cached Plan Size', ccA ? formatKb(ccA.cached_plan_size_kb) : '—', ccB ? formatKb(ccB.cached_plan_size_kb) : '—'),
    makeRow(
      'Degree of Parallelism',
      ccA?.degree_of_parallelism ? String(ccA.degree_of_parallelism) : '1 / Serial',
      ccB?.degree_of_parallelism ? String(ccB.degree_of_parallelism) : '1 / Serial'
    ),
    makeRow(
      'Memory Grant (Desired / Granted / MaxUsed)',
      ccA
        ? `${formatKb(ccA.serial_desired_memory_kb)} / ${formatKb(ccA.granted_memory_kb)} / ${formatKb(ccA.max_used_memory_kb)}`
        : '—',
      ccB
        ? `${formatKb(ccB.serial_desired_memory_kb)} / ${formatKb(ccB.granted_memory_kb)} / ${formatKb(ccB.max_used_memory_kb)}`
        : '—'
    ),
  ];

  // Statistics usage diff
  const statsA = new Map((planA.stats_usage ?? []).map((s) => [`${s.table}.${s.statistics}`, s]));
  const statsB = new Map((planB.stats_usage ?? []).map((s) => [`${s.table}.${s.statistics}`, s]));
  const statKeys = Array.from(new Set([...statsA.keys(), ...statsB.keys()])).sort();
  const statsDiffs: StatDiffRow[] = statKeys.map((key) => {
    const sa = statsA.get(key);
    const sb = statsB.get(key);
    const changed =
      !sa ||
      !sb ||
      sa.last_update !== sb.last_update ||
      sa.modification_count !== sb.modification_count ||
      Math.abs((sa.sampling_percent || 0) - (sb.sampling_percent || 0)) > 1;
    const staleInB = Boolean(
      sb && (sb.modification_count >= 10000 || (sb.sampling_percent > 0 && sb.sampling_percent < 10))
    );
    return {
      key,
      table: sb?.table || sa?.table || key,
      statA: sa,
      statB: sb,
      changed,
      staleInB,
    };
  });

  const alignedByKey: Record<string, AlignedNodeDiff> = {};
  for (const item of alignedNodes) {
    alignedByKey[item.key] = item;
  }

  return {
    nodesA: flatA,
    nodesB: flatB,
    alignedNodes,
    alignedByKey,
    changedNodeCount,
    parameterDiffs,
    setOptionDiffs,
    metadataDiffs,
    statsDiffs,
  };
}
