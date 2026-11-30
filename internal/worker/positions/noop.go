package positions

import (
	"context"
	"time"
)

type noopMetrics struct{}

func (noopMetrics) StaleCheck(context.Context, string)                     {}
func (noopMetrics) QueueSize(context.Context, int)                         {}
func (noopMetrics) WorkerActive(context.Context, int64)                    {}
func (noopMetrics) PositionRequest(context.Context, string, time.Duration) {}
