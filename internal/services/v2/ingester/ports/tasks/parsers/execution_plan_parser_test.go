package parsers_test

import (
	"embed"
	"testing"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/ports/tasks/parsers"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
	"github.com/stretchr/testify/require"
)

//go:embed testdata
var testData embed.FS

func fetchChildNodes(node *dbmv1.PlanNode) []*dbmv1.PlanNode {
	n := make([]*dbmv1.PlanNode, 0)
	n = append(n, node.Nodes...)
	for _, childNode := range node.Nodes {
		n = append(n, fetchChildNodes(childNode)...)
	}
	return n
}
func TestParseExecutionPlan(t *testing.T) {
	tcs := []struct {
		Name         string
		file         string
		nodeCount    int
		warningCount int
	}{
		{
			Name:      "NestedLoops",
			file:      "testdata/nested_loops_plan.xml",
			nodeCount: 10,
		},
		{
			Name:      "BulkInsert",
			file:      "testdata/bulk_insert.xml",
			nodeCount: 7,
		},
		{
			Name:      "Select with Groupby",
			file:      "testdata/select_groupby.xml",
			nodeCount: 4,
		},
		{
			Name:         "Implicit conv",
			file:         "testdata/loop_with_implicit_conversion.xml",
			nodeCount:    3,
			warningCount: 1,
		},
		{
			Name:         "Implicit conv on variable",
			file:         "testdata/implicit_conv_non_affecting.xml",
			nodeCount:    2,
			warningCount: 0,
		},
		{
			Name:         "Table scan",
			file:         "testdata/table_scan.xml",
			nodeCount:    2,
			warningCount: 1,
		},
		{
			Name:         "Missing index",
			file:         "testdata/missing_index.xml",
			nodeCount:    3,
			warningCount: 1,
		},
		{
			Name:         "Missing index multiple",
			file:         "testdata/missing_index_mult.xml",
			nodeCount:    3,
			warningCount: 0,
		},
		{
			Name:         "Nested loops self join",
			file:         "testdata/nested_loops2.xml",
			nodeCount:    8,
			warningCount: 0,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.Name, func(t *testing.T) {
			data, err := testData.ReadFile(tc.file)
			require.NoError(t, err)
			parsed, err := parsers.ParseExecutionPlan(string(data))
			require.NoError(t, err)
			require.NotNil(t, parsed)
			protoParsed, err := parsers.PlanToProto("aaa", common_domain.ServerMeta{Host: "server"}, parsed)
			require.NoError(t, err)
			require.NotNil(t, protoParsed)
			require.NotNil(t, protoParsed.Plan)
			require.Equal(t, "aaa", protoParsed.Plan.PlanHandle)
			require.Equal(t, string(data), protoParsed.Plan.XmlPlan)
			allNodes := make([]*dbmv1.PlanNode, 0)
			nodes := protoParsed.Nodes
			for _, node := range nodes {
				allNodes = append(allNodes, fetchChildNodes(node)...)
				allNodes = append(allNodes, node)
			}
			for _, node := range allNodes {
				require.NotNil(t, node)
				require.NotZero(t, node.NodeCost)
				require.NotZero(t, node.SubtreeCost)
				require.NotZero(t, node.Name)
			}
			require.Equal(t, tc.nodeCount, len(allNodes))
			require.Equal(t, tc.warningCount, len(protoParsed.Warnings))
		})
	}
}

func TestParseExecutionPlanNodeDetails(t *testing.T) {
	parseFile := func(t *testing.T, file string) []*dbmv1.PlanNode {
		t.Helper()
		data, err := testData.ReadFile(file)
		require.NoError(t, err)
		parsed, err := parsers.ParseExecutionPlan(string(data))
		require.NoError(t, err)
		protoParsed, err := parsers.PlanToProto("handle", common_domain.ServerMeta{Host: "srv"}, parsed)
		require.NoError(t, err)
		var all []*dbmv1.PlanNode
		for _, n := range protoParsed.Nodes {
			all = append(all, n)
			all = append(all, fetchChildNodes(n)...)
		}
		return all
	}

	t.Run("Clustered Index Scan object, cardinality, and residual predicate", func(t *testing.T) {
		nodes := parseFile(t, "testdata/table_scan.xml")
		var scan *dbmv1.PlanNode
		for _, n := range nodes {
			if n.GetHeader().GetPhysicalOp() == "Clustered Index Scan" {
				scan = n
				break
			}
		}
		require.NotNil(t, scan)
		d := scan.GetDetails()
		require.NotNil(t, d)
		require.Equal(t, "master", d.GetDatabase())
		require.Equal(t, "dbo", d.GetSchema())
		require.Equal(t, "trades", d.GetTable())
		require.Equal(t, "PK__trades__3213E83F36668621", d.GetIndex())
		require.Equal(t, "Clustered", d.GetIndexKind())
		require.InDelta(t, 2027000, d.GetTableCardinality(), 1)
		require.Equal(t, "[master].[dbo].[trades].[price]>[@1]", d.GetPredicate())
		require.NotEmpty(t, d.GetOutputColumns())
	})

	t.Run("Clustered Index Seek predicates, scan direction, and residual predicate", func(t *testing.T) {
		nodes := parseFile(t, "testdata/implicit_conv_non_affecting.xml")
		var seek *dbmv1.PlanNode
		for _, n := range nodes {
			if n.GetHeader().GetPhysicalOp() == "Clustered Index Seek" {
				seek = n
				break
			}
		}
		require.NotNil(t, seek)
		d := seek.GetDetails()
		require.NotNil(t, d)
		require.Equal(t, "trades", d.GetTable())
		require.True(t, d.GetOrdered())
		require.Equal(t, "FORWARD", d.GetScanDirection())
		require.NotEmpty(t, d.GetSeekPredicates())
		require.Contains(t, d.GetSeekPredicates()[0], "trades.id = CONVERT_IMPLICIT(int,[@2],0)")
		require.Equal(t, "[master].[dbo].[trades].[strategy]=[@1]", d.GetPredicate())
	})

	t.Run("Filter, Stream Aggregate GroupBy, and operator Warnings", func(t *testing.T) {
		nodes := parseFile(t, "testdata/select_groupby.xml")
		var filterNode, aggNode, scanNode *dbmv1.PlanNode
		for _, n := range nodes {
			switch n.GetHeader().GetPhysicalOp() {
			case "Filter":
				filterNode = n
			case "Stream Aggregate":
				aggNode = n
			case "Index Scan":
				scanNode = n
			}
		}
		require.NotNil(t, filterNode)
		require.Equal(t, "[Expr1002]<>(0.00000000)", filterNode.GetDetails().GetPredicate())

		require.NotNil(t, aggNode)
		require.Contains(t, aggNode.GetDetails().GetGroupBy(), "trades.strategy")
		require.Contains(t, aggNode.GetDetails().GetGroupBy(), "trades.asset")

		require.NotNil(t, scanNode)
		require.Equal(t, "trades", scanNode.GetDetails().GetTable())
		require.Equal(t, "trades_group_01_idx", scanNode.GetDetails().GetIndex())
		require.NotEmpty(t, scanNode.GetDetails().GetWarnings())
		require.Contains(t, scanNode.GetDetails().GetWarnings()[0], "Columns With No Statistics")
	})

	t.Run("Sort OrderBy, DML Index Insert object, and Remote Scan", func(t *testing.T) {
		nodes := parseFile(t, "testdata/bulk_insert.xml")
		var sortNode, insertNode, remoteNode *dbmv1.PlanNode
		for _, n := range nodes {
			switch n.GetHeader().GetPhysicalOp() {
			case "Sort":
				sortNode = n
			case "Index Insert":
				insertNode = n
			case "Remote Scan":
				remoteNode = n
			}
		}
		require.NotNil(t, sortNode)
		require.NotEmpty(t, sortNode.GetDetails().GetOrderBy())
		require.Contains(t, sortNode.GetDetails().GetOrderBy()[0], "trades.strategy ASC")

		require.NotNil(t, insertNode)
		require.Equal(t, "trades", insertNode.GetDetails().GetTable())
		require.Equal(t, "trades_group_01_idx", insertNode.GetDetails().GetIndex())

		require.NotNil(t, remoteNode)
		require.Equal(t, "STREAM", remoteNode.GetDetails().GetRemoteObject())
	})

	t.Run("Key Lookup flag detected on Clustered Index Seek with Lookup=1", func(t *testing.T) {
		nodes := parseFile(t, "testdata/param_sniffing.xml")
		foundLookup := false
		for _, n := range nodes {
			if n.GetDetails().GetIsLookup() {
				foundLookup = true
				require.Equal(t, "trades", n.GetDetails().GetTable())
				require.Equal(t, "PK__trades__3213E83F36668621", n.GetDetails().GetIndex())
			}
		}
		require.True(t, foundLookup, "expected Key Lookup node with Lookup=1 in param_sniffing.xml")
	})
}

func TestParseExecutionPlanCompileContext(t *testing.T) {
	xmlPlan := `<?xml version="1.0" encoding="utf-8"?>
<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.539">
  <BatchSequence>
    <Batch>
      <Statements>
        <StmtSimple StatementText="SELECT * FROM dbo.Orders WHERE TenantId = @p0" StatementId="1" StatementType="SELECT" StatementSubTreeCost="19.4" StatementEstRows="482000" QueryPlanHash="0xF9C0118832AA09E1" StatementOptmLevel="FULL" StatementOptmEarlyAbortReason="TimeOut">
          <StatementSetOptions ANSI_NULLS="true" ANSI_PADDING="true" ANSI_WARNINGS="true" ARITHABORT="false" CONCAT_NULL_YIELDS_NULL="true" NUMERIC_ROUNDABORT="false" QUOTED_IDENTIFIER="true" />
          <QueryPlan DegreeOfParallelism="4" CachedPlanSize="192" CompileTime="44" CompileCPU="38">
            <MemoryGrantInfo SerialRequiredMemory="1024" SerialDesiredMemory="188416" GrantedMemory="188416" MaxUsedMemory="12697" />
            <RelOp NodeId="0" PhysicalOp="Clustered Index Scan" LogicalOp="Clustered Index Scan" EstimateRows="482000" EstimateIO="10.0" EstimateCPU="2.0" EstimatedTotalSubtreeCost="19.4">
              <IndexScan><Object Database="[OrdersDB]" Schema="[dbo]" Table="[Orders]" Index="[PK_Orders]" /></IndexScan>
            </RelOp>
            <ParameterList>
              <ColumnReference Column="@p0" ParameterDataType="int" ParameterCompiledValue="(9901)" />
              <ColumnReference Column="@p1" ParameterDataType="varchar(20)" ParameterCompiledValue="('OPEN')" />
            </ParameterList>
          </QueryPlan>
        </StmtSimple>
      </Statements>
    </Batch>
  </BatchSequence>
</ShowPlanXML>`

	parsed, err := parsers.ParseExecutionPlan(xmlPlan)
	require.NoError(t, err)
	protoPlan, err := parsers.PlanToProto("handle-1", common_domain.ServerMeta{Host: "srv"}, parsed)
	require.NoError(t, err)

	cc := protoPlan.GetCompileContext()
	require.NotNil(t, cc)
	require.Equal(t, "0xF9C0118832AA09E1", cc.GetQueryPlanHash())
	require.Equal(t, "FULL", cc.GetOptimizationLevel())
	require.Equal(t, "TimeOut", cc.GetEarlyAbortReason())
	require.Equal(t, int64(44), cc.GetCompileTimeMs())
	require.Equal(t, int64(38), cc.GetCompileCpuMs())
	require.Equal(t, int64(192), cc.GetCachedPlanSizeKb())
	require.Equal(t, int32(4), cc.GetDegreeOfParallelism())
	require.Equal(t, int64(188416), cc.GetGrantedMemoryKb())
	require.Equal(t, int64(12697), cc.GetMaxUsedMemoryKb())
	require.Equal(t, false, cc.GetSetOptions()["ARITHABORT"])
	require.Equal(t, true, cc.GetSetOptions()["ANSI_NULLS"])
	require.Len(t, cc.GetParameters(), 2)
	require.Equal(t, "@p0", cc.GetParameters()[0].GetName())
	require.Equal(t, "(9901)", cc.GetParameters()[0].GetCompiledValue())
	require.Equal(t, "int", cc.GetParameters()[0].GetDataType())
}
