package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/guilhermearpassos/database-monitoring/internal/common/custom_errors"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
	"github.com/lib/pq"
)

var _ domain.DeadlockRepository = (*PostgresRepo)(nil)

func (p *PostgresRepo) ListDeadlocks(
	ctx context.Context,
	start time.Time,
	end time.Time,
	host string,
	databases []string,
	queryHash string,
) ([]*common_domain.DeadlockReport, error) {
	ctx, span := p.tracer.Start(ctx, "ListDeadlocks")
	defer span.End()

	args := []any{host, start.UTC(), end.UTC()}
	query := `
		SELECT
			d.f_id::text,
			t.host,
			d.occurred_at,
			d.xml_report,
			d.xml_hash,
			d.fingerprint,
			d.pattern,
			d.databases,
			d.victim_spid,
			d.max_wait_ms,
			d.process_count,
			d.resource_count,
			d.query_hashes,
			d.victim_query_hashes,
			d.frame_query_hashes::text
		FROM deadlocks d
		INNER JOIN public.target t ON t.id = d.target_id
		WHERE t.host = $1
		  AND d.occurred_at BETWEEN $2 AND $3
	`
	if len(databases) > 0 {
		args = append(args, pq.Array(databases))
		query += fmt.Sprintf(` AND d.databases && $%d`, len(args))
	}
	if qh := strings.TrimSpace(queryHash); qh != "" {
		args = append(args, pq.Array([]string{qh}))
		query += fmt.Sprintf(` AND d.query_hashes @> $%d::text[]`, len(args))
	}
	query += ` ORDER BY d.occurred_at DESC LIMIT 500`

	rows, err := p.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing deadlocks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	results := make([]*common_domain.DeadlockReport, 0)
	for rows.Next() {
		var (
			id            string
			srvHost       string
			occurredAt    time.Time
			xmlReport     string
			xmlHash       string
			fingerprint   string
			pattern       string
			dbs           pq.StringArray
			victimSPID    string
			maxWaitMs     int64
			processCount  int32
			resourceCount int32
			qHashes       pq.StringArray
			vHashes       pq.StringArray
			frameJSON     string
		)
		if err := rows.Scan(
			&id,
			&srvHost,
			&occurredAt,
			&xmlReport,
			&xmlHash,
			&fingerprint,
			&pattern,
			&dbs,
			&victimSPID,
			&maxWaitMs,
			&processCount,
			&resourceCount,
			&qHashes,
			&vHashes,
			&frameJSON,
		); err != nil {
			return nil, fmt.Errorf("scan deadlock row: %w", err)
		}
		var frameMap map[string]string
		if frameJSON != "" && frameJSON != "{}" {
			_ = json.Unmarshal([]byte(frameJSON), &frameMap)
		}
		results = append(results, &common_domain.DeadlockReport{
			ID:                id,
			Server:            common_domain.ServerMeta{Host: srvHost, Type: "mssql"},
			OccurredAt:        occurredAt.UTC(),
			XMLReport:         xmlReport,
			XMLHash:           xmlHash,
			Fingerprint:       fingerprint,
			Pattern:           pattern,
			Databases:         []string(dbs),
			VictimSPID:        victimSPID,
			MaxWaitMs:         maxWaitMs,
			ProcessCount:      processCount,
			ResourceCount:     resourceCount,
			QueryHashes:       []string(qHashes),
			VictimQueryHashes: []string(vHashes),
			FrameQueryHashes:  frameMap,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("deadlocks rows.Err: %w", err)
	}
	return results, nil
}

func (p *PostgresRepo) GetDeadlock(ctx context.Context, id string) (*common_domain.DeadlockReport, error) {
	ctx, span := p.tracer.Start(ctx, "GetDeadlock")
	defer span.End()

	parsedUUID, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return nil, custom_errors.NotFoundErr{Message: fmt.Sprintf("deadlock %s not found", id)}
	}

	const query = `
		SELECT
			d.f_id::text,
			t.host,
			d.occurred_at,
			d.xml_report,
			d.xml_hash,
			d.fingerprint,
			d.pattern,
			d.databases,
			d.victim_spid,
			d.max_wait_ms,
			d.process_count,
			d.resource_count,
			d.query_hashes,
			d.victim_query_hashes,
			d.frame_query_hashes::text
		FROM deadlocks d
		INNER JOIN public.target t ON t.id = d.target_id
		WHERE d.f_id = $1::uuid
		LIMIT 1
	`

	var (
		rowID         string
		srvHost       string
		occurredAt    time.Time
		xmlReport     string
		xmlHash       string
		fingerprint   string
		pattern       string
		dbs           pq.StringArray
		victimSPID    string
		maxWaitMs     int64
		processCount  int32
		resourceCount int32
		qHashes       pq.StringArray
		vHashes       pq.StringArray
		frameJSON     string
	)
	err = p.db.QueryRowContext(ctx, query, parsedUUID.String()).Scan(
		&rowID,
		&srvHost,
		&occurredAt,
		&xmlReport,
		&xmlHash,
		&fingerprint,
		&pattern,
		&dbs,
		&victimSPID,
		&maxWaitMs,
		&processCount,
		&resourceCount,
		&qHashes,
		&vHashes,
		&frameJSON,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, custom_errors.NotFoundErr{Message: fmt.Sprintf("deadlock %s not found", id)}
		}
		return nil, fmt.Errorf("getting deadlock %s: %w", id, err)
	}

	var frameMap map[string]string
	if frameJSON != "" && frameJSON != "{}" {
		_ = json.Unmarshal([]byte(frameJSON), &frameMap)
	}
	return &common_domain.DeadlockReport{
		ID:                rowID,
		Server:            common_domain.ServerMeta{Host: srvHost, Type: "mssql"},
		OccurredAt:        occurredAt.UTC(),
		XMLReport:         xmlReport,
		XMLHash:           xmlHash,
		Fingerprint:       fingerprint,
		Pattern:           pattern,
		Databases:         []string(dbs),
		VictimSPID:        victimSPID,
		MaxWaitMs:         maxWaitMs,
		ProcessCount:      processCount,
		ResourceCount:     resourceCount,
		QueryHashes:       []string(qHashes),
		VictimQueryHashes: []string(vHashes),
		FrameQueryHashes:  frameMap,
	}, nil
}
