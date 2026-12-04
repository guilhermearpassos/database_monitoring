package query

import (
	"context"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
)

type ListDeadlocksHandler struct {
	repo domain.DeadlockRepository
}

func NewListDeadlocksHandler(repo domain.DeadlockRepository) ListDeadlocksHandler {
	return ListDeadlocksHandler{repo: repo}
}

func (h ListDeadlocksHandler) Handle(
	ctx context.Context,
	params domain.DeadlockListParams,
) (domain.DeadlockListResult, error) {
	if h.repo == nil {
		return domain.DeadlockListResult{
			Deadlocks: []*common_domain.DeadlockReport{},
			Page:      1,
			PageSize:  25,
		}, nil
	}
	return h.repo.ListDeadlocks(ctx, params)
}
