package subgo

import (
	"context"
	"log/slog"
	"time"
)

func RunCleaner(ctx context.Context, store *Store, policy CleanupPolicy, interval time.Duration, logger *slog.Logger) {
	retention := policy.Retention()
	if retention == 0 {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	cleanup := func() {
		deleted, err := store.DeleteOlderThan(time.Now().UTC().Add(-retention))
		if err != nil {
			logger.Error("automatic cleanup failed", "error", err)
			return
		}
		if deleted > 0 {
			logger.Info("automatic cleanup completed", "deleted", deleted, "policy", policy)
		}
	}
	cleanup()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup()
		}
	}
}
