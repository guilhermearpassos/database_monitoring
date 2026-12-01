package parsers

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
)

// ParsedExecutionPlan represents the root of the execution plan XML
type ParsedExecutionPlan struct {
	XMLName xml.Name `xml:"ShowPlanXML"`
	Version string   `xml:"Version,attr"`
	Batches []Batch  `xml:"BatchSequence>Batch"`
	Raw     string
}

// Batch represents a batch of statements
type Batch struct {
	Statements Statements `xml:"Statements"`
}

// Statements can contain both simple statements and conditional statements (like while loops)
type Statements struct {
	StmtSimple []StmtSimple `xml:"StmtSimple"`
	StmtCond   []StmtCond   `xml:"StmtCond"`
}

// StmtSimple represents a simple SQL statement
type StmtSimple struct {
	StatementText                 string               `xml:"StatementText,attr"`
	StatementId                   string               `xml:"StatementId,attr"`
	StatementType                 string               `xml:"StatementType,attr"`
	StatementSubTreeCost          float64              `xml:"StatementSubTreeCost,attr"`
	StatementEstRows              float64              `xml:"StatementEstRows,attr"`
	QueryPlanHash                 string               `xml:"QueryPlanHash,attr"`
	StatementOptmLevel            string               `xml:"StatementOptmLevel,attr"`
	StatementOptmEarlyAbortReason string               `xml:"StatementOptmEarlyAbortReason,attr"`
	StatementSetOptions           *StatementSetOptions `xml:"StatementSetOptions"`
	QueryPlan                     *QueryPlan           `xml:"QueryPlan"` // Pointer because not all statements have query plans
}

// StatementSetOptions captures session SET options active at plan compile time.
type StatementSetOptions struct {
	AnsiNulls            string `xml:"ANSI_NULLS,attr"`
	AnsiPadding          string `xml:"ANSI_PADDING,attr"`
	AnsiWarnings         string `xml:"ANSI_WARNINGS,attr"`
	ArithAbort           string `xml:"ARITHABORT,attr"`
	ConcatNullYieldsNull string `xml:"CONCAT_NULL_YIELDS_NULL,attr"`
	NumericRoundAbort    string `xml:"NUMERIC_ROUNDABORT,attr"`
	QuotedIdentifier     string `xml:"QUOTED_IDENTIFIER,attr"`
}

// StmtCond represents a conditional statement (like while loops, if statements)
type StmtCond struct {
	StatementText string     `xml:"StatementText,attr"`
	StatementId   string     `xml:"StatementId,attr"`
	StatementType string     `xml:"StatementType,attr"`
	Condition     *Condition `xml:"Condition"`
	Then          *Then      `xml:"Then"`
	Else          *Else      `xml:"Else"` // For if/else statements
}

// Condition represents the condition part of a conditional statement
type Condition struct {
	// The condition might have a query plan if it's complex
	QueryPlan *QueryPlan `xml:"QueryPlan"`
}

// Then represents the "then" branch of a conditional statement
type Then struct {
	Statements Statements `xml:"Statements"`
}

// Else represents the "else" branch of a conditional statement
type Else struct {
	Statements Statements `xml:"Statements"`
}

// QueryPlan contains the actual execution plan
type QueryPlan struct {
	DegreeOfParallelism  int32                  `xml:"DegreeOfParallelism,attr"`
	CachedPlanSize       int64                  `xml:"CachedPlanSize,attr"`
	CompileTime          int64                  `xml:"CompileTime,attr"`
	CompileCPU           int64                  `xml:"CompileCPU,attr"`
	MemoryGrantInfo      *MemoryGrantInfo       `xml:"MemoryGrantInfo"`
	ParameterList        []CompiledParamRef     `xml:"ParameterList>ColumnReference"`
	RelOp                RelOp                  `xml:"RelOp"`
	PlanAffectingConvert []PlanAffectingConvert `xml:"Warnings>PlanAffectingConvert"`
	MissingIndexes       *MissingIndexes        `xml:"MissingIndexes"`
	OptimizerStatsUsage  struct {
		StatisticsInfo []StatisticsInfo `xml:"StatisticsInfo"`
	} `xml:"OptimizerStatsUsage"`
}

// MemoryGrantInfo captures memory grant estimates and usage from Showplan XML.
type MemoryGrantInfo struct {
	SerialRequiredMemory int64 `xml:"SerialRequiredMemory,attr"`
	SerialDesiredMemory  int64 `xml:"SerialDesiredMemory,attr"`
	GrantedMemory        int64 `xml:"GrantedMemory,attr"`
	MaxUsedMemory        int64 `xml:"MaxUsedMemory,attr"`
}

// CompiledParamRef captures compile-time sniffed parameter values from <ParameterList>.
type CompiledParamRef struct {
	Column                 string `xml:"Column,attr"`
	ParameterDataType      string `xml:"ParameterDataType,attr"`
	ParameterCompiledValue string `xml:"ParameterCompiledValue,attr"`
}

type PlanAffectingConvert struct {
	XMLName      xml.Name `xml:"PlanAffectingConvert"`
	ConvertIssue string   `xml:"ConvertIssue,attr"`
	Expression   string   `xml:"Expression,attr"`
}

// MissingIndexes contains information about indexes that could improve performance
type MissingIndexes struct {
	MissingIndexGroups []MissingIndexGroup `xml:"MissingIndexGroup"`
}

// MissingIndexGroup represents a group of missing indexes with their impact
type MissingIndexGroup struct {
	Impact       float64      `xml:"Impact,attr"`
	MissingIndex MissingIndex `xml:"MissingIndex"`
}

// MissingIndex contains details about a specific missing index
type MissingIndex struct {
	Database     string        `xml:"Database,attr"`
	Schema       string        `xml:"Schema,attr"`
	Table        string        `xml:"Table,attr"`
	ColumnGroups []ColumnGroup `xml:"ColumnGroup"`
}

// ColumnGroup represents a group of columns (EQUALITY, INEQUALITY, or INCLUDE)
type ColumnGroup struct {
	Usage   string   `xml:"Usage,attr"`
	Columns []Column `xml:"Column"`
}

// Column represents a column in a missing index
type Column struct {
	Name     string `xml:"Name,attr"`
	ColumnId string `xml:"ColumnId,attr"`
}

type StatisticsInfo struct {
	XMLName           xml.Name `xml:"StatisticsInfo"`
	LastUpdate        string   `xml:"LastUpdate,attr"`
	ModificationCount int      `xml:"ModificationCount,attr"`
	SamplingPercent   float64  `xml:"SamplingPercent,attr"`
	Statistics        string   `xml:"Statistics,attr"`
	Table             string   `xml:"Table,attr"`
}

// OperatorHeader represents common attributes for all operators
type OperatorHeader struct {
	NodeId           string  `xml:"NodeId,attr"`
	PhysicalOp       string  `xml:"PhysicalOp,attr"`
	LogicalOp        string  `xml:"LogicalOp,attr"`
	EstimateCPU      float64 `xml:"EstimateCPU,attr"`
	EstimateIO       float64 `xml:"EstimateIO,attr"`
	EstimateRows     float64 `xml:"EstimateRows,attr"`
	EstimateRowsRead float64 `xml:"EstimateRowsRead,attr"`
	EstimatedCost    float64 `xml:"EstimatedTotalSubtreeCost,attr"`
	TableCardinality string  `xml:"TableCardinality,attr"`
	AvgRowSize       int32   `xml:"AvgRowSize,attr"`
	Parallel         string  `xml:"Parallel,attr"`
}

// RelOp represents a relational operation in the execution plan
// The RelOp tag is ALWAYS the parent, and operation-specific tags are children
type RelOp struct {
	OperatorHeader

	// Common elements that can appear in any RelOp
	OutputList    []ColumnRef    `xml:"OutputList>ColumnReference"`
	DefinedValues []DefinedValue `xml:"DefinedValues>DefinedValue"`
	Warnings      *RelOpWarnings `xml:"Warnings"`

	// Operation-specific child elements that may contain nested RelOps
	Action              *ActionOp              `xml:"Action"`
	Aggregate           *AggregateOp           `xml:"Aggregate"`
	Assert              *AssertOp              `xml:"Assert"`
	Compute             *ComputeOp             `xml:"Compute"`
	ComputeScalar       *ComputeScalarOp       `xml:"ComputeScalar"`
	Delete              *DeleteOp              `xml:"Delete"`
	Filter              *FilterOp              `xml:"Filter"`
	Hash                *HashOp                `xml:"Hash"`
	Insert              *InsertOp              `xml:"Insert"`
	Merge               *MergeOp               `xml:"Merge"`
	NestedLoops         *NestedLoopsOp         `xml:"NestedLoops"`
	Parallelism         *ParallelismOp         `xml:"Parallelism"`
	Remote              *RemoteOp              `xml:"Remote"`
	RemoteQuery         *RemoteQueryOp         `xml:"RemoteQuery"`
	RemoteScan          *RemoteScanOp          `xml:"RemoteScan"`
	Segment             *SegmentOp             `xml:"Segment"`
	Sequence            *SequenceOp            `xml:"Sequence"`
	Sort                *SortOp                `xml:"Sort"`
	Spool               *SpoolOp               `xml:"Spool"`
	StreamAggregate     *StreamAggregateOp     `xml:"StreamAggregate"`
	TableValuedFunction *TableValuedFunctionOp `xml:"TableValuedFunction"`
	Top                 *TopOp                 `xml:"Top"`
	TopSort             *TopSortOp             `xml:"TopSort"`
	Update              *UpdateOp              `xml:"Update"`

	// Leaf operations (no nested RelOps, just details)
	IndexScan *IndexScanOp `xml:"IndexScan"`
	TableScan *TableScanOp `xml:"TableScan"`
}

// Operation types that contain nested RelOps
type ActionOp struct {
	RelOp []RelOp `xml:"RelOp"`
}

type AggregateOp struct {
	GroupBy []ColumnRef `xml:"GroupBy>ColumnReference"`
	RelOp   []RelOp     `xml:"RelOp"`
}

type AssertOp struct {
	Predicate *PredicateOp `xml:"Predicate"`
	RelOp     []RelOp      `xml:"RelOp"`
}

type ComputeOp struct {
	RelOp []RelOp `xml:"RelOp"`
}
type ComputeScalarOp struct {
	RelOp []RelOp `xml:"RelOp"`
}

type DeleteOp struct {
	Object    []PlanObject `xml:"Object"`
	Predicate *PredicateOp `xml:"Predicate"`
	RelOp     []RelOp      `xml:"RelOp"`
}

type FilterOp struct {
	Predicate *PredicateOp `xml:"Predicate"`
	RelOp     []RelOp      `xml:"RelOp"`
}

type HashOp struct {
	HashKeysBuild []ColumnRef  `xml:"HashKeysBuild>ColumnReference"`
	HashKeysProbe []ColumnRef  `xml:"HashKeysProbe>ColumnReference"`
	ProbeResidual *PredicateOp `xml:"ProbeResidual"`
	RelOp         []RelOp      `xml:"RelOp"`
}

type InsertOp struct {
	Object []PlanObject `xml:"Object"`
	RelOp  []RelOp      `xml:"RelOp"`
}

type MergeOp struct {
	InnerSideJoinColumns []ColumnRef  `xml:"InnerSideJoinColumns>ColumnReference"`
	OuterSideJoinColumns []ColumnRef  `xml:"OuterSideJoinColumns>ColumnReference"`
	Residual             *PredicateOp `xml:"Residual"`
	RelOp                []RelOp      `xml:"RelOp"`
}

type NestedLoopsOp struct {
	OuterReferences []ColumnRef  `xml:"OuterReferences>ColumnReference"`
	Predicate       *PredicateOp `xml:"Predicate"`
	RelOp           []RelOp      `xml:"RelOp"`
}

type ParallelismOp struct {
	RelOp []RelOp `xml:"RelOp"`
}

type RemoteOp struct {
	RelOp []RelOp `xml:"RelOp"`
}

type RemoteQueryOp struct {
	RelOp []RelOp `xml:"RelOp"`
}

type RemoteScanOp struct {
	RemoteObject string `xml:"RemoteObject,attr"`
}

type SegmentOp struct {
	GroupBy []ColumnRef `xml:"GroupBy>ColumnReference"`
	RelOp   []RelOp     `xml:"RelOp"`
}

type SequenceOp struct {
	RelOp []RelOp `xml:"RelOp"`
}

type SortOp struct {
	Distinct string  `xml:"Distinct,attr"`
	OrderBy  OrderBy `xml:"OrderBy"`
	RelOp    []RelOp `xml:"RelOp"`
}

type SpoolOp struct {
	RelOp []RelOp `xml:"RelOp"`
}

type StreamAggregateOp struct {
	GroupBy []ColumnRef `xml:"GroupBy>ColumnReference"`
	RelOp   []RelOp     `xml:"RelOp"`
}

type TableValuedFunctionOp struct {
	Object    PlanObject   `xml:"Object"`
	Predicate *PredicateOp `xml:"Predicate"`
	RelOp     []RelOp      `xml:"RelOp"`
}

type TopOp struct {
	IsPercent     string       `xml:"IsPercent,attr"`
	WithTies      string       `xml:"WithTies,attr"`
	TopExpression *PredicateOp `xml:"TopExpression"`
	RelOp         []RelOp      `xml:"RelOp"`
}

type TopSortOp struct {
	Distinct string  `xml:"Distinct,attr"`
	Rows     string  `xml:"Rows,attr"`
	OrderBy  OrderBy `xml:"OrderBy"`
	RelOp    []RelOp `xml:"RelOp"`
}

type UpdateOp struct {
	Object    []PlanObject `xml:"Object"`
	Predicate *PredicateOp `xml:"Predicate"`
	RelOp     []RelOp      `xml:"RelOp"`
}

// Leaf operations (no nested RelOps)
type IndexScanOp struct {
	Lookup         string          `xml:"Lookup,attr"`
	Ordered        string          `xml:"Ordered,attr"`
	ScanDirection  string          `xml:"ScanDirection,attr"`
	Object         PlanObject      `xml:"Object"`
	SeekPredicates *SeekPredicates `xml:"SeekPredicates"`
	Predicate      *PredicateOp    `xml:"Predicate"`
}

type TableScanOp struct {
	Ordered   string       `xml:"Ordered,attr"`
	Object    PlanObject   `xml:"Object"`
	Predicate *PredicateOp `xml:"Predicate"`
}

// Details structures
type PlanObject struct {
	Database  string `xml:"Database,attr"`
	Schema    string `xml:"Schema,attr"`
	Table     string `xml:"Table,attr"`
	Index     string `xml:"Index,attr"`
	IndexKind string `xml:"IndexKind,attr"`
	Storage   string `xml:"Storage,attr"`
}

type PredicateOp struct {
	ScalarOperator ScalarOperator `xml:"ScalarOperator"`
}

type ScalarOperator struct {
	ScalarString string `xml:"ScalarString,attr"`
}

type SeekPredicates struct {
	SeekPredicateNew []SeekPredicateNew `xml:"SeekPredicateNew"`
	SeekPredicate    []SeekKeys         `xml:"SeekPredicate"`
}

type SeekPredicateNew struct {
	SeekKeys []SeekKeys `xml:"SeekKeys"`
}

type SeekKeys struct {
	Prefix     *SeekRange `xml:"Prefix"`
	StartRange *SeekRange `xml:"StartRange"`
	EndRange   *SeekRange `xml:"EndRange"`
}

type SeekRange struct {
	ScanType         string           `xml:"ScanType,attr"`
	RangeColumns     []ColumnRef      `xml:"RangeColumns>ColumnReference"`
	RangeExpressions []ScalarOperator `xml:"RangeExpressions>ScalarOperator"`
}

type OrderBy struct {
	Columns []OrderByColumn `xml:"OrderByColumn"`
}

type OrderByColumn struct {
	Ascending       string    `xml:"Ascending,attr"`
	ColumnReference ColumnRef `xml:"ColumnReference"`
}

type ColumnRef struct {
	Database string `xml:"Database,attr"`
	Schema   string `xml:"Schema,attr"`
	Table    string `xml:"Table,attr"`
	Alias    string `xml:"Alias,attr"`
	Column   string `xml:"Column,attr"`
}

type RelOpWarnings struct {
	NoJoinPredicate         string         `xml:"NoJoinPredicate,attr"`
	ColumnsWithNoStatistics []ColumnRef    `xml:"ColumnsWithNoStatistics>ColumnReference"`
	SpillToTempDb           []SpillWarning `xml:"SpillToTempDb"`
	SortSpillDetails        []SpillWarning `xml:"SortSpillDetails"`
	HashSpillDetails        []SpillWarning `xml:"HashSpillDetails"`
	UnmatchedIndexes        []PlanObject   `xml:"UnmatchedIndexes>Parameterization>Object"`
}

type SpillWarning struct {
	SpillLevel string `xml:"SpillLevel,attr"`
}

type DefinedValue struct {
	Column string `xml:"ColumnReference>Column,attr"`
}

// GetAllChildren returns all child RelOps from all possible operation types
func (r *RelOp) GetAllChildren() []RelOp {
	var children []RelOp

	if r.Action != nil {
		children = append(children, r.Action.RelOp...)
	}
	if r.Aggregate != nil {
		children = append(children, r.Aggregate.RelOp...)
	}
	if r.Assert != nil {
		children = append(children, r.Assert.RelOp...)
	}
	if r.Compute != nil {
		children = append(children, r.Compute.RelOp...)
	}
	if r.ComputeScalar != nil {
		children = append(children, r.ComputeScalar.RelOp...)
	}
	if r.Delete != nil {
		children = append(children, r.Delete.RelOp...)
	}
	if r.Filter != nil {
		children = append(children, r.Filter.RelOp...)
	}
	if r.Hash != nil {
		children = append(children, r.Hash.RelOp...)
	}
	if r.Insert != nil {
		children = append(children, r.Insert.RelOp...)
	}
	if r.Merge != nil {
		children = append(children, r.Merge.RelOp...)
	}
	if r.NestedLoops != nil {
		children = append(children, r.NestedLoops.RelOp...)
	}
	if r.Parallelism != nil {
		children = append(children, r.Parallelism.RelOp...)
	}
	if r.Remote != nil {
		children = append(children, r.Remote.RelOp...)
	}
	if r.RemoteQuery != nil {
		children = append(children, r.RemoteQuery.RelOp...)
	}
	if r.Segment != nil {
		children = append(children, r.Segment.RelOp...)
	}
	if r.Sequence != nil {
		children = append(children, r.Sequence.RelOp...)
	}
	if r.Sort != nil {
		children = append(children, r.Sort.RelOp...)
	}
	if r.Spool != nil {
		children = append(children, r.Spool.RelOp...)
	}
	if r.StreamAggregate != nil {
		children = append(children, r.StreamAggregate.RelOp...)
	}
	if r.TableValuedFunction != nil {
		children = append(children, r.TableValuedFunction.RelOp...)
	}
	if r.Top != nil {
		children = append(children, r.Top.RelOp...)
	}
	if r.TopSort != nil {
		children = append(children, r.TopSort.RelOp...)
	}
	if r.Update != nil {
		children = append(children, r.Update.RelOp...)
	}

	// IndexScan and TableScan are leaf nodes - no children

	return children
}

func ParseExecutionPlan(data string) (*ParsedExecutionPlan, error) {
	var plan ParsedExecutionPlan
	if err := xml.Unmarshal([]byte(data), &plan); err != nil {
		return nil, fmt.Errorf("Error parsing execution plan XML: %w", err)
	}
	plan.Raw = data
	return &plan, nil
}

// CollectAllStatements recursively collects all statements (including those in loops and conditionals)
func CollectAllStatements(statements Statements) []StmtSimple {
	var result []StmtSimple

	// Add simple statements
	result = append(result, statements.StmtSimple...)

	// Recursively process conditional statements
	for _, cond := range statements.StmtCond {
		if cond.Then != nil {
			result = append(result, CollectAllStatements(cond.Then.Statements)...)
		}
		if cond.Else != nil {
			result = append(result, CollectAllStatements(cond.Else.Statements)...)
		}
	}

	return result
}

func PlanToProto(handle string, server common_domain.ServerMeta, plan *ParsedExecutionPlan) (*dbmv1.ParsedExecutionPlan, error) {
	stats := make([]*dbmv1.StatisticsInfo, 0)
	warnings := make([]*dbmv1.PlanWarning, 0)
	nodes := make([]*dbmv1.PlanNode, 0)

	// Process all batches
	for _, batch := range plan.Batches {
		// Collect all statements, including those nested in loops
		allStatements := CollectAllStatements(batch.Statements)

		for _, stmt := range allStatements {
			// Skip statements without query plans (like ASSIGN, WAITFOR, etc.)
			if stmt.QueryPlan == nil {
				continue
			}

			// Collect statistics
			for _, stat := range stmt.QueryPlan.OptimizerStatsUsage.StatisticsInfo {
				stats = append(stats, &dbmv1.StatisticsInfo{
					LastUpdate:        stat.LastUpdate,
					ModificationCount: int64(stat.ModificationCount),
					SamplingPercent:   stat.SamplingPercent,
					Statistics:        stat.Statistics,
					Table:             stat.Table,
				})
			}

			// Collect warnings
			for _, warning := range stmt.QueryPlan.PlanAffectingConvert {
				warnings = append(warnings, &dbmv1.PlanWarning{
					Warning: &dbmv1.PlanWarning_Convert{Convert: &dbmv1.PlanWarning_PlanAffectingConvert{
						ConvertIssue: warning.ConvertIssue,
						Expression:   warning.Expression,
					}},
				})
			}

			// Collect Missing Index warnings
			if stmt.QueryPlan.MissingIndexes != nil {
				for _, missingIndexGroup := range stmt.QueryPlan.MissingIndexes.MissingIndexGroups {
					// Build column group information
					var equalityColumns, inequalityColumns, includeColumns []string

					for _, colGroup := range missingIndexGroup.MissingIndex.ColumnGroups {
						for _, col := range colGroup.Columns {
							switch colGroup.Usage {
							case "EQUALITY":
								equalityColumns = append(equalityColumns, col.Name)
							case "INEQUALITY":
								inequalityColumns = append(inequalityColumns, col.Name)
							case "INCLUDE":
								includeColumns = append(includeColumns, col.Name)
							}
						}
					}

					warnings = append(warnings, &dbmv1.PlanWarning{
						Warning: &dbmv1.PlanWarning_MissingIndex{MissingIndex: &dbmv1.PlanWarning_MissingIndexWarning{
							Database:          missingIndexGroup.MissingIndex.Database,
							Schema:            missingIndexGroup.MissingIndex.Schema,
							Table:             missingIndexGroup.MissingIndex.Table,
							Impact:            missingIndexGroup.Impact,
							EqualityColumns:   equalityColumns,
							InequalityColumns: inequalityColumns,
							IncludeColumns:    includeColumns,
						}},
					})
				}
			}
			// Build node tree
			baseNode := dbmv1.PlanNode{
				Name:          stmt.StatementType,
				EstimatedRows: stmt.StatementEstRows,
				SubtreeCost:   stmt.StatementSubTreeCost,
				NodeCost:      stmt.StatementSubTreeCost,
				Header:        &dbmv1.PlanNode_Header{},
				Nodes:         []*dbmv1.PlanNode{relOpToProtoNode(stmt.QueryPlan.RelOp)},
			}
			nodes = append(nodes, &baseNode)

		}
	}
	compileCtx := extractCompileContext(plan)
	return &dbmv1.ParsedExecutionPlan{
		Plan: &dbmv1.ExecutionPlan{
			PlanHandle: handle,
			Server: &dbmv1.ServerMetadata{
				Host: server.Host,
				Type: server.Type,
			},
			XmlPlan: plan.Raw,
		},
		StatsUsage:     stats,
		Warnings:       warnings,
		Nodes:          nodes,
		CompileContext: compileCtx,
	}, nil
}

func extractCompileContext(plan *ParsedExecutionPlan) *dbmv1.CompileContext {
	if plan == nil {
		return nil
	}
	var bestStmt *StmtSimple
	for bi := range plan.Batches {
		stmts := CollectAllStatements(plan.Batches[bi].Statements)
		for si := range stmts {
			s := stmts[si]
			if s.QueryPlan == nil {
				continue
			}
			if bestStmt == nil || s.StatementSubTreeCost > bestStmt.StatementSubTreeCost {
				copyStmt := s
				bestStmt = &copyStmt
			}
		}
	}
	if bestStmt == nil {
		return nil
	}
	qp := bestStmt.QueryPlan
	ctx := &dbmv1.CompileContext{
		QueryPlanHash:       common_domain.NormalizePlanHash(bestStmt.QueryPlanHash),
		OptimizationLevel:   strings.TrimSpace(bestStmt.StatementOptmLevel),
		EarlyAbortReason:    strings.TrimSpace(bestStmt.StatementOptmEarlyAbortReason),
		CompileTimeMs:       qp.CompileTime,
		CompileCpuMs:        qp.CompileCPU,
		CachedPlanSizeKb:    qp.CachedPlanSize,
		DegreeOfParallelism: qp.DegreeOfParallelism,
	}
	if qp.MemoryGrantInfo != nil {
		ctx.SerialRequiredMemoryKb = qp.MemoryGrantInfo.SerialRequiredMemory
		ctx.SerialDesiredMemoryKb = qp.MemoryGrantInfo.SerialDesiredMemory
		ctx.GrantedMemoryKb = qp.MemoryGrantInfo.GrantedMemory
		ctx.MaxUsedMemoryKb = qp.MemoryGrantInfo.MaxUsedMemory
	}
	if so := bestStmt.StatementSetOptions; so != nil {
		opts := make(map[string]bool, 7)
		addOpt := func(name, raw string) {
			if strings.TrimSpace(raw) != "" {
				opts[name] = parseBoolAttr(raw)
			}
		}
		addOpt("ANSI_NULLS", so.AnsiNulls)
		addOpt("ANSI_PADDING", so.AnsiPadding)
		addOpt("ANSI_WARNINGS", so.AnsiWarnings)
		addOpt("ARITHABORT", so.ArithAbort)
		addOpt("CONCAT_NULL_YIELDS_NULL", so.ConcatNullYieldsNull)
		addOpt("NUMERIC_ROUNDABORT", so.NumericRoundAbort)
		addOpt("QUOTED_IDENTIFIER", so.QuotedIdentifier)
		if len(opts) > 0 {
			ctx.SetOptions = opts
		}
	}
	if len(qp.ParameterList) > 0 {
		params := make([]*dbmv1.CompileContext_CompiledParameter, 0, len(qp.ParameterList))
		for _, p := range qp.ParameterList {
			name := strings.TrimSpace(p.Column)
			if name == "" {
				continue
			}
			params = append(params, &dbmv1.CompileContext_CompiledParameter{
				Name:          name,
				CompiledValue: strings.TrimSpace(p.ParameterCompiledValue),
				DataType:      strings.TrimSpace(p.ParameterDataType),
			})
		}
		if len(params) > 0 {
			ctx.Parameters = params
		}
	}
	if ctx.QueryPlanHash == "" && ctx.OptimizationLevel == "" && ctx.EarlyAbortReason == "" &&
		ctx.CompileTimeMs == 0 && ctx.CachedPlanSizeKb == 0 && ctx.DegreeOfParallelism == 0 &&
		ctx.SerialDesiredMemoryKb == 0 && ctx.GrantedMemoryKb == 0 &&
		len(ctx.SetOptions) == 0 && len(ctx.Parameters) == 0 {
		return nil
	}
	return ctx
}
func cleanSQLIdent(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '[' && s[len(s)-1] == ']' {
		return s[1 : len(s)-1]
	}
	return s
}

func parseBoolAttr(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return s == "1" || s == "true"
}

func formatColumnRef(c ColumnRef) string {
	col := cleanSQLIdent(c.Column)
	if col == "" {
		return ""
	}
	tbl := cleanSQLIdent(c.Alias)
	if tbl == "" {
		tbl = cleanSQLIdent(c.Table)
	}
	if tbl != "" {
		return tbl + "." + col
	}
	return col
}

func formatColumnRefs(refs []ColumnRef) []string {
	if len(refs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(refs))
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		f := formatColumnRef(r)
		if f == "" {
			continue
		}
		if _, dup := seen[f]; dup {
			continue
		}
		seen[f] = struct{}{}
		out = append(out, f)
	}
	return out
}

func scanTypeToSymbol(scanType string) string {
	switch strings.ToUpper(strings.TrimSpace(scanType)) {
	case "EQ":
		return "="
	case "GE":
		return ">="
	case "GT":
		return ">"
	case "LE":
		return "<="
	case "LT":
		return "<"
	case "NE":
		return "<>"
	default:
		if scanType == "" {
			return "="
		}
		return scanType
	}
}

func formatSeekRange(sr *SeekRange) []string {
	if sr == nil {
		return nil
	}
	op := scanTypeToSymbol(sr.ScanType)
	n := len(sr.RangeColumns)
	if len(sr.RangeExpressions) > n {
		n = len(sr.RangeExpressions)
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		var col, expr string
		if i < len(sr.RangeColumns) {
			col = formatColumnRef(sr.RangeColumns[i])
		}
		if i < len(sr.RangeExpressions) {
			expr = strings.TrimSpace(sr.RangeExpressions[i].ScalarString)
		}
		switch {
		case col != "" && expr != "":
			out = append(out, fmt.Sprintf("%s %s %s", col, op, expr))
		case expr != "":
			out = append(out, expr)
		case col != "":
			out = append(out, col)
		}
	}
	return out
}

func formatSeekPredicates(sp *SeekPredicates) []string {
	if sp == nil {
		return nil
	}
	var keys []SeekKeys
	for _, spn := range sp.SeekPredicateNew {
		keys = append(keys, spn.SeekKeys...)
	}
	keys = append(keys, sp.SeekPredicate...)
	var out []string
	for _, sk := range keys {
		var parts []string
		parts = append(parts, formatSeekRange(sk.Prefix)...)
		parts = append(parts, formatSeekRange(sk.StartRange)...)
		parts = append(parts, formatSeekRange(sk.EndRange)...)
		if len(parts) > 0 {
			out = append(out, strings.Join(parts, " AND "))
		}
	}
	return out
}

func formatOrderBy(ob OrderBy) []string {
	if len(ob.Columns) == 0 {
		return nil
	}
	out := make([]string, 0, len(ob.Columns))
	for _, c := range ob.Columns {
		col := formatColumnRef(c.ColumnReference)
		if col == "" {
			continue
		}
		dir := "ASC"
		if strings.TrimSpace(c.Ascending) == "0" || strings.EqualFold(strings.TrimSpace(c.Ascending), "false") {
			dir = "DESC"
		}
		out = append(out, col+" "+dir)
	}
	return out
}

func applyPlanObject(d *dbmv1.PlanNode_Details, obj PlanObject) {
	if obj.Database != "" && d.Database == "" {
		d.Database = cleanSQLIdent(obj.Database)
	}
	if obj.Schema != "" && d.Schema == "" {
		d.Schema = cleanSQLIdent(obj.Schema)
	}
	if obj.Table != "" && d.Table == "" {
		d.Table = cleanSQLIdent(obj.Table)
	}
	if obj.Index != "" && d.Index == "" {
		d.Index = cleanSQLIdent(obj.Index)
	}
	if obj.IndexKind != "" && d.IndexKind == "" {
		d.IndexKind = strings.TrimSpace(obj.IndexKind)
	}
}

func buildPlanNodeDetails(n RelOp) *dbmv1.PlanNode_Details {
	d := &dbmv1.PlanNode_Details{
		NodeId:           n.NodeId,
		EstimateRowsRead: n.EstimateRowsRead,
		AvgRowSize:       n.AvgRowSize,
		OutputColumns:    formatColumnRefs(n.OutputList),
	}
	if tc := strings.TrimSpace(n.TableCardinality); tc != "" {
		if parsed, err := strconv.ParseFloat(tc, 64); err == nil && parsed > 0 {
			d.TableCardinality = parsed
		}
	}

	if n.IndexScan != nil {
		applyPlanObject(d, n.IndexScan.Object)
		d.IsLookup = parseBoolAttr(n.IndexScan.Lookup)
		d.Ordered = parseBoolAttr(n.IndexScan.Ordered)
		d.ScanDirection = strings.TrimSpace(n.IndexScan.ScanDirection)
		d.SeekPredicates = formatSeekPredicates(n.IndexScan.SeekPredicates)
		if n.IndexScan.Predicate != nil {
			d.Predicate = strings.TrimSpace(n.IndexScan.Predicate.ScalarOperator.ScalarString)
		}
	}
	if n.TableScan != nil {
		applyPlanObject(d, n.TableScan.Object)
		d.Ordered = parseBoolAttr(n.TableScan.Ordered)
		if n.TableScan.Predicate != nil {
			d.Predicate = strings.TrimSpace(n.TableScan.Predicate.ScalarOperator.ScalarString)
		}
	}
	if n.Update != nil {
		for _, obj := range n.Update.Object {
			applyPlanObject(d, obj)
		}
		if n.Update.Predicate != nil && d.Predicate == "" {
			d.Predicate = strings.TrimSpace(n.Update.Predicate.ScalarOperator.ScalarString)
		}
	}
	if n.Insert != nil {
		for _, obj := range n.Insert.Object {
			applyPlanObject(d, obj)
		}
	}
	if n.Delete != nil {
		for _, obj := range n.Delete.Object {
			applyPlanObject(d, obj)
		}
		if n.Delete.Predicate != nil && d.Predicate == "" {
			d.Predicate = strings.TrimSpace(n.Delete.Predicate.ScalarOperator.ScalarString)
		}
	}
	if n.TableValuedFunction != nil {
		applyPlanObject(d, n.TableValuedFunction.Object)
		if n.TableValuedFunction.Predicate != nil && d.Predicate == "" {
			d.Predicate = strings.TrimSpace(n.TableValuedFunction.Predicate.ScalarOperator.ScalarString)
		}
	}
	if n.Filter != nil && n.Filter.Predicate != nil {
		d.Predicate = strings.TrimSpace(n.Filter.Predicate.ScalarOperator.ScalarString)
	}
	if n.Assert != nil && n.Assert.Predicate != nil && d.Predicate == "" {
		d.Predicate = strings.TrimSpace(n.Assert.Predicate.ScalarOperator.ScalarString)
	}
	if n.Sort != nil {
		d.DistinctSort = parseBoolAttr(n.Sort.Distinct)
		d.OrderBy = formatOrderBy(n.Sort.OrderBy)
	}
	if n.TopSort != nil {
		d.DistinctSort = parseBoolAttr(n.TopSort.Distinct)
		d.OrderBy = formatOrderBy(n.TopSort.OrderBy)
		if rows := strings.TrimSpace(n.TopSort.Rows); rows != "" {
			d.TopExpression = "TOP (" + rows + ")"
		}
	}
	if n.Top != nil && n.Top.TopExpression != nil {
		expr := strings.TrimSpace(n.Top.TopExpression.ScalarOperator.ScalarString)
		if expr != "" {
			suffix := ""
			if parseBoolAttr(n.Top.IsPercent) {
				suffix += " PERCENT"
			}
			if parseBoolAttr(n.Top.WithTies) {
				suffix += " WITH TIES"
			}
			d.TopExpression = "TOP " + expr + suffix
		}
	}
	if n.StreamAggregate != nil {
		d.GroupBy = formatColumnRefs(n.StreamAggregate.GroupBy)
	}
	if n.Aggregate != nil && len(d.GroupBy) == 0 {
		d.GroupBy = formatColumnRefs(n.Aggregate.GroupBy)
	}
	if n.Segment != nil && len(d.GroupBy) == 0 {
		d.GroupBy = formatColumnRefs(n.Segment.GroupBy)
	}
	if n.Hash != nil {
		var hk []string
		if build := formatColumnRefs(n.Hash.HashKeysBuild); len(build) > 0 {
			hk = append(hk, build...)
		}
		if probe := formatColumnRefs(n.Hash.HashKeysProbe); len(probe) > 0 {
			hk = append(hk, probe...)
		}
		d.HashKeys = hk
		if n.Hash.ProbeResidual != nil && d.Predicate == "" {
			d.Predicate = strings.TrimSpace(n.Hash.ProbeResidual.ScalarOperator.ScalarString)
		}
	}
	if n.NestedLoops != nil {
		d.OuterReferences = formatColumnRefs(n.NestedLoops.OuterReferences)
		if n.NestedLoops.Predicate != nil && d.Predicate == "" {
			d.Predicate = strings.TrimSpace(n.NestedLoops.Predicate.ScalarOperator.ScalarString)
		}
	}
	if n.Merge != nil {
		var keys []string
		keys = append(keys, formatColumnRefs(n.Merge.OuterSideJoinColumns)...)
		keys = append(keys, formatColumnRefs(n.Merge.InnerSideJoinColumns)...)
		d.HashKeys = keys
		if n.Merge.Residual != nil && d.Predicate == "" {
			d.Predicate = strings.TrimSpace(n.Merge.Residual.ScalarOperator.ScalarString)
		}
	}
	if n.RemoteScan != nil {
		d.RemoteObject = strings.TrimSpace(n.RemoteScan.RemoteObject)
	}
	if n.Warnings != nil {
		if parseBoolAttr(n.Warnings.NoJoinPredicate) {
			d.Warnings = append(d.Warnings, "No Join Predicate")
		}
		if cols := formatColumnRefs(n.Warnings.ColumnsWithNoStatistics); len(cols) > 0 {
			d.Warnings = append(d.Warnings, "Columns With No Statistics: "+strings.Join(cols, ", "))
		}
		if len(n.Warnings.SpillToTempDb) > 0 || len(n.Warnings.SortSpillDetails) > 0 || len(n.Warnings.HashSpillDetails) > 0 {
			d.Warnings = append(d.Warnings, "Spill to TempDB")
		}
		if len(n.Warnings.UnmatchedIndexes) > 0 {
			d.Warnings = append(d.Warnings, "Unmatched Indexes")
		}
	}

	return d
}

func relOpToProtoNode(n RelOp) *dbmv1.PlanNode {
	baseNode := &dbmv1.PlanNode{
		Name:          n.PhysicalOp,
		EstimatedRows: n.EstimateRows,
		SubtreeCost:   n.EstimatedCost,
		NodeCost:      n.EstimatedCost,
		Header: &dbmv1.PlanNode_Header{
			PhysicalOp:    n.PhysicalOp,
			LogicalOp:     n.LogicalOp,
			EstimateCpu:   n.EstimateCPU,
			EstimateIo:    n.EstimateIO,
			EstimateRows:  n.EstimateRows,
			EstimatedCost: n.EstimatedCost,
			Parallel:      n.Parallel,
		},
		Details: buildPlanNodeDetails(n),
		Nodes:   make([]*dbmv1.PlanNode, 0),
	}

	for _, c := range n.GetAllChildren() {
		baseNode.Nodes = append(baseNode.Nodes, relOpToProtoNode(c))
	}

	return baseNode
}
