package darwin

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// PerfLevel is one entry of the hw.perflevelN sysctl family: a class of
// identical cores. Level 0 is the fastest.
type PerfLevel struct {
	Name         string
	LogicalCPUs  int
	PhysicalCPUs int
	L1I, L1D, L2 uint64
	CPUsPerL2    int
	SharesL2     uint64 // bitmap of the other levels that share this one's L2
}

// BuildTopology groups logical CPUs into clusters.
//
// Two independent kernel sources must be reconciled:
//
//   - hw.perflevelN sysctls describe each *class* of core (name, count, cache
//     sizes), ordered fastest first — but say nothing about which CPU numbers
//     belong to which class.
//   - The IODeviceTree publishes a "cluster-type" letter for every logical
//     CPU ('E', 'P', 'M', ...) — but no human-readable name or cache data.
//
// Letter groups are matched to perf levels: 'E' to a level named
// "Efficiency", then by unique core count, then by order. When the device
// tree is unavailable, CPUs are assumed to be numbered slowest-first, which
// is how Apple Silicon enumerates them.
func BuildTopology(ncpu int, levels []PerfLevel, types []byte) ([]metrics.Cluster, []int) {
	cpuCluster := make([]int, ncpu)

	if len(levels) == 0 {
		c := metrics.Cluster{Name: "CPU", Short: "C"}
		for i := 0; i < ncpu; i++ {
			c.CPUs = append(c.CPUs, i)
		}
		return []metrics.Cluster{c}, cpuCluster
	}

	clusters := make([]metrics.Cluster, len(levels))
	for i, l := range levels {
		name := l.Name
		if name == "" {
			name = fmt.Sprintf("Level %d", i)
		}
		clusters[i] = metrics.Cluster{
			Name: name, Short: strings.ToUpper(name[:1]),
			L1I: l.L1I, L1D: l.L1D, L2: l.L2, CPUsPerL2: l.CPUsPerL2,
		}
	}

	assign := func(cpu, cluster int) {
		cpuCluster[cpu] = cluster
		clusters[cluster].CPUs = append(clusters[cluster].CPUs, cpu)
	}

	if len(types) != ncpu {
		// Fallback: contiguous blocks, slowest level at CPU 0.
		cpu := 0
		for li := len(levels) - 1; li >= 0; li-- {
			for k := 0; k < levels[li].LogicalCPUs && cpu < ncpu; k++ {
				assign(cpu, li)
				cpu++
			}
		}
		for ; cpu < ncpu; cpu++ {
			assign(cpu, 0)
		}
		return clusters, cpuCluster
	}

	// Group CPUs by cluster-type letter, preserving first-appearance order.
	type group struct {
		letter byte
		cpus   []int
		level  int
	}
	var groups []*group
	byLetter := map[byte]*group{}
	for cpu, t := range types {
		g, ok := byLetter[t]
		if !ok {
			g = &group{letter: t, level: -1}
			byLetter[t] = g
			groups = append(groups, g)
		}
		g.cpus = append(g.cpus, cpu)
	}

	taken := make([]bool, len(levels))
	take := func(g *group, li int) { g.level = li; taken[li] = true }

	// 1. Efficiency cores are tagged 'E' everywhere.
	if g, ok := byLetter['E']; ok {
		for li, l := range levels {
			if !taken[li] && strings.EqualFold(l.Name, "Efficiency") {
				take(g, li)
				break
			}
		}
	}
	// 2. Match by core count when exactly one free level has that count.
	for _, g := range groups {
		if g.level >= 0 {
			continue
		}
		match := -1
		for li, l := range levels {
			if !taken[li] && l.LogicalCPUs == len(g.cpus) {
				if match >= 0 {
					match = -2 // ambiguous
					break
				}
				match = li
			}
		}
		if match >= 0 {
			take(g, match)
		}
	}
	// 3. Whatever is left: slowest free level to earliest group.
	for _, g := range groups {
		if g.level >= 0 {
			continue
		}
		for li := len(levels) - 1; li >= 0; li-- {
			if !taken[li] {
				take(g, li)
				break
			}
		}
	}

	for _, g := range groups {
		li := g.level
		if li < 0 { // more letter groups than perf levels
			clusters = append(clusters, metrics.Cluster{
				Name: fmt.Sprintf("Cluster %c", g.letter), Short: string(g.letter),
			})
			li = len(clusters) - 1
		}
		for _, cpu := range g.cpus {
			assign(cpu, li)
		}
	}

	// Drop levels that ended up with no CPUs, remapping indices.
	kept := clusters[:0]
	remap := make([]int, len(clusters))
	for i, c := range clusters {
		if len(c.CPUs) == 0 {
			remap[i] = -1
			continue
		}
		remap[i] = len(kept)
		kept = append(kept, c)
	}
	for cpu := range cpuCluster {
		cpuCluster[cpu] = remap[cpuCluster[cpu]]
	}
	return kept, cpuCluster
}

// CacheIDs works out which L1 and L2 each logical CPU uses (see
// metrics.SystemInfo.SetCaches). A perf level is a class of core, not a cache
// domain: on some chips two levels sit in one physical cluster and share its
// L2, and on others one level spans two clusters.
//
// physical is the device tree's cluster number for each CPU, which settles
// it. Without it (Intel Macs), or if it puts more cores of a level on one L2
// than the kernel says share one, each level's CPUs are taken in blocks of
// cpusperl2, and levels joined by sharesl2 use the same blocks.
func CacheIDs(clusters []metrics.Cluster, cpuCluster []int, levels []PerfLevel, physical []int) (l1, l2 []int) {
	ncpu := len(cpuCluster)
	levelOf := map[string]int{} // BuildTopology may drop levels, so go by name
	for li, l := range levels {
		levelOf[l.Name] = li
	}
	l1, l2 = make([]int, ncpu), make([]int, ncpu)
	useTree := len(physical) == ncpu
	perTree := map[[2]int]int{}
	nextL1 := 0
	for ci, c := range clusters {
		li, ok := levelOf[c.Name]
		if !ok || levels[li].CPUsPerL2 == 0 || levels[li].PhysicalCPUs == 0 {
			return nil, nil
		}
		l := levels[li]
		smt := max(1, l.LogicalCPUs/l.PhysicalCPUs)
		owner := li // the lowest level that shares this L2
		for o := range levels {
			if o < owner && l.SharesL2&(1<<o) != 0 {
				owner = o
			}
		}
		for k, cpu := range c.CPUs {
			l1[cpu] = nextL1 + k/smt
			l2[cpu] = owner*ncpu + k/l.CPUsPerL2
			if useTree {
				key := [2]int{ci, physical[cpu]}
				perTree[key]++
				useTree = physical[cpu] >= 0 && perTree[key] <= l.CPUsPerL2
			}
		}
		nextL1 += (len(c.CPUs) + smt - 1) / smt
	}
	if useTree {
		copy(l2, physical)
	}
	return l1, l2
}

// ParseProcArgs decodes the KERN_PROCARGS2 sysctl buffer:
//
//	int32 argc | exec_path \0 | \0 padding... | argv[0] \0 ... argv[argc-1] \0 | envp...
func ParseProcArgs(raw []byte) []string {
	if len(raw) < 4 {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(raw[:4]))
	if argc <= 0 || argc > 1<<16 {
		return nil
	}
	rest := raw[4:]
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil
	}
	rest = rest[i:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	args := make([]string, 0, argc)
	for len(args) < argc && len(rest) > 0 {
		j := bytes.IndexByte(rest, 0)
		if j < 0 {
			args = append(args, string(rest))
			break
		}
		args = append(args, string(rest[:j]))
		rest = rest[j+1:]
	}
	return args
}
