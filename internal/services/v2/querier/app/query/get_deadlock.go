package query

import (
	"context"
	"strings"

	"github.com/guilhermearpassos/database-monitoring/internal/common/custom_errors"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
)

type GetDeadlockHandler struct {
	repo domain.DeadlockRepository
}

func NewGetDeadlockHandler(repo domain.DeadlockRepository) GetDeadlockHandler {
	return GetDeadlockHandler{repo: repo}
}

func (h GetDeadlockHandler) Handle(ctx context.Context, id string) (*common_domain.DeadlockReport, error) {
	if h.repo == nil {
		return nil, custom_errors.NotFoundErr{Message: "deadlock not found"}
	}
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return nil, custom_errors.NotFoundErr{Message: "deadlock id is empty"}
	}
	return h.repo.GetDeadlock(ctx, trimmed)
}
