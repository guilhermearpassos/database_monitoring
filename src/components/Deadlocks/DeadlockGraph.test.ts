import { computeDeadlockGraphLayout, GraphEdge } from './DeadlockGraph';
import { DeadlockItem, DeadlockProcess, DeadlockResource } from './types';

function makeProc(id: string, spid: string, isVictim = false): DeadlockProcess {
  return {
    id,
    is_victim: isVictim,
    spid,
    ecid: '0',
    status: 'suspended',
    wait_time_ms: 1500,
    wait_resource: 'KEY: 6:1',
    lock_mode: 'X',
    log_used: 1000,
    priority: '0',
    tran_count: '1',
    transaction_name: 'user_transaction',
    isolation_level: 'read committed (2)',
    client_app: 'app',
    host_name: 'host',
    login_name: 'sa',
    current_db: '6',
    current_db_name: 'db',
    frames: [],
    input_buf: 'SELECT 1;',
    active_sql: 'SELECT 1;',
  };
}

function makeRes(
  id: string,
  owners: Array<{ process_id: string; mode: string }>,
  waiters: Array<{ process_id: string; mode: string; request_type?: string }>
): DeadlockResource {
  return {
    id,
    type: 'keylock',
    dbid: '6',
    database: 'db',
    object_name: `db.dbo.Table_${id}`,
    short_object: `dbo.Table_${id}`,
    index_name: `PK_${id}`,
    hobt_id: '100',
    file_id: '',
    page_id: '',
    slot: '',
    mode: 'X',
    owners: owners.map((o) => ({ process_id: o.process_id, mode: o.mode, request_type: '' })),
    waiters: waiters.map((w) => ({
      process_id: w.process_id,
      mode: w.mode,
      request_type: w.request_type ?? 'wait',
    })),
  };
}

function makeDeadlock(processes: DeadlockProcess[], resources: DeadlockResource[]): DeadlockItem {
  return {
    id: 'dl-test',
    server: 'localhost',
    timestamp: '2026-12-03T00:00:00Z',
    xml_hash: 'h',
    fingerprint: 'fp',
    pattern_occurrences: 1,
    victim_spid: processes[0]?.spid || '1',
    databases: ['db'],
    max_wait_ms: 1500,
    processes,
    resources,
    diagnosis: {
      pattern: 'reverse_order',
      pattern_label: 'Reverse-Order Lock Cycle',
      severity: 'error',
      summary: 'Test deadlock',
      recommendations: [],
      steps: [],
    },
    xml_report: '<deadlock/>',
  };
}

function assertNoLabelOverlaps(edges: GraphEdge[], svgW: number, svgH: number) {
  for (let i = 0; i < edges.length; i++) {
    const a = edges[i];
    // Stay inside SVG bounds
    expect(a.labelX - a.pillW / 2).toBeGreaterThan(0);
    expect(a.labelX + a.pillW / 2).toBeLessThan(svgW);
    expect(a.labelY - a.pillH / 2).toBeGreaterThan(0);
    expect(a.labelY + a.pillH / 2).toBeLessThan(svgH);

    for (let j = i + 1; j < edges.length; j++) {
      const b = edges[j];
      const overlapX = Math.abs(a.labelX - b.labelX) < (a.pillW + b.pillW) / 2 + 4;
      const overlapY = Math.abs(a.labelY - b.labelY) < (a.pillH + b.pillH) / 2 + 4;
      expect(overlapX && overlapY).toBe(false);
    }
  }
}

describe('computeDeadlockGraphLayout', () => {
  test('classic 2x2 reverse-order lock cycle has zero overlapping edge labels', () => {
    const dl = makeDeadlock(
      [makeProc('p1', '98', true), makeProc('p2', '68', false)],
      [
        makeRes('r1', [{ process_id: 'p2', mode: 'X' }], [{ process_id: 'p1', mode: 'S' }]),
        makeRes('r2', [{ process_id: 'p1', mode: 'X' }], [{ process_id: 'p2', mode: 'S' }]),
      ]
    );

    const layout = computeDeadlockGraphLayout(dl);
    expect(layout.edges).toHaveLength(4);
    assertNoLabelOverlaps(layout.edges, layout.svgW, layout.svgH);
  });

  test('2x1 lock conversion (S -> X) separates parallel owns/convert labels cleanly', () => {
    const dl = makeDeadlock(
      [makeProc('p1', '55', true), makeProc('p2', '61', false)],
      [
        makeRes(
          'r1',
          [
            { process_id: 'p1', mode: 'S' },
            { process_id: 'p2', mode: 'S' },
          ],
          [
            { process_id: 'p1', mode: 'X', request_type: 'convert' },
            { process_id: 'p2', mode: 'X', request_type: 'convert' },
          ]
        ),
      ]
    );

    const layout = computeDeadlockGraphLayout(dl);
    expect(layout.edges).toHaveLength(4);
    assertNoLabelOverlaps(layout.edges, layout.svgW, layout.svgH);
  });

  test('3x3 deadlock with duplicate resource IDs renders distinct resource cards and non-overlapping labels', () => {
    const dl = makeDeadlock(
      [makeProc('p1', '86', true), makeProc('p2', '117', false), makeProc('p3', '124', false)],
      [
        makeRes('lockA', [{ process_id: 'p3', mode: 'X' }], [{ process_id: 'p1', mode: 'S' }]),
        makeRes('lockA', [{ process_id: 'p1', mode: 'S' }], [{ process_id: 'p2', mode: 'S' }]),
        makeRes(
          'lockB',
          [
            { process_id: 'p2', mode: 'S' },
            { process_id: 'p1', mode: 'S' },
          ],
          [{ process_id: 'p3', mode: 'IX' }]
        ),
      ]
    );

    const layout = computeDeadlockGraphLayout(dl);
    expect(layout.resKeys).toEqual(['lockA#0', 'lockA#1', 'lockB']);
    expect(layout.resPos['lockA#0'].y).not.toEqual(layout.resPos['lockA#1'].y);
    expect(layout.edges).toHaveLength(7);
    assertNoLabelOverlaps(layout.edges, layout.svgW, layout.svgH);
  });

  test('dense 4x4 cycle resolves all labels without overlap', () => {
    const procs = [
      makeProc('p1', '10', true),
      makeProc('p2', '20'),
      makeProc('p3', '30'),
      makeProc('p4', '40'),
    ];
    const resources = [
      makeRes('r1', [{ process_id: 'p2', mode: 'X' }], [{ process_id: 'p1', mode: 'S' }]),
      makeRes('r2', [{ process_id: 'p3', mode: 'X' }], [{ process_id: 'p2', mode: 'U' }]),
      makeRes('r3', [{ process_id: 'p4', mode: 'X' }], [{ process_id: 'p3', mode: 'S' }]),
      makeRes('r4', [{ process_id: 'p1', mode: 'X' }], [{ process_id: 'p4', mode: 'IX' }]),
    ];

    const layout = computeDeadlockGraphLayout(makeDeadlock(procs, resources));
    expect(layout.edges).toHaveLength(8);
    assertNoLabelOverlaps(layout.edges, layout.svgW, layout.svgH);
  });
});
