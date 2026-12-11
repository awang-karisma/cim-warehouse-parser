package worker_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/internal/teststorage"
	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
)

type sourceProbe struct {
	name             string
	started, release chan struct{}
	seen             chan string
}

func (p *sourceProbe) Fetch(ctx context.Context, _ map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	p.seen <- p.name + ":orders"
	if p.started != nil {
		close(p.started)
		select {
		case <-p.release:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	return nil, nil, nil
}
func (p *sourceProbe) FetchPurchaseOrders(ctx context.Context, _ map[string]string) ([]model.PurchaseOrderItem, error) {
	p.seen <- p.name + ":po"
	return nil, nil
}
func TestWorkerImmediateSyncUsesOneSourcePerRun(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seen := make(chan string, 4)
	old := &sourceProbe{name: "old", started: make(chan struct{}), release: make(chan struct{}), seen: seen}
	next := &sourceProbe{name: "new", seen: seen}
	var mu sync.Mutex
	var current worker.Fetcher = old
	w, err := worker.NewWithFetcherSource(worker.Config{Interval: time.Hour}, store, func(context.Context) (worker.Fetcher, error) { mu.Lock(); defer mu.Unlock(); return current, nil })
	if err != nil {
		t.Fatal(err)
	}
	go w.Start(ctx)
	select {
	case <-old.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	mu.Lock()
	current = next
	mu.Unlock()
	w.RequestImmediateSync()
	close(old.release)
	for _, want := range []string{"old:orders", "old:po", "new:orders", "new:po"} {
		select {
		case got := <-seen:
			if got != want {
				t.Fatalf("got %q want %q", got, want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	cancel()
}
