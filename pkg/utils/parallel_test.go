package utils

import (
	"sync/atomic"
	"testing"
)

func TestForEachCallsEveryIndexOnce(t *testing.T) {
	for _, n := range []int{0, 1, 3, 1000} {
		calls := make([]atomic.Int32, n)
		ForEach(n, func(i int) { calls[i].Add(1) })
		for i := range calls {
			if got := calls[i].Load(); got != 1 {
				t.Fatalf("n=%d: index %d was called %d times", n, i, got)
			}
		}
	}
}

func TestForEachPassesAPanicOn(t *testing.T) {
	defer func() {
		if r := recover(); r != "boom" {
			t.Errorf("recovered %v, want the panic of the call", r)
		}
	}()
	ForEach(100, func(i int) {
		if i == 40 {
			panic("boom")
		}
	})
	t.Error("the panic was swallowed")
}
