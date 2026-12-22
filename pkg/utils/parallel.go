package utils

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// maxParallel caps the workers of ForEach. The work it is meant for, one
// chapter's text at a time, stops getting faster well before this.
const maxParallel = 8

// ForEach calls do for every index below n, on several goroutines, and returns
// when all calls have. do must keep its results apart, usually in slot i of a
// slice. A panic in do reaches the caller as if the calls had run in a loop.
func ForEach(n int, do func(i int)) {
	workers := min(runtime.GOMAXPROCS(0), maxParallel, n)
	if workers <= 1 {
		for i := range n {
			do(i)
		}
		return
	}
	var (
		next     atomic.Int64
		group    sync.WaitGroup
		once     sync.Once
		panicked any
	)
	for range workers {
		group.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					once.Do(func() { panicked = r })
					next.Store(int64(n)) // Nobody starts another call.
				}
			}()
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				do(i)
			}
		})
	}
	group.Wait()
	if panicked != nil {
		panic(panicked)
	}
}
