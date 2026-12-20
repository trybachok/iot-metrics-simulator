package storage

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestWindowReplacesOldestMetric(t *testing.T) {
	var window Window[int]
	testContext := context.Background()
	for value := 1; value <= 51; value++ {
		saveError := window.Save(testContext, value)
		if saveError != nil {
			t.Fatal(saveError)
		}
	}

	if window.metrics[0] != 51 || window.metrics[window.nextIndex] != 2 {
		t.Fatalf("неверное содержимое окна после 51-й записи: %v", window.metrics)
	}

	canceledContext, cancel := context.WithCancel(context.Background())
	cancel()
	if err := window.Save(canceledContext, 52); !errors.Is(err, context.Canceled) {
		t.Fatalf("получена ошибка %v, ожидалась отмена операции", err)
	}
	if window.metrics[window.nextIndex] != 2 {
		t.Fatal("отмененная запись перезаписала сохраненное значение")
	}
}

func TestWindowAcceptsConcurrentWrites(t *testing.T) {
	var window Window[int]
	var writers sync.WaitGroup
	for value := 1; value <= 2*windowSize; value++ {
		writers.Go(func() {
			if err := window.Save(context.Background(), value); err != nil {
				t.Error(err)
			}
		})
	}
	writers.Wait()

	seenValues := make(map[int]bool, windowSize)
	for _, value := range window.metrics {
		if value == 0 || seenValues[value] {
			t.Fatalf("в окне найдено пустое или повторное значение: %d", value)
		}
		seenValues[value] = true
	}
}
