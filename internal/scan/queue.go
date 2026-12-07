// Package scan implements Storeman's concurrent directory walking and
// size calculation.
package scan

import (
	"context"
	"runtime"
	"sync"
)

// Threads normalizes a requested worker count. Directory scanning is I/O
// bound, so the default oversubscribes the CPU count.
func Threads(n int) int {
	if n > 0 {
		return n
	}
	n = runtime.NumCPU() * 4
	if n < 4 {
		n = 4
	}
	if n > 64 {
		n = 64
	}
	return n
}

// queue is an unbounded LIFO work queue that knows when all work (including
// work that may still be produced by in-flight items) is finished.
type queue[T any] struct {
	mu      sync.Mutex
	cond    *sync.Cond
	items   []T
	pending int // pushed but not yet marked done
	closed  bool
}

func newQueue[T any]() *queue[T] {
	q := &queue[T]{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *queue[T]) push(item T) {
	q.mu.Lock()
	q.items = append(q.items, item)
	q.pending++
	q.mu.Unlock()
	q.cond.Signal()
}

func (q *queue[T]) pop() (T, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 && q.pending > 0 && !q.closed {
		q.cond.Wait()
	}
	var zero T
	if q.closed || len(q.items) == 0 {
		return zero, false
	}
	last := len(q.items) - 1
	item := q.items[last]
	q.items[last] = zero
	q.items = q.items[:last]
	return item, true
}

func (q *queue[T]) done() {
	q.mu.Lock()
	q.pending--
	finished := q.pending == 0
	q.mu.Unlock()
	if finished {
		q.cond.Broadcast()
	}
}

func (q *queue[T]) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.cond.Broadcast()
}

// runQueue processes seed items and anything fn pushes, using `threads`
// workers. fn receives the worker index so callers can keep per-worker
// accumulators without locking. It returns when all work is done or ctx is
// cancelled.
func runQueue[T any](ctx context.Context, threads int, seed []T, fn func(worker int, item T, push func(T))) {
	q := newQueue[T]()
	for _, s := range seed {
		q.push(s)
	}
	if len(seed) == 0 {
		return
	}
	stop := context.AfterFunc(ctx, q.close)
	defer stop()

	var wg sync.WaitGroup
	for w := 0; w < threads; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for {
				item, ok := q.pop()
				if !ok {
					return
				}
				if ctx.Err() == nil {
					fn(worker, item, q.push)
				}
				q.done()
			}
		}(w)
	}
	wg.Wait()
}
