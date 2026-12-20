package storage

import (
	"context"
	"sync"
)

const windowSize = 50

// Window хранит в памяти последние 50 замеров одной метрики
type Window[Metric any] struct {
	writeMutex sync.Mutex
	metrics    [windowSize]Metric
	nextIndex  int
}

func (window *Window[Metric]) Save(requestContext context.Context, metric Metric) error {
	window.writeMutex.Lock()
	defer window.writeMutex.Unlock()

	if err := requestContext.Err(); err != nil {
		return err
	}

	window.metrics[window.nextIndex] = metric
	window.nextIndex = (window.nextIndex + 1) % windowSize
	return nil
}
