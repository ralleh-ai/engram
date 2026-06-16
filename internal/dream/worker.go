package dream

import (
	"context"

	"github.com/ralleh-ai/ralleh-memory/internal/workers"
)

const JobTypeCycle = "dream_cycle"

func NewWorkerHandler(svc *Service, opts Options) workers.Handler {
	return func(ctx context.Context, _ workers.Job) error {
		_, err := svc.RunCycle(ctx, opts)
		return err
	}
}
