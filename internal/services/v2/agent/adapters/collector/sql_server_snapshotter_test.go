package collector

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"go.opentelemetry.io/otel/trace"
)

func TestPlanHandleValidation(t *testing.T) {
	validBytes := make([]byte, 44)
	validBytes[0] = 0x06
	validBytes[10] = 0xAB
	validB64 := base64.StdEncoding.EncodeToString(validBytes)

	tests := []struct {
		name string
		raw  []byte
		want string
	}{
		{name: "nil", raw: nil, want: ""},
		{name: "empty", raw: []byte{}, want: ""},
		{name: "single_zero_byte_0x0", raw: []byte{0x00}, want: ""},
		{name: "all_zero_44_bytes", raw: make([]byte, 44), want: ""},
		{name: "too_long", raw: append(make([]byte, 64), 0x01), want: ""},
		{name: "valid_handle", raw: validBytes, want: validB64},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := encodeValidPlanHandle(tc.raw); got != tc.want {
				t.Fatalf("encodeValidPlanHandle() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIsInvalidPlanHandleErr(t *testing.T) {
	if !isInvalidPlanHandleErr(errors.New("mssql: The handle that was passed to dm_exec_query_plan was invalid.")) {
		t.Fatalf("expected invalid dm_exec_query_plan handle error to be recognized")
	}
	if !isInvalidPlanHandleErr(errors.New("mssql: The handle that was passed to dm_exec_text_query_plan was invalid.")) {
		t.Fatalf("expected invalid dm_exec_text_query_plan handle error to be recognized")
	}
	if isInvalidPlanHandleErr(errors.New("connection reset by peer")) {
		t.Fatalf("did not expect unrelated error to match")
	}
}

func TestEncodePlanHandlesJSON(t *testing.T) {
	got, err := encodePlanHandlesJSON([][]byte{{0x06, 0x00, 0xAB}, {0x05, 0xFF}})
	if err != nil {
		t.Fatalf("encodePlanHandlesJSON error: %v", err)
	}
	want := `["0x0600ab","0x05ff"]`
	if got != want {
		t.Fatalf("encodePlanHandlesJSON = %s, want %s", got, want)
	}
}

func TestComputeQueryMetricDelta(t *testing.T) {
	// First observation with large count (>30) is skipped to avoid startup spike
	if _, emit := computeQueryMetricDelta(nil, map[string]int64{"executionCount": 500, "totalWorkerTime": 10000}); emit {
		t.Fatalf("expected first observation >30 executions to be skipped as baseline only")
	}

	// First observation with small count (<=30) emits immediately
	delta, emit := computeQueryMetricDelta(nil, map[string]int64{"executionCount": 5, "totalWorkerTime": 1000})
	if !emit || delta["executionCount"] != 5 || delta["totalWorkerTime"] != 1000 {
		t.Fatalf("expected small initial count to emit, got emit=%v delta=%v", emit, delta)
	}

	// Normal delta
	prev := map[string]int64{"executionCount": 5, "totalWorkerTime": 1000, "totalSpills": 1}
	curr := map[string]int64{"executionCount": 8, "totalWorkerTime": 2500, "totalSpills": 3}
	delta, emit = computeQueryMetricDelta(prev, curr)
	if !emit || delta["executionCount"] != 3 || delta["totalWorkerTime"] != 1500 || delta["totalSpills"] != 2 {
		t.Fatalf("unexpected delta: emit=%v delta=%v", emit, delta)
	}

	// Zero delta (idle query) is skipped
	if _, emit := computeQueryMetricDelta(curr, curr); emit {
		t.Fatalf("expected zero-delta query to be skipped")
	}

	// Plan cache reset (curr < prev) with small count emits fresh counts without negatives
	resetCurr := map[string]int64{"executionCount": 2, "totalWorkerTime": 400}
	delta, emit = computeQueryMetricDelta(curr, resetCurr)
	if !emit || delta["executionCount"] != 2 || delta["totalWorkerTime"] != 400 {
		t.Fatalf("expected plan cache reset to emit positive fresh counters, got emit=%v delta=%v", emit, delta)
	}
}

func TestPruneStaleQueryCounters(t *testing.T) {
	ss := NewSqlServerSnapshotter(nil, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})
	now := time.Now().UTC()
	ss.lastQueryCounters["old"] = queryCounterState{counters: map[string]int64{"executionCount": 1}, lastSeen: now.Add(-20 * time.Minute)}
	ss.lastQueryCounters["fresh"] = queryCounterState{counters: map[string]int64{"executionCount": 2}, lastSeen: now.Add(-5 * time.Minute)}

	ss.pruneStaleQueryCounters(now, 15*time.Minute)

	if _, exists := ss.lastQueryCounters["old"]; exists {
		t.Fatalf("expected stale query counter entry to be pruned")
	}
	if _, exists := ss.lastQueryCounters["fresh"]; !exists {
		t.Fatalf("expected fresh query counter entry to remain")
	}
}

func TestAdvanceDeadlockCursor(t *testing.T) {
	// Cold start advances to first observed file/offset.
	f, o := advanceDeadlockCursor("", 0, "system_health_0_100.xel", 4096)
	if f != "system_health_0_100.xel" || o != 4096 {
		t.Fatalf("got (%q, %d), want (system_health_0_100.xel, 4096)", f, o)
	}

	// Same file with higher offset advances.
	f, o = advanceDeadlockCursor(f, o, "system_health_0_100.xel", 8192)
	if f != "system_health_0_100.xel" || o != 8192 {
		t.Fatalf("got (%q, %d), want (system_health_0_100.xel, 8192)", f, o)
	}

	// Out-of-order lower offset or older file does NOT regress cursor.
	f, o = advanceDeadlockCursor(f, o, "system_health_0_100.xel", 2048)
	if f != "system_health_0_100.xel" || o != 8192 {
		t.Fatalf("cursor regressed on lower offset: (%q, %d)", f, o)
	}
	f, o = advanceDeadlockCursor(f, o, "system_health_0_099.xel", 99999)
	if f != "system_health_0_100.xel" || o != 8192 {
		t.Fatalf("cursor regressed on older file: (%q, %d)", f, o)
	}

	// Newer rollover file advances even if offset is smaller.
	f, o = advanceDeadlockCursor(f, o, "system_health_0_101.xel", 1024)
	if f != "system_health_0_101.xel" || o != 1024 {
		t.Fatalf("got (%q, %d), want (system_health_0_101.xel, 1024)", f, o)
	}
}

func TestAggregateQueryMetricRows(t *testing.T) {
	t1 := time.Date(2026, 11, 28, 18, 0, 0, 0, time.UTC)
	t2 := t1.Add(10 * time.Second)

	rows := []rawQueryMetricRow{
		{
			queryHash:         "hashA",
			dbID:              1,
			text:              "SELECT old",
			lastExecutionTime: t1,
			lastElapsedTime:   500,
			counters:          map[string]int64{"executionCount": 2, "totalWorkerTime": 100, "totalLogicalReads": 10},
		},
		{
			queryHash:         "hashA",
			dbID:              1,
			text:              "SELECT newer",
			lastExecutionTime: t2,
			lastElapsedTime:   300,
			counters:          map[string]int64{"executionCount": 3, "totalWorkerTime": 250, "totalLogicalReads": 25},
		},
		{
			queryHash:         "hashA",
			dbID:              2,
			text:              "SELECT other db",
			lastExecutionTime: t1,
			lastElapsedTime:   100,
			counters:          map[string]int64{"executionCount": 4, "totalWorkerTime": 40, "totalLogicalReads": 5},
		},
	}

	got := aggregateQueryMetricRows(rows)
	if len(got) != 2 {
		t.Fatalf("expected 2 aggregated entries (same hash across 2 DBs), got %d", len(got))
	}

	first := got[0]
	if first.queryHash != "hashA" || first.dbID != 1 {
		t.Fatalf("unexpected first entry key: %+v", first)
	}
	if first.counters["executionCount"] != 5 || first.counters["totalWorkerTime"] != 350 || first.counters["totalLogicalReads"] != 35 {
		t.Fatalf("unexpected summed counters: %+v", first.counters)
	}
	if !first.lastExecutionTime.Equal(t2) || first.text != "SELECT newer" {
		t.Fatalf("expected latest timestamp/text, got ts=%v text=%q", first.lastExecutionTime, first.text)
	}
	if first.lastElapsedTime != 500 {
		t.Fatalf("expected max lastElapsedTime=500, got %d", first.lastElapsedTime)
	}

	second := got[1]
	if second.dbID != 2 || second.counters["executionCount"] != 4 {
		t.Fatalf("unexpected second entry: %+v", second)
	}

	t.Run("preserves distinct query_plan_hash shapes for same query_hash and db", func(t *testing.T) {
		multi := []rawQueryMetricRow{
			{
				queryHash: "hashMulti", queryPlanHash: "0xAAA", planHandle: "handle1", dbID: 5, text: "SELECT 1",
				lastExecutionTime: t1, lastElapsedTime: 100, counters: map[string]int64{"executionCount": 10},
			},
			{
				queryHash: "hashMulti", queryPlanHash: "0xAAA", planHandle: "handle2", dbID: 5, text: "SELECT 1",
				lastExecutionTime: t2, lastElapsedTime: 120, counters: map[string]int64{"executionCount": 5},
			},
			{
				queryHash: "hashMulti", queryPlanHash: "0xBBB", planHandle: "handle3", dbID: 5, text: "SELECT 1",
				lastExecutionTime: t2, lastElapsedTime: 900, counters: map[string]int64{"executionCount": 3},
			},
		}
		res := aggregateQueryMetricRows(multi)
		if len(res) != 2 {
			t.Fatalf("expected 2 shapes, got %d", len(res))
		}
		if res[0].queryPlanHash != "0xAAA" || res[0].counters["executionCount"] != 15 || res[0].planHandle != "handle2" {
			t.Fatalf("unexpected shape 0: %+v", res[0])
		}
		if res[1].queryPlanHash != "0xBBB" || res[1].counters["executionCount"] != 3 || res[1].planHandle != "handle3" {
			t.Fatalf("unexpected shape 1: %+v", res[1])
		}
	})
}

func TestWithTraceContext(t *testing.T) {
	tid, err := trace.TraceIDFromHex("0102030405060708090a0b0c0d0e0f10")
	if err != nil {
		t.Fatalf("TraceIDFromHex: %v", err)
	}
	sid, err := trace.SpanIDFromHex("1112131415161718")
	if err != nil {
		t.Fatalf("SpanIDFromHex: %v", err)
	}
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    tid,
		SpanID:     sid,
		TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	q, args := withTraceContext(ctx, "SELECT 1 WHERE id = ?", 42, "abc")
	if !strings.HasPrefix(q, tracedSessionPrefix) || !strings.HasSuffix(q, "SELECT 1 WHERE id = ?") {
		t.Fatalf("unexpected query prefix/body: %q", q)
	}
	if len(args) != 3 {
		t.Fatalf("expected 3 args (traceContext + 2 original), got %d", len(args))
	}
	raw, ok := args[0].([]byte)
	if !ok || len(raw) != 128 {
		t.Fatalf("expected 128-byte trace context slice as first arg, got %T len=%d", args[0], len(raw))
	}
	parsed := parseContext(raw)
	if !parsed.IsTraceParent || parsed.TraceId != "0102030405060708090a0b0c0d0e0f10" || parsed.SpanId != "1112131415161718" {
		t.Fatalf("round-tripped trace context mismatch: %+v", parsed)
	}
	if args[1] != 42 || args[2] != "abc" {
		t.Fatalf("original args shifted/corrupted: %v", args[1:])
	}
}
