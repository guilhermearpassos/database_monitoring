import React from 'react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { of, Subject } from 'rxjs';
import { getBackendSrv } from '@grafana/runtime';
import PageOne from './PageOne';
import PageTwo from './PageTwo';
import PageThree from './PageThree';
import PageFour from './PageFour';

jest.mock('@grafana/ui', () => {
  const actual = jest.requireActual('@grafana/ui');
  return {
    ...actual,
    TimeRangePicker: () => <div data-testid="time-range-picker" />,
    Drawer: ({
      title,
      onClose,
      children,
    }: {
      title?: React.ReactNode;
      onClose: () => void;
      children: React.ReactNode;
    }) => (
      <div role="dialog" aria-label={typeof title === 'string' ? title : 'Drawer'}>
        <button type="button" onClick={onClose}>
          Close Drawer
        </button>
        {children}
      </div>
    ),
  };
});

jest.mock('./graph', () => ({
  MyGraph: () => <div data-testid="mock-graph" />,
}));

jest.mock('@grafana/runtime', () => {
  const actual = jest.requireActual('@grafana/runtime');
  return {
    ...actual,
    getBackendSrv: jest.fn(),
  };
});

describe('Table auto-refetch regression on drawer close', () => {
  let fetchMock: jest.Mock;

  beforeEach(() => {
    fetchMock = jest.fn(({ url }: { url: string }) => {
      if (url.includes('/resources/datasource-options')) {
        return of({ data: [{ label: 'sql-prod', value: 'sql-prod' }] });
      }
      if (url.includes('/resources/snapshotSummaries')) {
        return of({
          data: [
            {
              id: 'snap-1',
              timestamp: '2026-11-27T10:00:00Z',
              connections: 5,
              blockers: 1,
              waiters: 2,
              wait_duration_ms: 1500,
              connections_by_wait_event: { LCK_M_X: 2, '': 3 },
              time_ms_by_wait_event: { LCK_M_X: 1500 },
            },
          ],
        });
      }
      if (url.includes('/resources/snapshotSamples')) {
        return of({
          data: [
            {
              snap_id: 'snap-1',
              sample_id: 'sample-1',
              session_id: '52',
              database: 'OrdersDB',
              status: 'suspended',
              wait_event: 'LCK_M_X',
              wait_time_ms: 1200,
              elapsed_ms: 2500,
              text: 'SELECT * FROM dbo.Orders WHERE Id = @p0',
              user: 'app_user',
              program_name: 'OrdersSvc',
              is_blocked: false,
              is_blocker: true,
              blocked_by: '',
              blocked_sessions: ['53'],
              query_hash: '0xabc',
            },
          ],
        });
      }
      if (url.includes('/resources/planAnalysis')) {
        return of({
          data: {
            plans: [
              {
                snap_id: 'snap-1',
                sample_id: 'sample-1',
                plan_handle: '0xplan1',
                query_hash: '0xabc',
                database: 'OrdersDB',
                text: 'SELECT * FROM dbo.Orders WHERE CustomerCode = @p0',
                issue_tags: ['seek_plan_convert'],
                issue_count: 1,
                occurrences: 4,
                related_lock_count: 2,
                max_impact: 82.5,
                last_snap_time: '2026-11-27T10:00:00Z',
                converts: [{ convert_issue: 'Seek Plan', expression: 'CONVERT_IMPLICIT(nvarchar(50), [CustomerCode])' }],
                missing_indexes: [],
              },
            ],
            available_databases: ['OrdersDB'],
          },
        });
      }
      if (url.includes('/resources/queryMetricsSeries')) {
        return of({ data: [] });
      }
      if (url.includes('/resources/queryMetrics')) {
        return of({
          data: {
            metrics: [
              {
                query_hash: '0xmetric1',
                database: 'OrdersDB',
                text: 'SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC',
                execution_count: 120,
                total_elapsed_ms: 4200,
                avg_elapsed_ms: 35,
                last_elapsed_ms: 40,
                total_worker_ms: 2100,
                avg_worker_ms: 17.5,
                total_logical_reads: 50000,
                avg_logical_reads: 416.7,
                total_physical_reads: 10,
                avg_physical_reads: 0.08,
                total_logical_writes: 0,
                avg_logical_writes: 0,
                total_rows: 12000,
                total_spills: 0,
                avg_spills: 0,
                total_grant_kb: 122880,
                avg_grant_kb: 1024,
                avg_used_grant_kb: 512,
                avg_ideal_grant_kb: 512,
                memory_grant_waste_pct: 50,
                avg_rows: 100,
                avg_dop: 1,
                elapsed_share_pct: 45,
                cpu_share_pct: 40,
                reads_share_pct: 30,
                last_execution_time: '2026-11-27T10:00:00Z',
                issue_flags: [],
              },
              {
                query_hash: '0xmetric2',
                database: 'OrdersDB',
                text: 'SELECT * FROM dbo.BigArchiveTable',
                execution_count: 2,
                total_elapsed_ms: 2000,
                avg_elapsed_ms: 1000,
                last_elapsed_ms: 1000,
                total_worker_ms: 1000,
                avg_worker_ms: 500,
                total_logical_reads: 16000,
                avg_logical_reads: 8000,
                total_physical_reads: 4,
                avg_physical_reads: 2,
                total_logical_writes: 0,
                avg_logical_writes: 0,
                total_rows: 20000,
                total_spills: 4,
                avg_spills: 2,
                total_grant_kb: 20480,
                avg_grant_kb: 10240,
                avg_used_grant_kb: 2048,
                avg_ideal_grant_kb: 2048,
                memory_grant_waste_pct: 80,
                avg_rows: 10000,
                avg_dop: 4,
                elapsed_share_pct: 20,
                cpu_share_pct: 20,
                reads_share_pct: 10,
                last_execution_time: '2026-11-27T10:00:00Z',
                issue_flags: ['spills'],
              },
            ],
            available_databases: ['OrdersDB'],
          },
        });
      }
      if (url.includes('/resources/deadlocksSummary')) {
        return of({
          data: {
            total_count: 2,
            distinct_patterns: 1,
            max_wait_ms: 3412,
            available_databases: ['OrdersDB'],
            timeline: [{ timestamp: '2026-11-27T10:18:00Z', pattern: 'reverse_order', count: 2 }],
            top_victim_queries: [],
          },
        });
      }
      if (url.includes('/resources/deadlocks?')) {
        const isPatterns = url.includes('view=patterns');
        const allDeadlocks = [
              {
                id: 'dl-1',
                server: 'sql-prod',
                timestamp: '2026-11-27T10:18:42Z',
                xml_hash: 'hash1',
                fingerprint: 'fp-rev',
                pattern_occurrences: 2,
                victim_spid: '64',
                databases: ['OrdersDB'],
                max_wait_ms: 3412,
                processes: [
                  {
                    id: 'p1',
                    is_victim: true,
                    spid: '64',
                    ecid: '0',
                    status: 'suspended',
                    wait_time_ms: 3412,
                    wait_resource: 'KEY: 6:1',
                    lock_mode: 'X',
                    log_used: 2416,
                    priority: '0',
                    tran_count: '2',
                    transaction_name: 'user_transaction',
                    isolation_level: 'read committed (2)',
                    client_app: 'OrdersAPI',
                    host_name: 'aks-orders',
                    login_name: 'svc_orders',
                    current_db: '6',
                    current_db_name: 'OrdersDB',
                    frames: [{ proc_name: 'dbo.usp_Reserve', line: '42', sql_handle: '0x01', sql: 'UPDATE dbo.Inventory SET Qty = Qty - 1;' }],
                    input_buf: 'EXEC dbo.usp_SubmitOrder;',
                    active_sql: 'UPDATE dbo.Inventory SET Qty = Qty - 1;',
                  },
                  {
                    id: 'p2',
                    is_victim: false,
                    spid: '71',
                    ecid: '0',
                    status: 'suspended',
                    wait_time_ms: 2980,
                    wait_resource: 'KEY: 6:2',
                    lock_mode: 'U',
                    log_used: 18640,
                    priority: '0',
                    tran_count: '2',
                    transaction_name: 'user_transaction',
                    isolation_level: 'read committed (2)',
                    client_app: 'InventoryWorker',
                    host_name: 'aks-worker',
                    login_name: 'svc_inv',
                    current_db: '6',
                    current_db_name: 'OrdersDB',
                    frames: [],
                    input_buf: 'UPDATE dbo.Orders SET Status = 1;',
                    active_sql: 'UPDATE dbo.Orders SET Status = 1;',
                  },
                ],
                resources: [
                  {
                    id: 'l1',
                    type: 'keylock',
                    dbid: '6',
                    database: 'OrdersDB',
                    object_name: 'OrdersDB.dbo.Inventory',
                    short_object: 'dbo.Inventory',
                    index_name: 'PK_Inventory',
                    hobt_id: '100',
                    file_id: '',
                    page_id: '',
                    slot: '',
                    mode: 'X',
                    owners: [{ process_id: 'p2', mode: 'X', request_type: '' }],
                    waiters: [{ process_id: 'p1', mode: 'X', request_type: 'wait' }],
                  },
                ],
                diagnosis: {
                  pattern: 'reverse_order',
                  pattern_label: 'Reverse-Order Lock Cycle',
                  severity: 'error',
                  summary: 'SPID 64 and 71 locked dbo.Orders and dbo.Inventory in opposite order.',
                  recommendations: ['Standardize lock acquisition order.'],
                  steps: [{ kind: 'victim', text: 'SPID 64 rolled back.' }],
                },
                xml_report: '<deadlock><victim-list><victimProcess id="p1"/></victim-list></deadlock>',
              },
              {
                id: 'dl-2',
                server: 'sql-prod',
                timestamp: '2026-11-27T10:12:00Z',
                xml_hash: 'hash2',
                fingerprint: 'fp-rev',
                pattern_occurrences: 2,
                victim_spid: '64',
                databases: ['OrdersDB'],
                max_wait_ms: 2100,
                processes: [],
                resources: [],
                diagnosis: {
                  pattern: 'reverse_order',
                  pattern_label: 'Reverse-Order Lock Cycle',
                  severity: 'error',
                  summary: 'Duplicate occurrence.',
                  recommendations: [],
                  steps: [],
                },
                xml_report: '<deadlock/>',
              },
        ];
        const items = isPatterns ? [allDeadlocks[0]] : allDeadlocks;
        return of({
          data: {
            deadlocks: items,
            total_count: items.length,
            page: 1,
            page_size: 25,
            available_databases: ['OrdersDB'],
          },
        });
      }
      if (url.includes('/resources/getQueryDetails')) {
        return of({
          data: {
            query_sample: {
              snap_id: 'snap-1',
              sample_id: 'sample-1',
              sid: '52',
              database: 'OrdersDB',
              status: 'suspended',
              execution_time: '2.5s',
              wait_event: 'LCK_M_X',
              query: 'SELECT * FROM dbo.Orders WHERE Id = @p0',
              user: 'app_user',
              query_hash: '0xabc',
            },
          },
        });
      }
      return of({ data: [] });
    });

    (getBackendSrv as jest.Mock).mockReturnValue({ fetch: fetchMock });
  });

  const countFetches = (needle: string) =>
    fetchMock.mock.calls.filter(([req]) => typeof req?.url === 'string' && req.url.includes(needle)).length;

  test('Snapshots page does not re-fetch summaries or samples when opening/closing details drawer or sorting', async () => {
    render(
      <MemoryRouter initialEntries={['/snapshots?server=sql-prod']}>
        <Routes>
          <Route path="/snapshots" element={<PageOne />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('1.50 s')).toBeInTheDocument());
    expect(countFetches('/resources/snapshotSummaries')).toBe(1);

    // Expand snapshot row
    fireEvent.click(screen.getByText('5').closest('tr')!);
    await waitFor(() => expect(screen.getByText('SELECT * FROM dbo.Orders WHERE Id = @p0')).toBeInTheDocument());
    expect(countFetches('/resources/snapshotSamples')).toBe(1);

    // Open details drawer
    fireEvent.click(screen.getByText('SELECT * FROM dbo.Orders WHERE Id = @p0').closest('tr')!);
    await waitFor(() => expect(screen.getByRole('dialog')).toBeInTheDocument());

    // Close details drawer
    fireEvent.click(screen.getByRole('button', { name: 'Close Drawer' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

    // Sort table
    fireEvent.click(screen.getByRole('button', { name: /Connections/i }));

    expect(countFetches('/resources/snapshotSummaries')).toBe(1);
    expect(countFetches('/resources/snapshotSamples')).toBe(1);
  });

  test('Snapshots top-level sample filters and active tab persist when switching between snapshots without re-fetching summaries', async () => {
    const baseImpl = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((req: { url: string }) => {
      if (req.url.includes('/resources/snapshotSummaries')) {
        return of({
          data: [
            {
              id: 'snap-1',
              timestamp: '2026-11-27T10:00:00Z',
              connections: 5,
              blockers: 1,
              waiters: 1,
              wait_duration_ms: 1500,
              connections_by_wait_event: { LCK_M_X: 2 },
              time_ms_by_wait_event: { LCK_M_X: 1500 },
            },
            {
              id: 'snap-2',
              timestamp: '2026-11-27T10:01:00Z',
              connections: 8,
              blockers: 0,
              waiters: 0,
              wait_duration_ms: 400,
              connections_by_wait_event: { '': 8 },
              time_ms_by_wait_event: {},
            },
          ],
        });
      }
      if (req.url.includes('/resources/snapshotSamples?snapId=snap-1')) {
        return of({
          data: [
            {
              snap_id: 'snap-1',
              sample_id: 's1-orders',
              session_id: '52',
              database: 'OrdersDB',
              status: 'suspended',
              wait_event: 'LCK_M_X',
              wait_time_ms: 1200,
              elapsed_ms: 2500,
              text: 'SELECT * FROM OrdersDB.dbo.Orders',
              user: 'app_user',
              program_name: 'OrdersSvc',
              is_blocked: false,
              is_blocker: true,
              blocked_by: '',
              blocked_sessions: ['53'],
              query_hash: '0xabc',
            },
            {
              snap_id: 'snap-1',
              sample_id: 's1-billing',
              session_id: '54',
              database: 'BillingDB',
              status: 'running',
              wait_event: '',
              wait_time_ms: 0,
              elapsed_ms: 300,
              text: 'SELECT * FROM BillingDB.dbo.Invoices',
              user: 'billing_user',
              program_name: 'BillingSvc',
              is_blocked: false,
              is_blocker: false,
              blocked_by: '',
              blocked_sessions: [],
              query_hash: '0xdef',
            },
          ],
        });
      }
      if (req.url.includes('/resources/snapshotSamples?snapId=snap-2')) {
        return of({
          data: [
            {
              snap_id: 'snap-2',
              sample_id: 's2-orders',
              session_id: '60',
              database: 'OrdersDB',
              status: 'running',
              wait_event: '',
              wait_time_ms: 0,
              elapsed_ms: 800,
              text: 'UPDATE OrdersDB.dbo.Orders SET Status = 2',
              user: 'app_user',
              program_name: 'OrdersSvc',
              is_blocked: false,
              is_blocker: false,
              blocked_by: '',
              blocked_sessions: [],
              query_hash: '0x999',
            },
            {
              snap_id: 'snap-2',
              sample_id: 's2-billing',
              session_id: '61',
              database: 'BillingDB',
              status: 'running',
              wait_event: '',
              wait_time_ms: 0,
              elapsed_ms: 200,
              text: 'SELECT * FROM BillingDB.dbo.Payments',
              user: 'billing_user',
              program_name: 'BillingSvc',
              is_blocked: false,
              is_blocker: false,
              blocked_by: '',
              blocked_sessions: [],
              query_hash: '0x888',
            },
          ],
        });
      }
      return baseImpl(req);
    });

    render(
      <MemoryRouter initialEntries={['/snapshots?server=sql-prod&db=OrdersDB']}>
        <Routes>
          <Route path="/snapshots" element={<PageOne />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('1.50 s')).toBeInTheDocument());
    expect(countFetches('/resources/snapshotSummaries')).toBe(1);

    // Top nav links preserve db=OrdersDB
    expect(screen.getByRole('link', { name: /Plan Analysis/i }).getAttribute('href')).toContain('db=OrdersDB');

    // Expand snap-1 -> OrdersDB filter from URL is already applied
    fireEvent.click(screen.getByText('1.50 s').closest('tr')!);
    await waitFor(() => expect(screen.getByText('SELECT * FROM OrdersDB.dbo.Orders')).toBeInTheDocument());
    expect(screen.queryByText('SELECT * FROM BillingDB.dbo.Invoices')).not.toBeInTheDocument();

    // Switch to snap-2 -> OrdersDB filter persists automatically without reapplying!
    fireEvent.click(screen.getByText('400 ms').closest('tr')!);
    await waitFor(() => expect(screen.getByText('UPDATE OrdersDB.dbo.Orders SET Status = 2')).toBeInTheDocument());
    expect(screen.queryByText('SELECT * FROM BillingDB.dbo.Payments')).not.toBeInTheDocument();

    // Type top-level sample search filter -> filters snap-2 without refetching summaries
    fireEvent.change(screen.getByPlaceholderText(/Search SQL, session, user/i), { target: { value: 'Status = 2' } });
    expect(screen.getByText('UPDATE OrdersDB.dbo.Orders SET Status = 2')).toBeInTheDocument();
    expect(countFetches('/resources/snapshotSummaries')).toBe(1);

    // Switch back to snap-1 -> search filter still active (hides Orders select), Clear sample filters restores all rows
    fireEvent.click(screen.getByText('1.50 s').closest('tr')!);
    await waitFor(() => expect(screen.getByText(/No samples match the current filter/i)).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /Clear sample filters/i }));
    await waitFor(() => expect(screen.getByText('SELECT * FROM BillingDB.dbo.Invoices')).toBeInTheDocument());
    expect(screen.getByText('SELECT * FROM OrdersDB.dbo.Orders')).toBeInTheDocument();
    expect(countFetches('/resources/snapshotSummaries')).toBe(1);
  });

  test('Plan Analysis page does not re-fetch plans when opening/closing details drawer, sorting, or searching', async () => {
    render(
      <MemoryRouter initialEntries={['/plan_analysis?server=sql-prod']}>
        <Routes>
          <Route path="/plan_analysis" element={<PageTwo />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() =>
      expect(screen.getByText('SELECT * FROM dbo.Orders WHERE CustomerCode = @p0')).toBeInTheDocument()
    );
    expect(countFetches('/resources/planAnalysis')).toBe(1);

    // Open details drawer
    fireEvent.click(screen.getByText('SELECT * FROM dbo.Orders WHERE CustomerCode = @p0').closest('tr')!);
    await waitFor(() => expect(screen.getByRole('dialog')).toBeInTheDocument());
    expect(countFetches('/resources/planAnalysis')).toBe(1);

    // Close details drawer
    fireEvent.click(screen.getByRole('button', { name: 'Close Drawer' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(countFetches('/resources/planAnalysis')).toBe(1);

    // Client-side sort and search should not re-fetch
    fireEvent.click(screen.getByRole('button', { name: /Occurrences/i }));
    fireEvent.change(screen.getByPlaceholderText(/Filter by SQL text/i), { target: { value: 'Orders' } });

    expect(countFetches('/resources/planAnalysis')).toBe(1);
    expect(screen.getByText('SELECT * FROM dbo.Orders WHERE CustomerCode = @p0')).toBeInTheDocument();
  });

  test('Query Metrics page does not re-fetch metrics when opening/closing details drawer, sorting, or searching', async () => {
    render(
      <MemoryRouter initialEntries={['/query_metrics?server=sql-prod']}>
        <Routes>
          <Route path="/query_metrics" element={<PageThree />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() =>
      expect(screen.getByText('SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC')).toBeInTheDocument()
    );
    expect(countFetches('/resources/queryMetrics?')).toBe(1);

    // Open details drawer
    fireEvent.click(screen.getByText('SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC').closest('tr')!);
    await waitFor(() => expect(screen.getByRole('dialog')).toBeInTheDocument());
    expect(countFetches('/resources/queryMetrics?')).toBe(1);

    // Close details drawer
    fireEvent.click(screen.getByRole('button', { name: 'Close Drawer' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(countFetches('/resources/queryMetrics?')).toBe(1);

    // Client-side sort and search should not re-fetch
    fireEvent.click(screen.getByRole('button', { name: /Execs/i }));
    fireEvent.change(screen.getByPlaceholderText(/Filter by SQL text/i), { target: { value: 'Orders' } });

    expect(countFetches('/resources/queryMetrics?')).toBe(1);
    expect(screen.getByText('SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC')).toBeInTheDocument();
  });

  test('Query Metrics page toggles between Totals and Avg / Exec and sorts by average reads without re-fetching', async () => {
    render(
      <MemoryRouter initialEntries={['/query_metrics?server=sql-prod']}>
        <Routes>
          <Route path="/query_metrics" element={<PageThree />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() =>
      expect(screen.getByText('SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC')).toBeInTheDocument()
    );

    const getRowOrder = () =>
      screen
        .getAllByRole('row')
        .slice(1)
        .map((row) => row.textContent || '');

    // Default Totals mode sorted by total_elapsed_ms desc: Orders (4200ms) before BigArchiveTable (2000ms)
    expect(getRowOrder()[0]).toContain('dbo.Orders');
    expect(getRowOrder()[1]).toContain('dbo.BigArchiveTable');

    // Sort by Logical Reads (total_logical_reads desc): Orders (50K) before BigArchiveTable (16K)
    fireEvent.click(screen.getByRole('button', { name: /Logical Reads/i }));
    expect(getRowOrder()[0]).toContain('dbo.Orders');
    expect(getRowOrder()[1]).toContain('dbo.BigArchiveTable');

    // Switch to Avg / Exec: active sort maps to avg_logical_reads desc, so BigArchiveTable (8,000 avg) jumps first
    fireEvent.click(screen.getByLabelText('Avg / Exec'));
    expect(screen.getByRole('button', { name: /Avg Reads/i })).toBeInTheDocument();
    expect(getRowOrder()[0]).toContain('dbo.BigArchiveTable');
    expect(getRowOrder()[1]).toContain('dbo.Orders');
    expect(getRowOrder()[0]).toContain('total 16.0K');

    // Switch back to Totals: active sort maps back to total_logical_reads desc, Orders jumps back first
    fireEvent.click(screen.getByLabelText('Totals'));
    expect(screen.getByRole('button', { name: /Logical Reads/i })).toBeInTheDocument();
    expect(getRowOrder()[0]).toContain('dbo.Orders');
    expect(getRowOrder()[1]).toContain('dbo.BigArchiveTable');

    // None of the mode/sort changes should trigger another backend fetch
    expect(countFetches('/resources/queryMetrics?')).toBe(1);
  });

  test('Deadlocks page renders events, groups by pattern, and opens/closes drawer without re-fetching', async () => {
    render(
      <MemoryRouter initialEntries={['/deadlocks?server=sql-prod']}>
        <Routes>
          <Route path="/deadlocks" element={<PageFour />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('UPDATE dbo.Inventory SET Qty = Qty - 1;')).toBeInTheDocument());
    expect(countFetches('/resources/deadlocks?')).toBe(1);
    expect(countFetches('/resources/deadlocksSummary?')).toBe(1);

    // Events mode shows both deadlock rows
    expect(screen.getAllByRole('row')).toHaveLength(3); // 1 header + 2 rows

    // Switch to Grouped Patterns -> backend fetches view=patterns without refetching summary/timeline
    fireEvent.click(screen.getByLabelText('Grouped Patterns'));
    await waitFor(() => expect(screen.getAllByRole('row')).toHaveLength(2));
    expect(countFetches('/resources/deadlocks?')).toBe(2);
    expect(countFetches('/resources/deadlocksSummary?')).toBe(1);

    // Open details drawer
    fireEvent.click(screen.getByText('UPDATE dbo.Inventory SET Qty = Qty - 1;').closest('tr')!);
    await waitFor(() => expect(screen.getByRole('dialog')).toBeInTheDocument());
    expect(screen.getByText(/Automated Diagnosis: Reverse-Order Lock Cycle/)).toBeInTheDocument();
    expect(screen.getByTestId('deadlock-node-p1')).toBeInTheDocument();

    // Close details drawer -> must NOT re-fetch /resources/deadlocks or /resources/deadlocksSummary
    fireEvent.click(screen.getByRole('button', { name: 'Close Drawer' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(countFetches('/resources/deadlocks?')).toBe(2);
    expect(countFetches('/resources/deadlocksSummary?')).toBe(1);
    expect(countFetches('/resources/deadlock?')).toBe(0);
  });

  test('Deadlocks page paginates via backend page/pageSize without refetching deadlocksSummary', async () => {
    const baseImpl = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((req: { url: string }) => {
      if (req.url.includes('/resources/deadlocks?')) {
        const page = req.url.includes('page=2') ? 2 : 1;
        return of({
          data: {
            deadlocks: [
              {
                id: `dl-p${page}`,
                server: 'sql-prod',
                timestamp: '2026-11-27T10:18:42Z',
                xml_hash: `hash-p${page}`,
                fingerprint: `fp-p${page}`,
                pattern_occurrences: 1,
                victim_spid: page === 2 ? '99' : '64',
                databases: ['OrdersDB'],
                max_wait_ms: 1500,
                processes: [
                  {
                    id: 'p1',
                    is_victim: true,
                    spid: page === 2 ? '99' : '64',
                    ecid: '0',
                    status: 'suspended',
                    wait_time_ms: 1500,
                    wait_resource: 'KEY: 6:1',
                    lock_mode: 'X',
                    log_used: 100,
                    priority: '0',
                    tran_count: '1',
                    transaction_name: 'user_transaction',
                    isolation_level: 'read committed (2)',
                    client_app: 'App',
                    host_name: 'host',
                    login_name: 'sa',
                    current_db: '6',
                    current_db_name: 'OrdersDB',
                    frames: [],
                    input_buf: `SELECT page_${page};`,
                    active_sql: `SELECT page_${page};`,
                  },
                ],
                resources: [],
                diagnosis: {
                  pattern: 'reverse_order',
                  pattern_label: 'Reverse-Order Lock Cycle',
                  severity: 'error',
                  summary: 'Summary',
                  recommendations: [],
                  steps: [],
                },
                xml_report: '<deadlock/>',
              },
            ],
            total_count: 60,
            page,
            page_size: 25,
            available_databases: ['OrdersDB'],
          },
        });
      }
      return baseImpl(req);
    });

    render(
      <MemoryRouter initialEntries={['/deadlocks?server=sql-prod']}>
        <Routes>
          <Route path="/deadlocks" element={<PageFour />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('SELECT page_1;')).toBeInTheDocument());
    expect(screen.getByText('Page 1 of 3')).toBeInTheDocument();
    expect(countFetches('/resources/deadlocksSummary?')).toBe(1);

    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    await waitFor(() => expect(screen.getByText('SELECT page_2;')).toBeInTheDocument());
    expect(screen.getByText('Page 2 of 3')).toBeInTheDocument();
    expect(countFetches('/resources/deadlocks?')).toBe(2);
    expect(countFetches('/resources/deadlocksSummary?')).toBe(1);
  });

  test('Deadlocks deep link with deadlockId loads drawer directly while table request is still pending', async () => {
    const pendingList = new Subject<any>();
    const baseImpl = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((req: { url: string }) => {
      if (req.url.includes('/resources/deadlocks?')) {
        return pendingList.asObservable();
      }
      if (req.url.includes('/resources/deadlock?')) {
        return of({
          data: {
            id: 'dl-deep',
            server: 'sql-prod',
            timestamp: '2026-11-27T10:18:42Z',
            xml_hash: 'hash-deep',
            fingerprint: 'fp-deep',
            pattern_occurrences: 1,
            victim_spid: '86',
            databases: ['retail_oms'],
            max_wait_ms: 3127,
            processes: [
              {
                id: 'p1',
                is_victim: true,
                spid: '86',
                ecid: '0',
                status: 'suspended',
                wait_time_ms: 3127,
                wait_resource: 'KEY: 13:1',
                lock_mode: 'S',
                log_used: 0,
                priority: '0',
                tran_count: '0',
                transaction_name: 'SELECT',
                isolation_level: 'read committed (2)',
                client_app: 'horizon-retail-oms',
                host_name: 'app-1',
                login_name: 'sa',
                current_db: '13',
                current_db_name: 'retail_oms',
                frames: [],
                input_buf: 'SELECT * FROM retail.accounts;',
                active_sql: 'SELECT * FROM retail.accounts;',
              },
            ],
            resources: [],
            diagnosis: {
              pattern: 'reverse_order',
              pattern_label: 'Reverse-Order Page Lock',
              severity: 'error',
              summary: 'Direct deadlock summary loaded without waiting for table.',
              recommendations: [],
              steps: [],
            },
            xml_report: '<deadlock/>',
          },
        });
      }
      return baseImpl(req);
    });

    render(
      <MemoryRouter initialEntries={['/deadlocks?server=sql-prod&deadlockId=dl-deep']}>
        <Routes>
          <Route path="/deadlocks" element={<PageFour />} />
        </Routes>
      </MemoryRouter>
    );

    // Drawer opens and renders full deadlock content even though /resources/deadlocks has never resolved!
    await waitFor(() =>
      expect(screen.getByText('Direct deadlock summary loaded without waiting for table.')).toBeInTheDocument()
    );
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(countFetches('/resources/deadlock?id=dl-deep')).toBe(1);
    expect(countFetches('/resources/deadlocks?')).toBe(1);
  });

  test('Query Metrics deep link with queryHash opens drawer and fetches drawer data while table request is still pending', async () => {
    const pendingList = new Subject<any>();
    const baseImpl = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((req: { url: string }) => {
      if (req.url.includes('/resources/queryMetrics?')) {
        return pendingList.asObservable();
      }
      if (req.url.includes('/resources/queryMetric?')) {
        return of({
          data: {
            query_hash: '0xmetric1',
            database: 'OrdersDB',
            text: 'SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC',
            execution_count: 120,
            total_elapsed_ms: 4200,
            avg_elapsed_ms: 35,
            last_elapsed_ms: 40,
            total_worker_ms: 2100,
            avg_worker_ms: 17.5,
            total_logical_reads: 50000,
            avg_logical_reads: 416.7,
            total_physical_reads: 10,
            avg_physical_reads: 0.08,
            total_logical_writes: 0,
            avg_logical_writes: 0,
            total_rows: 12000,
            total_spills: 0,
            avg_spills: 0,
            total_grant_kb: 122880,
            avg_grant_kb: 1024,
            avg_used_grant_kb: 512,
            avg_ideal_grant_kb: 512,
            memory_grant_waste_pct: 50,
            avg_rows: 100,
            avg_dop: 1,
            elapsed_share_pct: 0,
            cpu_share_pct: 0,
            reads_share_pct: 0,
            last_execution_time: '2026-11-27T10:00:00Z',
            issue_flags: [],
          },
        });
      }
      if (req.url.includes('/resources/queryPlans?')) {
        return of({ data: { plans: [] } });
      }
      return baseImpl(req);
    });

    render(
      <MemoryRouter initialEntries={['/query_metrics?server=sql-prod&queryHash=0xmetric1']}>
        <Routes>
          <Route path="/query_metrics" element={<PageThree />} />
        </Routes>
      </MemoryRouter>
    );

    // Drawer opens and loads SQL & child panels while /resources/queryMetrics? is still pending!
    await waitFor(() => expect(screen.getByRole('dialog')).toBeInTheDocument());
    await waitFor(() => {
      const dialogText = screen.getByRole('dialog').textContent || '';
      expect(dialogText).toContain('OrdersDB');
      expect(dialogText).toContain('dbo.Orders');
      expect(dialogText).toContain('120');
    });
    expect(countFetches('/resources/queryMetric?')).toBe(1);
    expect(countFetches('/resources/queryPlans?')).toBe(1);
    expect(countFetches('/resources/queryMetricsSeries?')).toBe(1);
    expect(countFetches('/resources/queryMetrics?')).toBe(1);

    // Query Metric drawer header includes View Deadlocks and pre-filtered View Snapshots links
    const dialog = screen.getByRole('dialog');
    const dlHref = within(dialog).getByRole('link', { name: /View Deadlocks/i }).getAttribute('href') || '';
    expect(dlHref).toContain('/deadlocks?');
    expect(dlHref).toContain('queryHash=0xmetric1');

    const snapsHref = within(dialog).getByRole('link', { name: /View Snapshots/i }).getAttribute('href') || '';
    expect(snapsHref).toContain('/snapshots?');
    expect(snapsHref).toContain('db=OrdersDB');
    expect(snapsHref).toContain('q=0xmetric1');
  });

  test('Plan Analysis drawer header exposes Query Profile, Deadlocks, and full Snapshot sample links', async () => {
    render(
      <MemoryRouter initialEntries={['/plan_analysis?server=sql-prod&snapId=snap-1&sampleId=sample-1']}>
        <Routes>
          <Route path="/plan_analysis" element={<PageTwo />} />
        </Routes>
      </MemoryRouter>
    );

    const dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(within(dialog).getByRole('link', { name: /Query Profile/i })).toBeInTheDocument());

    const profileHref = within(dialog).getByRole('link', { name: /Query Profile/i }).getAttribute('href') || '';
    expect(profileHref).toContain('/query_metrics?');
    expect(profileHref).toContain('queryHash=0xabc');
    expect(profileHref).toContain('queryDb=OrdersDB');

    const deadlocksHref = within(dialog).getByRole('link', { name: /Deadlocks/i }).getAttribute('href') || '';
    expect(deadlocksHref).toContain('/deadlocks?');
    expect(deadlocksHref).toContain('queryHash=0xabc');

    const snapshotHref = within(dialog).getByRole('link', { name: /Open Snapshot/i }).getAttribute('href') || '';
    expect(snapshotHref).toContain('/snapshots?');
    expect(snapshotHref).toContain('snapId=snap-1');
    expect(snapshotHref).toContain('sampleId=sample-1');
  });

  test('Snapshots drawer and sample rows expose Query Profile, Plan Analysis, and Deadlocks links', async () => {
    render(
      <MemoryRouter initialEntries={['/snapshots?server=sql-prod&snapId=snap-1&sampleId=sample-1']}>
        <Routes>
          <Route path="/snapshots" element={<PageOne />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByRole('link', { name: 'Open Query Profile' })).toBeInTheDocument(), {
      timeout: 5000,
    });
    const rowProfileHref = screen.getByRole('link', { name: 'Open Query Profile' }).getAttribute('href') || '';
    expect(rowProfileHref).toContain('/query_metrics?');
    expect(rowProfileHref).toContain('queryHash=0xabc');
    expect(rowProfileHref).toContain('queryDb=OrdersDB');

    const dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(within(dialog).getByRole('link', { name: /Query Profile/i })).toBeInTheDocument());
    const planHref = within(dialog).getByRole('link', { name: /Plan Analysis/i }).getAttribute('href') || '';
    expect(planHref).toContain('/plan_analysis?');
    expect(planHref).toContain('q=0xabc');
    expect(planHref).toContain('db=OrdersDB');

    const dlHref = within(dialog).getByRole('link', { name: /Deadlocks/i }).getAttribute('href') || '';
    expect(dlHref).toContain('/deadlocks?');
    expect(dlHref).toContain('queryHash=0xabc');
  });

  test('Deadlocks table rows expose Snapshots (±2m with db) and Victim Query Profile links', async () => {
    const baseImpl = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((req: { url: string }) => {
      if (req.url.includes('/resources/deadlocks?')) {
        return of({
          data: {
            deadlocks: [
              {
                id: 'dl-link',
                server: 'sql-prod',
                timestamp: '2026-11-27T10:18:42Z',
                xml_hash: 'h1',
                fingerprint: 'fp1',
                pattern_occurrences: 1,
                victim_spid: '64',
                databases: ['OrdersDB'],
                victim_query_hashes: ['0xvic1'],
                max_wait_ms: 1500,
                processes: [
                  {
                    id: 'p1',
                    is_victim: true,
                    spid: '64',
                    ecid: '0',
                    status: 'suspended',
                    wait_time_ms: 1500,
                    wait_resource: 'KEY: 6:1',
                    lock_mode: 'X',
                    log_used: 100,
                    priority: '0',
                    tran_count: '1',
                    transaction_name: 'user_transaction',
                    isolation_level: 'read committed (2)',
                    client_app: 'App',
                    host_name: 'host',
                    login_name: 'sa',
                    current_db: '6',
                    current_db_name: 'OrdersDB',
                    query_hash: '0xvic1',
                    frames: [],
                    input_buf: 'UPDATE dbo.Orders SET Status = 1;',
                    active_sql: 'UPDATE dbo.Orders SET Status = 1;',
                  },
                ],
                resources: [],
                diagnosis: {
                  pattern: 'reverse_order',
                  pattern_label: 'Reverse-Order Lock Cycle',
                  severity: 'error',
                  summary: 'Summary',
                  recommendations: [],
                  steps: [],
                },
                xml_report: '<deadlock/>',
              },
            ],
            total_count: 1,
            page: 1,
            page_size: 25,
            available_databases: ['OrdersDB'],
          },
        });
      }
      return baseImpl(req);
    });

    render(
      <MemoryRouter initialEntries={['/deadlocks?server=sql-prod']}>
        <Routes>
          <Route path="/deadlocks" element={<PageFour />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByRole('link', { name: 'Open Victim Query Profile' })).toBeInTheDocument());
    const vicHref = screen.getByRole('link', { name: 'Open Victim Query Profile' }).getAttribute('href') || '';
    expect(vicHref).toContain('/query_metrics?');
    expect(vicHref).toContain('queryHash=0xvic1');
    expect(vicHref).toContain('queryDb=OrdersDB');

    const snapsHref = screen.getByRole('link', { name: 'Open Snapshots around deadlock' }).getAttribute('href') || '';
    expect(snapsHref).toContain('/snapshots?');
    expect(snapsHref).toContain('db=OrdersDB');
    expect(snapsHref).toContain('from=');
    expect(snapsHref).toContain('to=');
  });

  test('Clickable KPI cards, badges, and wait bars toggle filters without opening drawers', async () => {
    // 1. Snapshots: clicking a wait bar segment filters wait event without expanding the row
    const snapView = render(
      <MemoryRouter initialEntries={['/snapshots?server=sql-prod']}>
        <Routes>
          <Route path="/snapshots" element={<PageOne />} />
        </Routes>
      </MemoryRouter>
    );
    await waitFor(() => expect(screen.getByRole('button', { name: 'Filter by wait event LCK_M_X' })).toBeInTheDocument());
    const waitBtn = screen.getByRole('button', { name: 'Filter by wait event LCK_M_X' });
    fireEvent.click(waitBtn);
    expect(waitBtn).toHaveAttribute('aria-pressed', 'true');
    expect(countFetches('/resources/snapshotSamples')).toBe(0);
    fireEvent.click(waitBtn);
    expect(waitBtn).toHaveAttribute('aria-pressed', 'false');
    snapView.unmount();

    // 2. Query Metrics: clicking Flagged / Spilling Queries KPI card filters to flagged queries; clicking issue badge toggles filter without opening drawer
    const metricsView = render(
      <MemoryRouter initialEntries={['/query_metrics?server=sql-prod']}>
        <Routes>
          <Route path="/query_metrics" element={<PageThree />} />
        </Routes>
      </MemoryRouter>
    );
    await waitFor(() => expect(screen.getByText('SELECT * FROM dbo.BigArchiveTable')).toBeInTheDocument());
    expect(screen.getByText('SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC')).toBeInTheDocument();

    const flaggedKpi = screen.getByRole('button', { name: /Flagged \/ Spilling Queries/i });
    fireEvent.click(flaggedKpi);
    expect(flaggedKpi).toHaveAttribute('aria-pressed', 'true');
    expect(screen.queryByText('SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC')).not.toBeInTheDocument();
    expect(screen.getByText('SELECT * FROM dbo.BigArchiveTable')).toBeInTheDocument();

    // Clicking the Spills badge in the row toggles the issue filter without opening the drawer
    const spillsBadge = screen.getByRole('button', { name: 'Spills', pressed: false });
    fireEvent.click(spillsBadge);
    expect(spillsBadge).toHaveAttribute('aria-pressed', 'true');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    metricsView.unmount();

    // 3. Deadlocks: clicking Most Contested Object KPI sets search query; clicking Pattern badge does not open drawer
    const dlView = render(
      <MemoryRouter initialEntries={['/deadlocks?server=sql-prod']}>
        <Routes>
          <Route path="/deadlocks" element={<PageFour />} />
        </Routes>
      </MemoryRouter>
    );
    await waitFor(() => expect(screen.getByRole('button', { name: /Most Contested Object/i })).toBeInTheDocument());
    const objKpi = screen.getByRole('button', { name: /Most Contested Object/i });
    fireEvent.click(objKpi);
    expect((screen.getByPlaceholderText(/Filter by SQL, table/i) as HTMLInputElement).value).toBe('dbo.Inventory');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    dlView.unmount();
  });

  test('Drawer Prev/Next controls, keyboard shortcuts, tab URL sync, and QueryDetails context strip work seamlessly', async () => {
    // 1. Query Metrics drawer: Prev/Next buttons + ']' / '[' shortcuts step through sorted rows and tab syncs to URL
    const { useLocation } = jest.requireActual('react-router-dom');
    const LocationSpy = () => {
      const loc = useLocation();
      return <div data-testid="location-search">{loc.search}</div>;
    };

    const metricsView = render(
      <MemoryRouter initialEntries={['/query_metrics?server=sql-prod']}>
        <Routes>
          <Route
            path="/query_metrics"
            element={
              <>
                <LocationSpy />
                <PageThree />
              </>
            }
          />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() =>
      expect(screen.getByText('SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC')).toBeInTheDocument()
    );

    // Open first query
    fireEvent.click(screen.getByText('SELECT TOP 100 * FROM dbo.Orders ORDER BY CreatedAt DESC').closest('tr')!);
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('1 / 2')).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Previous query' })).toBeDisabled();
    expect(within(dialog).getByRole('button', { name: 'Next query' })).not.toBeDisabled();

    // Switch tab -> updates ?tab=plans in URL
    fireEvent.click(within(dialog).getByRole('tab', { name: /Plans & Diff/i }));
    expect(screen.getByTestId('location-search').textContent).toContain('tab=plans');

    // Step Next via ']' keyboard shortcut -> moves to 2 / 2 without re-fetching queryMetrics list
    fireEvent.keyDown(window, { key: ']' });
    await waitFor(() => expect(within(dialog).getByText('2 / 2')).toBeInTheDocument());
    expect(screen.getByTestId('location-search').textContent).toContain('queryHash=0xmetric2');
    expect(countFetches('/resources/queryMetrics?')).toBe(1);

    // Step Back via '[' keyboard shortcut -> returns to 1 / 2
    fireEvent.keyDown(window, { key: '[' });
    await waitFor(() => expect(within(dialog).getByText('1 / 2')).toBeInTheDocument());
    expect(screen.getByTestId('location-search').textContent).toContain('queryHash=0xmetric1');
    metricsView.unmount();

    // 2. Plan Analysis drawer: context strip stays visible on Execution Plan tab & tab switches sync to URL
    const planView = render(
      <MemoryRouter initialEntries={['/plan_analysis?server=sql-prod&snapId=snap-1&sampleId=sample-1']}>
        <Routes>
          <Route
            path="/plan_analysis"
            element={
              <>
                <LocationSpy />
                <PageTwo />
              </>
            }
          />
        </Routes>
      </MemoryRouter>
    );

    const planDialog = await screen.findByRole('dialog');
    await waitFor(() => expect(within(planDialog).getByRole('button', { name: 'Copy Query Hash' })).toBeInTheDocument());
    expect(planDialog.textContent).toContain('DB: OrdersDB');
    expect(planDialog.textContent).toContain('SID: 52');

    // Switch to Overview tab -> syncs ?tab=overview and exposes copy buttons on identifiers
    fireEvent.click(within(planDialog).getByRole('tab', { name: 'Overview' }));
    expect(screen.getByTestId('location-search').textContent).toContain('tab=overview');
    expect(within(planDialog).getByRole('button', { name: 'Copy Snapshot ID' })).toBeInTheDocument();
    expect(within(planDialog).getByRole('button', { name: 'Copy Sample ID' })).toBeInTheDocument();
    planView.unmount();
  });

  test('Deadlocks search input debounces backend requests until settled or Enter is pressed', async () => {
    render(
      <MemoryRouter initialEntries={['/deadlocks?server=sql-prod']}>
        <Routes>
          <Route path="/deadlocks" element={<PageFour />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('UPDATE dbo.Inventory SET Qty = Qty - 1;')).toBeInTheDocument());
    expect(countFetches('/resources/deadlocks?')).toBe(1);
    expect(countFetches('/resources/deadlocksSummary?')).toBe(1);

    const searchInput = screen.getByPlaceholderText(/Filter by SQL, table/i);
    fireEvent.change(searchInput, { target: { value: 'I' } });
    fireEvent.change(searchInput, { target: { value: 'In' } });
    fireEvent.change(searchInput, { target: { value: 'Inv' } });

    // Input reflects typing immediately without firing per-keystroke requests
    expect((searchInput as HTMLInputElement).value).toBe('Inv');
    expect(countFetches('/resources/deadlocks?')).toBe(1);
    expect(countFetches('/resources/deadlocksSummary?')).toBe(1);

    // Pressing Enter flushes immediately as a single pair of requests
    fireEvent.keyDown(searchInput, { key: 'Enter' });
    await waitFor(() => expect(countFetches('/resources/deadlocks?')).toBe(2));
    expect(countFetches('/resources/deadlocksSummary?')).toBe(2);
  });

  test('QuerySamplesPanel renders valid rgba() wait event colors', async () => {
    const baseImpl = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((req: { url: string }) => {
      if (req.url.includes('/resources/querySamples?')) {
        return of({
          data: {
            total_samples: 10,
            wait_events: [{ wait_type: 'LCK_M_X', sample_count: 10, share_pct: 100, avg_wait_ms: 420 }],
            callers: [],
            samples: [],
          },
        });
      }
      if (req.url.includes('/resources/queryPlans?')) {
        return of({ data: { plans: [] } });
      }
      return baseImpl(req);
    });

    render(
      <MemoryRouter initialEntries={['/query_metrics?server=sql-prod&queryHash=0xmetric1&tab=waits']}>
        <Routes>
          <Route path="/query_metrics" element={<PageThree />} />
        </Routes>
      </MemoryRouter>
    );

    const dialog = await screen.findByRole('dialog');
    const barSegment = await waitFor(() => {
      const el = dialog.querySelector('[title="LCK_M_X: 100.0%"]') as HTMLElement | null;
      expect(el).toBeTruthy();
      return el!;
    });
    expect(barSegment.style.background).toContain('rgba(');
  });
});
