package query

import (
	"context"
	"fmt"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/domain"
)

type GetDeadlockCursorHandler struct {
	repo domain.DeadlockRepository
}

func NewGetDeadlockCursorHandler(repo domain.DeadlockRepository) *GetDeadlockCursorHandler {
	return &GetDeadlockCursorHandler{repo: repo}
}

func (h *GetDeadlockCursorHandler) Handle(ctx context.Context, server common_domain.ServerMeta) (common_domain.DeadlockCursor, error) {
	if h.repo == nil {
		return common_domain.DeadlockCursor{}, fmt.Errorf("deadlock repository not configured")
	}
	return h.repo.GetDeadlockCursor(ctx, server)
}
