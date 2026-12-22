package laravel

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// A Reverb that dies is logged and started again, until the application stops.
func TestAStoppedReverbIsStartedAgain(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var log strings.Builder
	starts := 0
	supervise(ctx, slog.New(slog.NewTextHandler(&log, nil)), time.Millisecond, func(context.Context) error {
		starts++
		if starts == 3 {
			cancel()
			return nil
		}
		return errors.New("the port is gone")
	})
	if starts != 3 || !strings.Contains(log.String(), "the port is gone") {
		t.Errorf("%d starts, log %s", starts, log.String())
	}
}
