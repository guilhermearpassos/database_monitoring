package query

import (
	"context"

	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
)

type GetDeadlocksSummaryHandler struct {
	repo domain.DeadlockRepository
}

func NewGetDeadlocksSummaryHandler(repo domain.DeadlockRepository) GetDeadlocksSummaryHandler {
	return GetDeadlocksSummaryHandler{repo: repo}
}

func (h GetDeadlocksSummaryHandler) Handle(
	ctx context.Context,
	params domain.DeadlockListParams,
) (domain.DeadlocksSummary, error) {
	if h.repo == nil {
		return domain.DeadlocksSummary{
			AvailableDatabases: []string{},
			Timeline:           []domain.DeadlockTimelineBucket{},
			TopVictimQueries:   []domain.DeadlockVictimQueryStat{},
		}, nil
	}
	return h.repo.GetDeadlocksSummary(ctx, params)
}
