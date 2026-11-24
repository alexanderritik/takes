package engine

// ---- The version graph ----

// Ancestors returns every version reachable from v, including v, with its
// distance from v.
func (s Store) Ancestors(v string) map[string]int {
	seen := map[string]int{v: 0}
	for queue := []string{v}; len(queue) > 0; queue = queue[1:] {
		for _, p := range s.Version(queue[0]).Parents {
			if _, ok := seen[p]; !ok {
				seen[p] = seen[queue[0]] + 1
				queue = append(queue, p)
			}
		}
	}
	return seen
}

// MergeBase finds the common ancestor of two versions that is nearest to b:
// the last point where both histories were the same. That is the "original"
// a three-way merge compares against.
func (s Store) MergeBase(a, b string) (string, bool) {
	fromA := s.Ancestors(a)
	// Walk back from b level by level; the first version also behind a wins.
	for queue, seen := []string{b}, map[string]bool{b: true}; len(queue) > 0; queue = queue[1:] {
		if _, ok := fromA[queue[0]]; ok {
			return queue[0], true
		}
		for _, p := range s.Version(queue[0]).Parents {
			if !seen[p] {
				seen[p] = true
				queue = append(queue, p)
			}
		}
	}
	return "", false
}
