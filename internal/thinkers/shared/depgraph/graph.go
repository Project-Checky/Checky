package depgraph

import (
	"cmp"
	"iter"
	"math/bits"
	"slices"
)

// Cycles returns the strongly connected components with more than one node: every node in one reaches every other. Each
// component is sorted, and so is the list, so the order of the edges does not matter.
func Cycles[T cmp.Ordered](edges iter.Seq2[T, T]) [][]T {
	var nodes []T
	index := make(map[T]int)
	number := func(node T) int {
		i, known := index[node]
		if !known {
			i = len(nodes)
			index[node] = i
			nodes = append(nodes, node)
		}
		return i
	}
	var targets [][]int
	for src, dst := range edges {
		s, d := number(src), number(dst)
		targets = append(targets, make([][]int, len(nodes)-len(targets))...)
		targets[s] = append(targets[s], d)
	}
	component, count := components(targets)
	members := make([][]T, count)
	for i, c := range component {
		members[c] = append(members[c], nodes[i])
	}
	cycles := slices.DeleteFunc(members, func(m []T) bool { return len(m) < 2 })
	for _, cycle := range cycles {
		slices.Sort(cycle)
	}
	slices.SortFunc(cycles, slices.Compare)
	return cycles
}

// Reach returns for each of the nodes 0 to n-1 the number of other nodes with a path to it.
func Reach(n int, edges iter.Seq2[int, int]) []int {
	targets := make([][]int, n)
	for src, dst := range edges {
		targets[src] = append(targets[src], dst)
	}
	component, count := components(targets)
	members := make([][]int, count)
	for node, c := range component {
		members[c] = append(members[c], node)
	}
	reach := make([]int, n)
	above := make([]bitset, count) // nodes outside of the component with a path to it
	// a component has a higher number than those it leads to, so all of its users are done before it
	for c := count - 1; c >= 0; c-- {
		users := above[c].count() + len(members[c]) - 1
		var next []int
		for _, node := range members[c] {
			reach[node] = users
			for _, target := range targets[node] {
				if component[target] != c {
					next = append(next, component[target])
				}
			}
		}
		slices.Sort(next)
		for _, to := range slices.Compact(next) {
			if above[to] == nil {
				above[to] = make(bitset, (n+63)/64)
			}
			above[to].addAll(above[c])
			for _, node := range members[c] {
				above[to].add(node)
			}
		}
		above[c] = nil // a large repository has thousands of components
	}
	return reach
}

type bitset []uint64

func (b bitset) add(i int) { b[i/64] |= 1 << (i % 64) }

func (b bitset) addAll(other bitset) {
	for i, word := range other {
		b[i] |= word
	}
}

func (b bitset) count() int {
	total := 0
	for _, word := range b {
		total += bits.OnesCount64(word)
	}
	return total
}

// components numbers the strongly connected components of a graph with Tarjan's algorithm. An edge between two
// components leads from the higher number to the lower one. The walk keeps its own stack: a chain of imports can be
// as long as the repository has files.
func components(targets [][]int) (component []int, count int) {
	type step struct{ node, edge int }
	var (
		walk  []step
		open  []int                       // visited nodes without a component yet
		order = make([]int, len(targets)) // when a node was visited, from 1
		low   = make([]int, len(targets)) // the earliest open node it reaches
		next  = 1
	)
	component = make([]int, len(targets))
	visit := func(node int) {
		order[node], low[node] = next, next
		next++
		open = append(open, node)
		walk = append(walk, step{node: node})
	}
	for i := range component {
		component[i] = -1
	}
	for start := range targets {
		if order[start] != 0 {
			continue
		}
		visit(start)
		for len(walk) > 0 {
			top := &walk[len(walk)-1]
			node := top.node
			if top.edge < len(targets[node]) {
				target := targets[node][top.edge]
				top.edge++
				if order[target] == 0 {
					visit(target)
				} else if component[target] < 0 {
					low[node] = min(low[node], order[target])
				}
				continue
			}
			walk = walk[:len(walk)-1]
			if len(walk) > 0 {
				user := walk[len(walk)-1].node
				low[user] = min(low[user], low[node])
			}
			if low[node] != order[node] {
				continue
			}
			first := slices.Index(open, node)
			for _, member := range open[first:] {
				component[member] = count
			}
			open = open[:first]
			count++
		}
	}
	return component, count
}
