import React from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { PlanNode, PlanNodeComponent } from './planNode';

describe('PlanNodeComponent operator details', () => {
  test('renders table/index target, seek predicates, residual predicate, rows read, and collapsible output columns', () => {
    const node: PlanNode = {
      name: 'Index Seek',
      estimated_rows: 12,
      subtree_cost: 0.42,
      node_cost: 0.42,
      header: {
        physical_op: 'Index Seek',
        logical_op: 'Index Seek',
        estimate_cpu: 0.01,
        estimate_io: 0.41,
        estimate_rows: 12,
        estimated_cost: 0.42,
        parallel: '0',
      },
      details: {
        database: 'retail_oms',
        schema: 'dbo',
        table: 'orders',
        index: 'IX_orders_account',
        index_kind: 'NonClustered',
        ordered: true,
        scan_direction: 'FORWARD',
        seek_predicates: ['orders.account_code = @AccountCode'],
        predicate: '[retail_oms].[dbo].[orders].[remaining_qty] > (0)',
        estimate_rows_read: 5000,
        table_cardinality: 1200000,
        avg_row_size: 96,
        output_columns: ['orders.order_id', 'orders.symbol', 'orders.remaining_qty'],
      },
      nodes: [],
    };

    render(<PlanNodeComponent node={node} level={1} totalPlanCost={0.42} />);

    expect(screen.getByText('dbo.orders [IX_orders_account]')).toBeInTheDocument();
    expect(screen.getByText('Ordered FORWARD')).toBeInTheDocument();
    expect(screen.getByText('orders.account_code = @AccountCode')).toBeInTheDocument();
    expect(screen.getByText('[retail_oms].[dbo].[orders].[remaining_qty] > (0)')).toBeInTheDocument();
    expect(screen.getByText('5,000')).toBeInTheDocument();
    expect(screen.getByText('96 B')).toBeInTheDocument();

    // Output columns collapsed by default, shown on click
    expect(screen.queryByText(/orders\.order_id/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Output Columns \(3\)/i }));
    expect(screen.getByText('orders.order_id, orders.symbol, orders.remaining_qty')).toBeInTheDocument();
  });

  test('renders Key Lookup badge, Sort Order By, Filter expression, and operator warnings', () => {
    const root: PlanNode = {
      name: 'Sort',
      estimated_rows: 100,
      subtree_cost: 1.0,
      node_cost: 1.0,
      header: { physical_op: 'Sort', logical_op: 'Sort' },
      details: {
        distinct_sort: true,
        order_by: ['trades.created_at DESC', 'trades.id ASC'],
        warnings: ['Spill to TempDB'],
      },
      nodes: [
        {
          name: 'Clustered Index Seek',
          estimated_rows: 100,
          subtree_cost: 0.4,
          node_cost: 0.4,
          header: { physical_op: 'Clustered Index Seek', logical_op: 'Clustered Index Seek' },
          details: {
            schema: 'dbo',
            table: 'trades',
            index: 'PK_trades',
            is_lookup: true,
          },
          nodes: [],
        },
        {
          name: 'Filter',
          estimated_rows: 50,
          subtree_cost: 0.1,
          node_cost: 0.1,
          header: { physical_op: 'Filter', logical_op: 'Filter' },
          details: {
            predicate: '[Expr1002]<>(0)',
          },
          nodes: [],
        },
      ],
    };

    render(<PlanNodeComponent node={root} level={1} totalPlanCost={1.0} />);

    expect(screen.getByText('Distinct')).toBeInTheDocument();
    expect(screen.getByText('trades.created_at DESC, trades.id ASC')).toBeInTheDocument();
    expect(screen.getByText('Spill to TempDB')).toBeInTheDocument();
    expect(screen.getByText('Key Lookup')).toBeInTheDocument();
    expect(screen.getByText('dbo.trades [PK_trades]')).toBeInTheDocument();
    expect(screen.getByText('Filter:')).toBeInTheDocument();
    expect(screen.getByText('[Expr1002]<>(0)')).toBeInTheDocument();
  });
});
