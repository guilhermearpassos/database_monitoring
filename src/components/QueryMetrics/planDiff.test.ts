import { diffExecutionPlans } from './planDiff';
import { groupPlansByShape, QueryPlanSummary } from './types';
import { ParsedExecutionPlan } from '../ExecutionPlanTree/plan';

describe('groupPlansByShape', () => {
  it('groups multiple plan handles with the same query_plan_hash and keeps distinct shapes separate', () => {
    const plans: QueryPlanSummary[] = [
      {
        plan_handle: 'h1',
        query_plan_hash: '0xAAA',
        first_seen: '2026-12-01T00:00:00Z',
        last_seen: '2026-12-01T02:00:00Z',
        sample_count: 10,
        has_xml: true,
        analyzed: true,
        missing_indexes: 0,
        implicit_conversions: 0,
        large_table_scans: 0,
        has_problems: false,
        execution_count: 100,
        total_worker_ms: 400,
        avg_worker_ms: 4,
        total_elapsed_ms: 500,
        avg_elapsed_ms: 5,
        total_logical_reads: 10000,
        avg_logical_reads: 100,
        total_spills: 0,
        avg_grant_kb: 1024,
        avg_used_grant_kb: 512,
        avg_dop: 1,
      },
      {
        plan_handle: 'h2',
        query_plan_hash: '0xAAA',
        first_seen: '2026-12-01T04:00:00Z',
        last_seen: '2026-12-01T06:00:00Z',
        sample_count: 5,
        has_xml: true,
        analyzed: true,
        missing_indexes: 0,
        implicit_conversions: 0,
        large_table_scans: 0,
        has_problems: false,
        execution_count: 50,
        total_worker_ms: 200,
        avg_worker_ms: 4,
        total_elapsed_ms: 250,
        avg_elapsed_ms: 5,
        total_logical_reads: 5000,
        avg_logical_reads: 100,
        total_spills: 0,
        avg_grant_kb: 1024,
        avg_used_grant_kb: 512,
        avg_dop: 1,
      },
      {
        plan_handle: 'h3',
        query_plan_hash: '0xBBB',
        first_seen: '2026-12-01T06:00:00Z',
        last_seen: '2026-12-01T08:00:00Z',
        sample_count: 20,
        has_xml: true,
        analyzed: true,
        missing_indexes: 1,
        implicit_conversions: 0,
        large_table_scans: 1,
        has_problems: true,
        execution_count: 50,
        total_worker_ms: 3000,
        avg_worker_ms: 60,
        total_elapsed_ms: 4000,
        avg_elapsed_ms: 80,
        total_logical_reads: 500000,
        avg_logical_reads: 10000,
        total_spills: 12,
        avg_grant_kb: 184000,
        avg_used_grant_kb: 12000,
        avg_dop: 1,
      },
    ];

    const groups = groupPlansByShape(plans);
    expect(groups).toHaveLength(2);
    expect(groups[0].shortLabel).toBe('S1');
    expect(groups[0].queryPlanHash).toBe('0xAAA');
    expect(groups[0].handles).toHaveLength(2);
    expect(groups[0].executionCount).toBe(150);
    expect(groups[0].avgWorkerMs).toBeCloseTo(4);

    expect(groups[1].shortLabel).toBe('S2');
    expect(groups[1].queryPlanHash).toBe('0xBBB');
    expect(groups[1].hasProblems).toBe(true);
    expect(groups[1].totalSpills).toBe(12);
  });

  it('normalizes hex casing when grouping plan hashes', () => {
    const base: QueryPlanSummary = {
      plan_handle: 'h1',
      query_plan_hash: '0x062088e703ad6736',
      sample_count: 1,
      has_xml: true,
      analyzed: true,
      missing_indexes: 0,
      implicit_conversions: 0,
      large_table_scans: 0,
      has_problems: false,
      execution_count: 10,
      total_worker_ms: 10,
      avg_worker_ms: 1,
      total_elapsed_ms: 10,
      avg_elapsed_ms: 1,
      total_logical_reads: 10,
      avg_logical_reads: 1,
      total_spills: 0,
      avg_grant_kb: 0,
      avg_used_grant_kb: 0,
      avg_dop: 1,
    };
    const groups = groupPlansByShape([
      base,
      { ...base, plan_handle: 'h2', query_plan_hash: '0x062088E703AD6736' },
    ]);
    expect(groups).toHaveLength(1);
    expect(groups[0].queryPlanHash).toBe('0x062088E703AD6736');
    expect(groups[0].handles).toHaveLength(2);
  });
});

describe('diffExecutionPlans', () => {
  it('aligns Seek vs Scan on the same table and detects parameter, SET option, and stats differences', () => {
    const planA: ParsedExecutionPlan = {
      plan: { plan_handle: 'hA', xml_plan: '' },
      stats_usage: [
        { table: 'dbo.Orders', statistics: 'IX_Orders', last_update: '2026-12-01', modification_count: 120, sampling_percent: 100 },
      ],
      warnings: [],
      compile_context: {
        query_plan_hash: '0xAAA',
        optimization_level: 'FULL',
        early_abort_reason: 'GoodEnoughPlanFound',
        set_options: { ARITHABORT: true },
        parameters: [{ name: '@p0', compiled_value: '(42)', data_type: 'int' }],
      },
      nodes: [
        {
          name: 'Index Seek',
          estimated_rows: 45,
          subtree_cost: 0.04,
          node_cost: 0.04,
          header: { physical_op: 'Index Seek', logical_op: 'Index Seek' },
          details: { schema: 'dbo', table: 'Orders', index: 'IX_Orders' },
          nodes: [],
        },
      ],
    };

    const planB: ParsedExecutionPlan = {
      plan: { plan_handle: 'hB', xml_plan: '' },
      stats_usage: [
        { table: 'dbo.Orders', statistics: 'IX_Orders', last_update: '2026-11-10', modification_count: 500000, sampling_percent: 2.0 },
      ],
      warnings: [],
      compile_context: {
        query_plan_hash: '0xBBB',
        optimization_level: 'FULL',
        early_abort_reason: 'TimeOut',
        set_options: { ARITHABORT: false },
        parameters: [{ name: '@p0', compiled_value: '(9901)', data_type: 'int' }],
      },
      nodes: [
        {
          name: 'Clustered Index Scan',
          estimated_rows: 482000,
          subtree_cost: 19.4,
          node_cost: 19.4,
          header: { physical_op: 'Clustered Index Scan', logical_op: 'Clustered Index Scan' },
          details: { schema: 'dbo', table: 'Orders', index: 'PK_Orders', warnings: ['Spill to TempDB'] },
          nodes: [],
        },
      ],
    };

    const diff = diffExecutionPlans(planA, planB);
    expect(diff.alignedNodes).toHaveLength(1);
    expect(diff.alignedNodes[0].status).toBe('worse');
    expect(diff.changedNodeCount).toBe(1);
    expect(diff.parameterDiffs).toEqual([
      { label: '@p0', valueA: '(42) (int)', valueB: '(9901) (int)', changed: true },
    ]);
    expect(diff.setOptionDiffs).toEqual([
      { label: 'ARITHABORT', valueA: 'ON', valueB: 'OFF', changed: true },
    ]);
    expect(diff.statsDiffs[0].changed).toBe(true);
    expect(diff.statsDiffs[0].staleInB).toBe(true);
  });

  it('aligns swapped join branches (Left Outer Join vs Right Outer Join) without false-positive diffs', () => {
    const ordersBranch = {
      name: 'Stream Aggregate',
      estimated_rows: 205,
      subtree_cost: 0.48,
      node_cost: 0.48,
      header: { physical_op: 'Stream Aggregate', logical_op: 'Aggregate' },
      nodes: [
        {
          name: 'Index Scan',
          estimated_rows: 50000,
          subtree_cost: 0.44,
          node_cost: 0.44,
          header: { physical_op: 'Index Scan', logical_op: 'Index Scan' },
          details: { schema: 'retail', table: 'orders', index: 'IX_orders' },
          nodes: [],
        },
      ],
    };
    const ledgerBranch = {
      name: 'Stream Aggregate',
      estimated_rows: 210,
      subtree_cost: 9.34,
      node_cost: 9.34,
      header: { physical_op: 'Stream Aggregate', logical_op: 'Aggregate' },
      nodes: [
        {
          name: 'Index Scan',
          estimated_rows: 954761,
          subtree_cost: 9.23,
          node_cost: 9.23,
          header: { physical_op: 'Index Scan', logical_op: 'Index Scan' },
          details: { schema: 'retail', table: 'ledger_entries', index: 'IX_ledger' },
          nodes: [],
        },
      ],
    };

    const planA: ParsedExecutionPlan = {
      plan: { plan_handle: 'hA', xml_plan: '' },
      stats_usage: [],
      warnings: [],
      nodes: [
        {
          name: 'Merge Join',
          estimated_rows: 205,
          subtree_cost: 11.46,
          node_cost: 11.46,
          header: { physical_op: 'Merge Join', logical_op: 'Left Outer Join' },
          nodes: [ordersBranch, ledgerBranch],
        },
      ],
    };
    const planB: ParsedExecutionPlan = {
      plan: { plan_handle: 'hB', xml_plan: '' },
      stats_usage: [],
      warnings: [],
      nodes: [
        {
          name: 'Merge Join',
          estimated_rows: 205,
          subtree_cost: 11.46,
          node_cost: 11.46,
          header: { physical_op: 'Merge Join', logical_op: 'Right Outer Join' },
          nodes: [ledgerBranch, ordersBranch],
        },
      ],
    };

    const diff = diffExecutionPlans(planA, planB);
    // Only the Merge Join logical op (Left Outer Join -> Right Outer Join) changed;
    // both swapped Stream Aggregate + Index Scan branches match cleanly as 'same'.
    expect(diff.changedNodeCount).toBe(1);
    const changed = diff.alignedNodes.filter((n) => n.status !== 'same');
    expect(changed).toHaveLength(1);
    expect(changed[0].nodeA?.logicalOp).toBe('Left Outer Join');
    expect(changed[0].nodeB?.logicalOp).toBe('Right Outer Join');
    // Native traversal order is preserved on each side
    expect(diff.nodesA[1].matchKey).toContain('orders');
    expect(diff.nodesB[1].matchKey).toContain('ledger_entries');
  });
});
