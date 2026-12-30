package sort

import (
	"sort"
)

// ============ single sort ============

// By is the type of a "less" function that defines the ordering of its T arguments.
type By[T any] func(l, r *T) bool

// Sort sorts items in place using by. The sort is not guaranteed to be stable.
func (by By[T]) Sort(items []*T) {
	sort.Sort(&sorter[T]{
		items: items,
		by:    by, // The Sort method's receiver is the function (closure) that defines the sort order.
	})
}

// sorter joins a By function and a slice of T to be sorted.
type sorter[T any] struct {
	items []*T
	by    By[T] // Closure used in the Less method.
}

// Len implements sort.Interface.
func (s *sorter[T]) Len() int { return len(s.items) }

// Swap implements sort.Interface.
func (s *sorter[T]) Swap(i, j int) { s.items[i], s.items[j] = s.items[j], s.items[i] }

// Less implements sort.Interface.
func (s *sorter[T]) Less(i, j int) bool { return s.by(s.items[i], s.items[j]) }

// ReverseBy return an reverse closure By
func ReverseBy[T any](by By[T]) By[T] { return func(l, r *T) bool { return by(r, l) } }

// ============ multi sort ============

// MultiBy returns a sorter that uses the less functions in order to break ties.
// With no functions, Sort leaves the input unchanged and Less always returns false.
// Otherwise, the sort is not guaranteed to be stable.
//
// The sorter retains the last slice passed to Sort. Do not call Sort concurrently
// on the same sorter, even with different slices.
func MultiBy[T any](less ...By[T]) *multiSorter[T] { return &multiSorter[T]{less: less} }

type multiSorter[T any] struct {
	items []*T
	less  []By[T]
}

// Sort sorts items in place using the less functions passed to MultiBy.
func (ms *multiSorter[T]) Sort(items []*T) {
	ms.items = items
	if len(ms.less) == 0 {
		// sort.Sort may reorder items even when they all compare equal.
		return
	}
	sort.Sort(ms)
}

// implement of sort.Interface

// Len implements sort.Interface.
func (ms *multiSorter[T]) Len() int { return len(ms.items) }

// Swap implements sort.Interface.
func (ms *multiSorter[T]) Swap(i, j int) { ms.items[i], ms.items[j] = ms.items[j], ms.items[i] }

// Less is part of sort.Interface. It is implemented by looping along the
// less functions until it finds a comparison that discriminates between
// the two items (one is less than the other).
func (ms *multiSorter[T]) Less(i, j int) bool {
	if len(ms.less) == 0 {
		return false
	}
	l, r := ms.items[i], ms.items[j]
	// Try all but the last comparison.
	var k int
	for k = 0; k < len(ms.less)-1; k++ {
		less := ms.less[k]
		switch {
		case less(l, r):
			// l < r, so we have a decision.
			return true
		case less(r, l):
			// l > r, so we have a decision.
			return false
		}
		// l == r; try the next comparison.
	}
	// All comparisons to here said "equal", so just return whatever
	// the final comparison reports.
	return ms.less[k](l, r)
}
