package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/runtimes"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/app"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/ports/tasks/parsers"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type AnalizePlansTask struct {
	interval  time.Duration
	logger    *slog.Logger
	app       app.Application
	batchSize int
}

func NewAnalizePlansTask(application app.Application, interval time.Duration, batchSize int, logger *slog.Logger) *AnalizePlansTask {
	return &AnalizePlansTask{
		interval:  interval,
		logger:    logger,
		app:       application,
		batchSize: batchSize,
	}
}

var _ runtimes.Task = (*AnalizePlansTask)(nil)

func (c AnalizePlansTask) Name() string {
	return "AnalizePlansTask"
}

func (c AnalizePlansTask) Interval() time.Duration {
	return c.interval
}

func (c AnalizePlansTask) Run(ctx context.Context) error {
	span := trace.SpanFromContext(ctx)

	plansToAnalize, err := c.app.Query.GetUnanalizedPlans.Handle(ctx, c.batchSize)
	if err != nil {
		return fmt.Errorf("get unanalized plans: %w", err)
	}
	span.SetAttributes(attribute.Int("plan_count", len(plansToAnalize)))
	var results []domain.PlanAnalisysBatchResult
	if len(plansToAnalize) > 0 {
		_, parseSpan := otel.Tracer("AnalizePlansTask").Start(ctx, "ParseExecutionPlans")
		parseSpan.SetAttributes(attribute.Int("plan_count", len(plansToAnalize)))
		for _, plan := range plansToAnalize {
			parsedPlan, err2 := parsers.ParseExecutionPlan(plan.XmlData)
			if err2 != nil {
				// Mark unparseable plan as analyzed (0 issues) so it doesn't poison-pill future batches.
				c.logger.WarnContext(ctx, "failed to parse execution plan; marking analyzed with 0 issues",
					"plan_handle", plan.PlanHandle, "server", plan.Server.Host, "error", err2)
				err = errors.Join(err, fmt.Errorf("parse plan %s: %w", plan.PlanHandle, err2))
				results = append(results, domain.PlanAnalisysBatchResult{
					PlanHandle: plan.PlanHandle,
					ServerHost: plan.Server.Host,
					Results:    domain.PlanAnalisysResults{},
				})
				continue
			}
			MissingIndexes := 0
			ImplicitConversions := 0
			LargeTableScans := 0
			for _, b := range parsedPlan.Batches {
				for _, s := range parsers.CollectAllStatements(b.Statements) {
					if s.QueryPlan == nil {
						continue
					}
					if x := s.QueryPlan.MissingIndexes; x != nil {
						MissingIndexes += len(x.MissingIndexGroups)
					}
					ImplicitConversions += len(s.QueryPlan.PlanAffectingConvert)
				}
			}
			results = append(results, domain.PlanAnalisysBatchResult{
				PlanHandle: plan.PlanHandle,
				ServerHost: plan.Server.Host,
				Results: domain.PlanAnalisysResults{
					MissingIndexes:      MissingIndexes,
					ImplicitConversions: ImplicitConversions,
					LargeTableScans:     LargeTableScans,
				},
			})
		}
		parseSpan.End()
	}
	if len(results) > 0 {
		err2 := c.app.Command.SetPlanAnalisys.Handle(ctx, results)
		if err2 != nil {
			err = errors.Join(err, err2)
		}
	}
	return err
}

func (c AnalizePlansTask) Opts() runtimes.TaskOpts {
	return runtimes.TaskOpts{Overlap: runtimes.OverlapOptDrop}
}
