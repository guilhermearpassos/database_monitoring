package plugin

import (
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/deadlock"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
)

type ExecutionPlan struct {
	PlanHandle string `json:"plan_handle"`
	XmlPlan    string `json:"xml_plan"`
}

type CompiledParameterDTO struct {
	Name          string `json:"name"`
	CompiledValue string `json:"compiled_value"`
	DataType      string `json:"data_type"`
}

type CompileContextDTO struct {
	QueryPlanHash          string                 `json:"query_plan_hash,omitempty"`
	OptimizationLevel      string                 `json:"optimization_level,omitempty"`
	EarlyAbortReason       string                 `json:"early_abort_reason,omitempty"`
	CompileTimeMs          int64                  `json:"compile_time_ms,omitempty"`
	CompileCpuMs           int64                  `json:"compile_cpu_ms,omitempty"`
	CachedPlanSizeKb       int64                  `json:"cached_plan_size_kb,omitempty"`
	DegreeOfParallelism    int32                  `json:"degree_of_parallelism,omitempty"`
	SerialDesiredMemoryKb  int64                  `json:"serial_desired_memory_kb,omitempty"`
	SerialRequiredMemoryKb int64                  `json:"serial_required_memory_kb,omitempty"`
	GrantedMemoryKb        int64                  `json:"granted_memory_kb,omitempty"`
	MaxUsedMemoryKb        int64                  `json:"max_used_memory_kb,omitempty"`
	SetOptions             map[string]bool        `json:"set_options,omitempty"`
	Parameters             []CompiledParameterDTO `json:"parameters,omitempty"`
}

type ParsedExecutionPlan struct {
	Plan           ExecutionPlan      `json:"plan"`
	StatsUsage     []StatisticsInfo   `json:"stats_usage"`
	Warnings       []PlanWarning      `json:"warnings"`
	Nodes          []PlanNode         `json:"nodes"`
	CompileContext *CompileContextDTO `json:"compile_context,omitempty"`
}

type PlanNode struct {
	Name          string           `json:"name"`
	EstimatedRows float64          `json:"estimated_rows"`
	SubtreeCost   float64          `json:"subtree_cost"`
	NodeCost      float64          `json:"node_cost"`
	Header        PlanNodeHeader   `json:"header"`
	Details       *PlanNodeDetails `json:"details,omitempty"`
	Nodes         []PlanNode       `json:"nodes"`
	Level         int              `json:"level"`
}

type PlanNodeHeader struct {
	PhysicalOp    string  `json:"physical_op"`
	LogicalOp     string  `json:"logical_op"`
	EstimateCpu   float64 `json:"estimate_cpu"`
	EstimateIO    float64 `json:"estimate_io"`
	EstimateRows  float64 `json:"estimate_rows"`
	EstimatedCost float64 `json:"estimated_cost"`
	Parallel      string  `json:"parallel"`
}

type PlanNodeDetails struct {
	NodeID           string   `json:"node_id,omitempty"`
	Database         string   `json:"database,omitempty"`
	Schema           string   `json:"schema,omitempty"`
	Table            string   `json:"table,omitempty"`
	Index            string   `json:"index,omitempty"`
	IndexKind        string   `json:"index_kind,omitempty"`
	IsLookup         bool     `json:"is_lookup,omitempty"`
	Ordered          bool     `json:"ordered,omitempty"`
	ScanDirection    string   `json:"scan_direction,omitempty"`
	SeekPredicates   []string `json:"seek_predicates,omitempty"`
	Predicate        string   `json:"predicate,omitempty"`
	OrderBy          []string `json:"order_by,omitempty"`
	DistinctSort     bool     `json:"distinct_sort,omitempty"`
	GroupBy          []string `json:"group_by,omitempty"`
	HashKeys         []string `json:"hash_keys,omitempty"`
	OuterReferences  []string `json:"outer_references,omitempty"`
	TopExpression    string   `json:"top_expression,omitempty"`
	OutputColumns    []string `json:"output_columns,omitempty"`
	EstimateRowsRead float64  `json:"estimate_rows_read,omitempty"`
	TableCardinality float64  `json:"table_cardinality,omitempty"`
	AvgRowSize       int32    `json:"avg_row_size,omitempty"`
	Warnings         []string `json:"warnings,omitempty"`
	RemoteObject     string   `json:"remote_object,omitempty"`
}

type StatisticsInfo struct {
	LastUpdate        string  `json:"last_update"`
	ModificationCount int64   `json:"modification_count"`
	SamplingPercent   float64 `json:"sampling_percent"`
	Statistics        string  `json:"statistics"`
	Table             string  `json:"table"`
}

type PlanWarning struct {
	Convert      *PlanAffectingConvert `json:"convert"`
	MissingIndex *MissingIndex         `json:"missing_index"`
}

type MissingIndex struct {
	Database          string   `json:"database"`
	Schema            string   `json:"schema"`
	Table             string   `json:"table"`
	Impact            float64  `json:"impact"`
	EqualityColumns   []string `json:"equality_columns"`
	InequalityColumns []string `json:"inequality_columns"`
	IncludeColumns    []string `json:"include_columns"`
}

type PlanAffectingConvert struct {
	ConvertIssue string `json:"convert_issue"`
	Expression   string `json:"expression"`
}

func protoParsedPlanToDomain(p *dbmv1.ParsedExecutionPlan) ParsedExecutionPlan {
	if p == nil {
		return ParsedExecutionPlan{}
	}
	stats := make([]StatisticsInfo, 0, len(p.StatsUsage))
	warns := make([]PlanWarning, 0, len(p.Warnings))
	nodes := make([]PlanNode, 0, len(p.Nodes))
	for _, info := range p.StatsUsage {
		if info == nil {
			continue
		}
		stats = append(stats, StatisticsInfo{
			LastUpdate:        info.LastUpdate,
			ModificationCount: info.ModificationCount,
			SamplingPercent:   info.SamplingPercent,
			Statistics:        info.Statistics,
			Table:             info.Table,
		})
	}
	for _, warn := range p.Warnings {
		if warn == nil {
			continue
		}
		switch warn.Warning.(type) {
		case *dbmv1.PlanWarning_Convert:
			warns = append(warns, PlanWarning{
				Convert: &PlanAffectingConvert{
					ConvertIssue: warn.GetConvert().GetConvertIssue(),
					Expression:   warn.GetConvert().GetExpression(),
				},
			})
		case *dbmv1.PlanWarning_MissingIndex:
			warns = append(warns, PlanWarning{
				MissingIndex: &MissingIndex{
					Database:          warn.GetMissingIndex().GetDatabase(),
					Schema:            warn.GetMissingIndex().GetSchema(),
					Table:             warn.GetMissingIndex().GetTable(),
					Impact:            warn.GetMissingIndex().GetImpact(),
					EqualityColumns:   warn.GetMissingIndex().GetEqualityColumns(),
					InequalityColumns: warn.GetMissingIndex().GetInequalityColumns(),
					IncludeColumns:    warn.GetMissingIndex().GetIncludeColumns(),
				},
			})
		}
	}
	for _, node := range p.Nodes {
		if node == nil {
			continue
		}
		nodes = append(nodes, planNodeFromProto(node, 0))
	}
	var execPlan ExecutionPlan
	if p.Plan != nil {
		execPlan = ExecutionPlan{
			PlanHandle: p.Plan.PlanHandle,
			XmlPlan:    p.Plan.XmlPlan,
		}
	}
	var compileCtx *CompileContextDTO
	if cc := p.GetCompileContext(); cc != nil {
		params := make([]CompiledParameterDTO, 0, len(cc.GetParameters()))
		for _, param := range cc.GetParameters() {
			if param == nil {
				continue
			}
			params = append(params, CompiledParameterDTO{
				Name:          param.GetName(),
				CompiledValue: param.GetCompiledValue(),
				DataType:      param.GetDataType(),
			})
		}
		compileCtx = &CompileContextDTO{
			QueryPlanHash:          cc.GetQueryPlanHash(),
			OptimizationLevel:      cc.GetOptimizationLevel(),
			EarlyAbortReason:       cc.GetEarlyAbortReason(),
			CompileTimeMs:          cc.GetCompileTimeMs(),
			CompileCpuMs:           cc.GetCompileCpuMs(),
			CachedPlanSizeKb:       cc.GetCachedPlanSizeKb(),
			DegreeOfParallelism:    cc.GetDegreeOfParallelism(),
			SerialDesiredMemoryKb:  cc.GetSerialDesiredMemoryKb(),
			SerialRequiredMemoryKb: cc.GetSerialRequiredMemoryKb(),
			GrantedMemoryKb:        cc.GetGrantedMemoryKb(),
			MaxUsedMemoryKb:        cc.GetMaxUsedMemoryKb(),
			SetOptions:             cc.GetSetOptions(),
			Parameters:             params,
		}
	}
	return ParsedExecutionPlan{
		Plan:           execPlan,
		StatsUsage:     stats,
		Warnings:       warns,
		Nodes:          nodes,
		CompileContext: compileCtx,
	}
}

func planNodeFromProto(node *dbmv1.PlanNode, level int) PlanNode {
	if node == nil {
		return PlanNode{Level: level}
	}
	childNodes := make([]PlanNode, 0, len(node.Nodes))
	for _, child := range node.Nodes {
		if child == nil {
			continue
		}
		childNodes = append(childNodes, planNodeFromProto(child, level+1))
	}
	var header PlanNodeHeader
	if node.Header != nil {
		header = PlanNodeHeader{
			PhysicalOp:    node.Header.PhysicalOp,
			LogicalOp:     node.Header.LogicalOp,
			EstimateCpu:   node.Header.EstimateCpu,
			EstimateIO:    node.Header.EstimateIo,
			EstimateRows:  node.Header.EstimateRows,
			EstimatedCost: node.Header.EstimatedCost,
			Parallel:      node.Header.Parallel,
		}
	}
	var details *PlanNodeDetails
	if node.Details != nil {
		details = &PlanNodeDetails{
			NodeID:           node.Details.GetNodeId(),
			Database:         node.Details.GetDatabase(),
			Schema:           node.Details.GetSchema(),
			Table:            node.Details.GetTable(),
			Index:            node.Details.GetIndex(),
			IndexKind:        node.Details.GetIndexKind(),
			IsLookup:         node.Details.GetIsLookup(),
			Ordered:          node.Details.GetOrdered(),
			ScanDirection:    node.Details.GetScanDirection(),
			SeekPredicates:   node.Details.GetSeekPredicates(),
			Predicate:        node.Details.GetPredicate(),
			OrderBy:          node.Details.GetOrderBy(),
			DistinctSort:     node.Details.GetDistinctSort(),
			GroupBy:          node.Details.GetGroupBy(),
			HashKeys:         node.Details.GetHashKeys(),
			OuterReferences:  node.Details.GetOuterReferences(),
			TopExpression:    node.Details.GetTopExpression(),
			OutputColumns:    node.Details.GetOutputColumns(),
			EstimateRowsRead: node.Details.GetEstimateRowsRead(),
			TableCardinality: node.Details.GetTableCardinality(),
			AvgRowSize:       node.Details.GetAvgRowSize(),
			Warnings:         node.Details.GetWarnings(),
			RemoteObject:     node.Details.GetRemoteObject(),
		}
	}
	return PlanNode{
		Name:          node.Name,
		EstimatedRows: node.EstimatedRows,
		SubtreeCost:   node.SubtreeCost,
		NodeCost:      node.NodeCost,
		Header:        header,
		Details:       details,
		Nodes:         childNodes,
		Level:         level,
	}
}

type QuerySample struct {
	SID                     int       `json:"sid"`
	Query                   string    `json:"query"`
	ExecutionTime           string    `json:"execution_time"`
	User                    string    `json:"user"`
	IsBlocker               bool      `json:"is_blocker"`
	IsWaiter                bool      `json:"is_waiter"`
	BlockingTime            string    `json:"blocking_time"`
	BlockDetails            string    `json:"block_details"`
	WaitEvent               string    `json:"wait_event"`
	Database                string    `json:"database"`
	SampleID                string    `json:"sample_id"`
	SnapID                  string    `json:"snap_id"`
	SQLHandle               string    `json:"sql_handle"`
	PlanHandle              string    `json:"plan_handle"`
	Status                  string    `json:"status"`
	QueryHash               string    `json:"query_hash"`
	SessionLoginTime        time.Time `json:"session_login_time"`
	SessionHost             string    `json:"session_host"`
	SessionStatus           string    `json:"session_status"`
	SessionProgramName      string    `json:"session_program_name"`
	SessionLastRequestStart time.Time `json:"session_last_request_start"`
	SessionLastRequestEnd   time.Time `json:"session_last_request_end"`
	SessionClientIp         string    `json:"session_client_ip"`
	TraceID                 string    `json:"trace_id"`
}

type BlockingNode struct {
	QuerySample QuerySample    `json:"query_sample"`
	ChildNodes  []BlockingNode `json:"child_nodes"`
	Level       int            `json:"level"`
}

type BlockChain struct {
	Roots []BlockingNode `json:"roots"`
}

type PlanAnalysisItem struct {
	PlanHandle       string                 `json:"plan_handle"`
	QueryHash        string                 `json:"query_hash"`
	SQLHandle        string                 `json:"sql_handle"`
	Text             string                 `json:"text"`
	Database         string                 `json:"database"`
	SnapID           string                 `json:"snap_id"`
	SampleID         string                 `json:"sample_id"`
	LastSnapTime     time.Time              `json:"last_snap_time"`
	TraceID          string                 `json:"trace_id"`
	IssueCount       int32                  `json:"issue_count"`
	Occurrences      int32                  `json:"occurrences"`
	RelatedLockCount int32                  `json:"related_lock_count"`
	IssueTags        []string               `json:"issue_tags"`
	Converts         []PlanAffectingConvert `json:"converts"`
	MissingIndexes   []MissingIndex         `json:"missing_indexes"`
	MaxImpact        float64                `json:"max_impact"`
}

type PlanAnalysisResponse struct {
	Plans              []PlanAnalysisItem `json:"plans"`
	AvailableDatabases []string           `json:"available_databases"`
}

type SnapshotSummaryDTO struct {
	ID                     string           `json:"id"`
	Timestamp              time.Time        `json:"timestamp"`
	Connections            int32            `json:"connections"`
	Waiters                int32            `json:"waiters"`
	Blockers               int32            `json:"blockers"`
	WaitDurationMs         float64          `json:"wait_duration_ms"`
	AvgDuration            float64          `json:"avg_duration"`
	MaxDuration            float64          `json:"max_duration"`
	ConnectionsByWaitEvent map[string]int64 `json:"connections_by_wait_event"`
	TimeMsByWaitEvent      map[string]int64 `json:"time_ms_by_wait_event"`
}

type SnapshotSampleDTO struct {
	SampleID        string   `json:"sample_id"`
	SnapID          string   `json:"snap_id"`
	SessionID       string   `json:"session_id"`
	Status          string   `json:"status"`
	Text            string   `json:"text"`
	User            string   `json:"user"`
	ElapsedMs       int64    `json:"elapsed_ms"`
	WaitEvent       string   `json:"wait_event"`
	WaitTimeMs      int64    `json:"wait_time_ms"`
	WaitResource    string   `json:"wait_resource"`
	Database        string   `json:"database"`
	IsBlocked       bool     `json:"is_blocked"`
	IsBlocker       bool     `json:"is_blocker"`
	BlockedBy       string   `json:"blocked_by"`
	BlockedSessions []string `json:"blocked_sessions"`
	TraceID         string   `json:"trace_id"`
	QueryHash       string   `json:"query_hash"`
	PlanHandle      string   `json:"plan_handle"`
	ProgramName     string   `json:"program_name"`
	HostName        string   `json:"host_name"`
	ClientIP        string   `json:"client_ip"`
	SessionStatus   string   `json:"session_status"`
}

type QueryMetricItemDTO struct {
	QueryHash           string    `json:"query_hash"`
	Text                string    `json:"text"`
	Database            string    `json:"database"`
	LastExecutionTime   time.Time `json:"last_execution_time"`
	LastElapsedMs       float64   `json:"last_elapsed_ms"`
	ExecutionCount      int64     `json:"execution_count"`
	TotalElapsedMs      float64   `json:"total_elapsed_ms"`
	AvgElapsedMs        float64   `json:"avg_elapsed_ms"`
	TotalWorkerMs       float64   `json:"total_worker_ms"`
	AvgWorkerMs         float64   `json:"avg_worker_ms"`
	TotalClrMs          float64   `json:"total_clr_ms"`
	TotalLogicalReads   int64     `json:"total_logical_reads"`
	AvgLogicalReads     float64   `json:"avg_logical_reads"`
	TotalPhysicalReads  int64     `json:"total_physical_reads"`
	AvgPhysicalReads    float64   `json:"avg_physical_reads"`
	TotalLogicalWrites  int64     `json:"total_logical_writes"`
	AvgLogicalWrites    float64   `json:"avg_logical_writes"`
	TotalRows           int64     `json:"total_rows"`
	AvgRows             float64   `json:"avg_rows"`
	TotalSpills         int64     `json:"total_spills"`
	AvgSpills           float64   `json:"avg_spills"`
	TotalGrantKb        int64     `json:"total_grant_kb"`
	AvgGrantKb          float64   `json:"avg_grant_kb"`
	AvgUsedGrantKb      float64   `json:"avg_used_grant_kb"`
	AvgIdealGrantKb     float64   `json:"avg_ideal_grant_kb"`
	MemoryGrantWastePct float64   `json:"memory_grant_waste_pct"`
	AvgDop              float64   `json:"avg_dop"`
	CpuSharePct         float64   `json:"cpu_share_pct"`
	ElapsedSharePct     float64   `json:"elapsed_share_pct"`
	ReadsSharePct       float64   `json:"reads_share_pct"`
	IssueFlags          []string  `json:"issue_flags"`
}

type QueryMetricsResponse struct {
	Metrics            []QueryMetricItemDTO `json:"metrics"`
	AvailableDatabases []string             `json:"available_databases"`
}

type QueryMetricsSeriesPointDTO struct {
	Timestamp         time.Time `json:"timestamp"`
	QueryPlanHash     string    `json:"query_plan_hash,omitempty"`
	PlanHandle        string    `json:"plan_handle,omitempty"`
	ExecutionCount    int64     `json:"execution_count"`
	TotalElapsedMs    float64   `json:"total_elapsed_ms"`
	AvgElapsedMs      float64   `json:"avg_elapsed_ms"`
	TotalWorkerMs     float64   `json:"total_worker_ms"`
	AvgWorkerMs       float64   `json:"avg_worker_ms"`
	TotalLogicalReads int64     `json:"total_logical_reads"`
	AvgLogicalReads   float64   `json:"avg_logical_reads"`
	AvgPhysicalReads  float64   `json:"avg_physical_reads"`
	AvgLogicalWrites  float64   `json:"avg_logical_writes"`
	AvgRows           float64   `json:"avg_rows"`
	TotalSpills       int64     `json:"total_spills"`
	AvgSpills         float64   `json:"avg_spills"`
	AvgGrantKb        float64   `json:"avg_grant_kb"`
	AvgUsedGrantKb    float64   `json:"avg_used_grant_kb"`
}

type QueryPlanSummaryDTO struct {
	PlanHandle          string     `json:"plan_handle"`
	QueryPlanHash       string     `json:"query_plan_hash"`
	FirstSeen           *time.Time `json:"first_seen,omitempty"`
	LastSeen            *time.Time `json:"last_seen,omitempty"`
	SampleCount         int64      `json:"sample_count"`
	HasXML              bool       `json:"has_xml"`
	Analyzed            bool       `json:"analyzed"`
	MissingIndexes      int32      `json:"missing_indexes"`
	ImplicitConversions int32      `json:"implicit_conversions"`
	LargeTableScans     int32      `json:"large_table_scans"`
	HasProblems         bool       `json:"has_problems"`
	ExecutionCount      int64      `json:"execution_count"`
	TotalWorkerMs       float64    `json:"total_worker_ms"`
	AvgWorkerMs         float64    `json:"avg_worker_ms"`
	TotalElapsedMs      float64    `json:"total_elapsed_ms"`
	AvgElapsedMs        float64    `json:"avg_elapsed_ms"`
	TotalLogicalReads   int64      `json:"total_logical_reads"`
	AvgLogicalReads     float64    `json:"avg_logical_reads"`
	TotalSpills         int64      `json:"total_spills"`
	AvgGrantKb          float64    `json:"avg_grant_kb"`
	AvgUsedGrantKb      float64    `json:"avg_used_grant_kb"`
	AvgDop              float64    `json:"avg_dop"`
}

type QueryPlansResponse struct {
	Plans []QueryPlanSummaryDTO `json:"plans"`
}

type QueryWaitEventStatDTO struct {
	WaitType    string  `json:"wait_type"`
	SampleCount int64   `json:"sample_count"`
	TotalWaitMs int64   `json:"total_wait_ms"`
	AvgWaitMs   float64 `json:"avg_wait_ms"`
	SharePct    float64 `json:"share_pct"`
}

type QueryCallerStatDTO struct {
	ProgramName  string   `json:"program_name"`
	LoginName    string   `json:"login_name"`
	HostName     string   `json:"host_name"`
	DatabaseName string   `json:"database_name"`
	PlanHandles  []string `json:"plan_handles"`
	SampleCount  int64    `json:"sample_count"`
	AvgElapsedMs float64  `json:"avg_elapsed_ms"`
}

type QuerySampleBriefDTO struct {
	SampleID    string    `json:"sample_id"`
	SnapID      string    `json:"snap_id"`
	Timestamp   time.Time `json:"timestamp"`
	SessionID   string    `json:"session_id"`
	Status      string    `json:"status"`
	WaitEvent   string    `json:"wait_event"`
	WaitTimeMs  int64     `json:"wait_time_ms"`
	ElapsedMs   int64     `json:"elapsed_ms"`
	PlanHandle  string    `json:"plan_handle"`
	Database    string    `json:"database"`
	ProgramName string    `json:"program_name"`
	HostName    string    `json:"host_name"`
	LoginName   string    `json:"login_name"`
	IsBlocked   bool      `json:"is_blocked"`
	IsBlocker   bool      `json:"is_blocker"`
	BlockedBy   string    `json:"blocked_by"`
	TraceID     string    `json:"trace_id"`
}

type QuerySamplesByHashResponse struct {
	Samples      []QuerySampleBriefDTO   `json:"samples"`
	WaitEvents   []QueryWaitEventStatDTO `json:"wait_events"`
	Callers      []QueryCallerStatDTO    `json:"callers"`
	TotalSamples int64                   `json:"total_samples"`
}

type DeadlockItemDTO struct {
	ID                 string               `json:"id"`
	Server             string               `json:"server"`
	Timestamp          time.Time            `json:"timestamp"`
	XMLHash            string               `json:"xml_hash"`
	Fingerprint        string               `json:"fingerprint"`
	PatternOccurrences int                  `json:"pattern_occurrences"`
	VictimSPID         string               `json:"victim_spid"`
	Databases          []string             `json:"databases"`
	QueryHashes        []string             `json:"query_hashes"`
	VictimQueryHashes  []string             `json:"victim_query_hashes"`
	MaxWaitMs          int64                `json:"max_wait_ms"`
	Processes          []deadlock.Process   `json:"processes"`
	Resources          []deadlock.Resource  `json:"resources"`
	Diagnosis          deadlock.Diagnosis   `json:"diagnosis"`
	XMLReport          string               `json:"xml_report"`
}

type DeadlocksResponse struct {
	Deadlocks          []DeadlockItemDTO `json:"deadlocks"`
	TotalCount         int64             `json:"total_count"`
	Page               int               `json:"page"`
	PageSize           int               `json:"page_size"`
	AvailableDatabases []string          `json:"available_databases"`
}

type DeadlockTimelineBucketDTO struct {
	Timestamp time.Time `json:"timestamp"`
	Pattern   string    `json:"pattern"`
	Count     int64     `json:"count"`
}

type DeadlockVictimQueryStatDTO struct {
	QueryHash   string `json:"query_hash"`
	Database    string `json:"database"`
	VictimCount int64  `json:"victim_count"`
	TotalCount  int64  `json:"total_count"`
}

type DeadlocksSummaryResponse struct {
	TotalCount         int64                        `json:"total_count"`
	DistinctPatterns   int64                        `json:"distinct_patterns"`
	MaxWaitMs          int64                        `json:"max_wait_ms"`
	AvailableDatabases []string                     `json:"available_databases"`
	Timeline           []DeadlockTimelineBucketDTO  `json:"timeline"`
	TopVictimQueries   []DeadlockVictimQueryStatDTO `json:"top_victim_queries"`
}
