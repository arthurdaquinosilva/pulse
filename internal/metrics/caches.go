package metrics

// SetCaches records which cache of each level every logical CPU uses, and
// derives from it how many caches each cluster has and how many CPUs share
// one L2. ids[cpu] identifies a cache: equal numbers mean the same cache, -1
// means none. A nil list means the platform does not say.
func (i *SystemInfo) SetCaches(l1, l2, l3 []int) {
	i.CPUL1, i.CPUL2, i.CPUL3 = l1, l2, l3
	// A cache that serves several clusters counts in the first one only, so
	// that sums over the clusters never count it twice.
	count := func(ids []int, set func(c *Cluster, n int)) {
		seen := map[int]bool{-1: true}
		for ci := range i.Clusters {
			n := 0
			for _, cpu := range i.Clusters[ci].CPUs {
				if cpu < len(ids) && !seen[ids[cpu]] {
					seen[ids[cpu]] = true
					n++
				}
			}
			set(&i.Clusters[ci], n)
		}
	}
	count(l1, func(c *Cluster, n int) { c.L1Count = n })
	count(l2, func(c *Cluster, n int) { c.L2Count = n })
	count(l3, func(c *Cluster, n int) { c.L3Count = n })
	for ci := range i.Clusters {
		c := &i.Clusters[ci]
		if len(c.CPUs) > 0 {
			if n := len(SharedWith(l2, c.CPUs[0])); n > 0 {
				c.CPUsPerL2 = n
			}
		}
	}
}

// SharedWith lists the CPUs that use the same cache as cpu, itself included;
// nil if that is unknown or it has none.
func SharedWith(ids []int, cpu int) []int {
	if cpu >= len(ids) || ids[cpu] < 0 {
		return nil
	}
	var out []int
	for other, id := range ids {
		if id == ids[cpu] {
			out = append(out, other)
		}
	}
	return out
}
