package hierarchy

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/kjkrol/hpastar/internal/astar"
	"github.com/kjkrol/hpastar/internal/dict"
	"github.com/kjkrol/hpastar/internal/testmap"
)

// a graph of states strewn unevenly, joined to their nearest, as a hierarchy of clusters of 8
// coordinates a side lays it out: steps over several coordinates, to clusters not beside their
// own, states sharing a coordinate, a ring no step crosses
func TestHierarchy_RoutesOnAnIrregularGraph(t *testing.T) {
	g := testmap.NewIrregular(17, 6000, 96, 96)
	gr := g.Graph()
	opts := []option{withClusterSide(8), withNear(16)}
	h := testHierarchy(gr, opts...)
	h.Build(math.MaxInt)
	if len(h.levels) != 2 {
		t.Fatalf("%d levels, want 2", len(h.levels))
	}
	most, longest, shared, leaps := 0, 0.0, 0, 0
	for s := range len(g.X) {
		most = max(most, len(g.Neighbours(s)))
		x, y, _ := g.Coords(s)
		shared = max(shared, len(g.States(x, y, nil)))
		for _, n := range g.Neighbours(s) {
			longest = max(longest, g.Euclid(s, int(n)))
		}
		if leapsFrom(g, h.Hierarchy, s) {
			leaps++
		}
	}
	if most > testmap.MaxDegree || most < 16 || longest < 8 || shared < 3 || leaps == 0 {
		t.Fatalf("at most %d neighbours, the longest step %.1f coordinates, %d states at most "+
			"at one, %d steps past the clusters beside their own; want up to %d neighbours, "+
			"at least 16 somewhere, steps past a cluster's side, a coordinate shared and a "+
			"cluster leapt over", most, longest, shared, leaps, testmap.MaxDegree)
	}

	pairs := g.Pairs(18, 150, 16, math.Inf(1))
	mean, worst := boundByAStar(t, len(g.X), h, gr, pairs, 1.15)

	exact := astar.New[int](gr.Heuristic, dict.NewIndexedSlice(len(g.X), testmap.Identity), 0)
	inside := g.Ringed()
	if inside < 0 {
		t.Fatal("no state within the ring")
	}
	unreached := 0
	for k, p := range g.Pairs(19, 300, 0, math.Inf(1)) {
		if k%10 == 0 {
			p[1] = inside
		}
		want := exact.SolveInto(nil, p[0], p[1], gr.Forward) != nil
		if got := h.own.Reaches(p[0], p[1]); got != want {
			t.Fatalf("reaches(%d, %d) %v, A* %v", p[0], p[1], got, want)
		}
		if !want {
			unreached++
		}
	}
	if unreached == 0 {
		t.Fatal("every pair reached; want the ring's inside unreached from outside")
	}

	var file bytes.Buffer
	if err := h.Save(&file); err != nil {
		t.Fatal(err)
	}
	loaded := New(gr, configOf(opts...))
	if err := loaded.Load(bytes.NewReader(file.Bytes())); err != nil {
		t.Fatal(err)
	}
	sameGraph(t, h.Hierarchy, loaded)
	var again bytes.Buffer
	if err := loaded.Save(&again); err != nil || !bytes.Equal(file.Bytes(), again.Bytes()) {
		t.Fatalf("the hierarchy loaded saves otherwise than the one it was loaded from: %v", err)
	}
	climb := loaded.NewClimb(gr.Forward, gr.Layout.Backward)
	da, db := make([]int, len(g.X)), make([]int, len(g.X))
	for _, p := range pairs {
		na, oka := h.own.find(p[0], p[1], da)
		nb, okb := climb.find(p[0], p[1], db)
		if oka != okb || !slices.Equal(da[:na], db[:nb]) {
			t.Fatalf("from %d to %d the hierarchy loaded climbs otherwise", p[0], p[1])
		}
	}

	// a state walled off whose steps reach past its cluster, and a share changed within one:
	// each built again as a hierarchy built over the graph changed from nothing
	for _, change := range []struct {
		pick  func(s int) bool
		share float32
	}{
		{func(s int) bool { return leapsFrom(g, h.Hierarchy, s) }, 0},
		{func(s int) bool { return !crossesFrom(g, h.Hierarchy, s) }, 0.5},
	} {
		s := -1
		for k := range len(g.X) {
			if g.Share[k] > 0 && change.pick(k) {
				s = k
				break
			}
		}
		if s < 0 {
			t.Fatal("no state to change")
		}
		g.Share[s] = change.share
		h.Stale(s)
		h.Build(math.MaxInt)
		fresh := testHierarchy(gr, opts...)
		fresh.Build(math.MaxInt)
		sameGraph(t, h.Hierarchy, fresh.Hierarchy)
	}
	t.Logf("%d states, at most %d neighbours, steps up to %.1f coordinates, %d at one at most, "+
		"%d stepping past the clusters beside theirs; levels %d, clusters %v, nodes %v; cost "+
		"ratio mean %.4f, worst %.4f; %d of 300 pairs unreached", len(g.X), most, longest,
		shared, leaps, len(h.levels), clustersByLevel(h.Hierarchy), nodesByLevel(h.Hierarchy),
		mean, worst, unreached)
}

// leapsFrom says whether a step of s's leads past the clusters beside its own
func leapsFrom(g *testmap.Irregular, h *Hierarchy[int], s int) bool {
	c, _ := h.cluster1(s)
	cols := int(h.levels[0].cols)
	for _, n := range g.Neighbours(s) {
		o, _ := h.cluster1(int(n))
		dx, dy := int(o)%cols-int(c)%cols, int(o)/cols-int(c)/cols
		if max(dx, -dx, dy, -dy) > 1 {
			return true
		}
	}
	return false
}

// crossesFrom says whether a step of s's leads out of its cluster
func crossesFrom(g *testmap.Irregular, h *Hierarchy[int], s int) bool {
	c, _ := h.cluster1(s)
	for _, n := range g.Neighbours(s) {
		if o, _ := h.cluster1(int(n)); o != c {
			return true
		}
	}
	return false
}
