package testmap

import (
	"cmp"
	"math"
	"slices"

	"github.com/kjkrol/hpastar/graph"
)

// Irregular is a graph of states scattered unevenly over a plane of W × H coordinates, dense in
// patches and sparse between them, several states sharing a coordinate: each joined both ways to
// its nearest, up to MaxDegree, some steps reaching over several coordinates, none crossing a
// wall; a step costs its length over the Share of the state it enters, 0 a state no step enters.
type Irregular struct {
	W, H  int
	X, Y  []float64
	Share []float32
	// a state's neighbours, from first[s] to first[s+1] in near
	first []int32
	near  []int32
	// the states by the coordinate they lie at, row by row, from at[i] to at[i+1] in placed
	at     []int32
	placed []int32
	walls  [][4]float64
}

// MaxDegree is the most neighbours a state of an Irregular has.
const MaxDegree = 32

// NewIrregular is an irregular graph of n states over w × h coordinates from seed: half of them
// in patches a few coordinates across, the rest strewn over the whole plane; each joined to its
// 3 to 8 nearest, one in fifty to 20 to 31 of them, and one in thirty besides to a state 10 to
// 16 coordinates off; the steps crossing walls, short lines and a ring round a square of side
// 12, dropped, so that the inside of the ring reaches nothing outside.
func NewIrregular(seed uint64, n, w, h int) *Irregular {
	rnd := Splitmix(seed)
	g := &Irregular{W: w, H: h, X: make([]float64, n), Y: make([]float64, n),
		Share: make([]float32, n)}
	type patch struct{ x, y, r float64 }
	patches := make([]patch, max(n/400, 1))
	for i := range patches {
		patches[i] = patch{rnd() * float64(w), rnd() * float64(h), 1 + 3*rnd()}
	}
	clamp := func(v float64, hi int) float64 { return math.Min(math.Max(v, 0), float64(hi)-1e-9) }
	for s := range n {
		if s%2 == 0 {
			p := patches[int(rnd()*float64(len(patches)))]
			// Box and Muller's normal pair, the first of it
			r, a := math.Sqrt(-2*math.Log(1-rnd())), 2*math.Pi*rnd()
			g.X[s], g.Y[s] = clamp(p.x+p.r*r*math.Cos(a), w), clamp(p.y+p.r*r*math.Sin(a), h)
		} else {
			g.X[s], g.Y[s] = rnd()*float64(w), rnd()*float64(h)
		}
		g.Share[s] = float32(0.13 + 0.87*rnd())
	}
	g.place()
	for range max(w*h/2000, 1) {
		x, y, a := rnd()*float64(w), rnd()*float64(h), rnd()*math.Pi
		l := 4 + 8*rnd()
		g.walls = append(g.walls, [4]float64{x, y, x + l*math.Cos(a), y + l*math.Sin(a)})
	}
	x0, y0 := float64(w)/4, float64(h)/4
	for _, e := range [4][4]float64{{0, 0, 12, 0}, {12, 0, 12, 12}, {12, 12, 0, 12},
		{0, 12, 0, 0}} {
		g.walls = append(g.walls, [4]float64{x0 + e[0], y0 + e[1], x0 + e[2], y0 + e[3]})
	}
	g.join(rnd)
	return g
}

// place lists the states by their coordinates, counted into each coordinate first
func (g *Irregular) place() {
	g.at = make([]int32, g.W*g.H+1)
	for s := range g.X {
		x, y, _ := g.Coords(s)
		g.at[y*g.W+x+1]++
	}
	for i := 1; i < len(g.at); i++ {
		g.at[i] += g.at[i-1]
	}
	g.placed = make([]int32, len(g.X))
	fill := append([]int32(nil), g.at[:len(g.at)-1]...)
	for s := range g.X {
		x, y, _ := g.Coords(s)
		g.placed[fill[y*g.W+x]] = int32(s)
		fill[y*g.W+x]++
	}
}

// a state found round another and how far off
type found struct {
	s int32
	d float64
}

// round appends the states within r coordinates of s, but s, the nearest first and of two
// alike the lower
func (g *Irregular) round(s, r int, dst []found) []found {
	cx, cy, _ := g.Coords(s)
	for y := max(cy-r, 0); y <= min(cy+r, g.H-1); y++ {
		for x := max(cx-r, 0); x <= min(cx+r, g.W-1); x++ {
			for _, o := range g.placed[g.at[y*g.W+x]:g.at[y*g.W+x+1]] {
				if d := g.dist(s, int(o)); int(o) != s && d <= float64(r) {
					dst = append(dst, found{o, d})
				}
			}
		}
	}
	slices.SortFunc(dst, func(a, b found) int {
		return cmp.Or(cmp.Compare(a.d, b.d), cmp.Compare(a.s, b.s))
	})
	return dst
}

// join gives each state its neighbours, both ways, past a wall none, and none past MaxDegree
func (g *Irregular) join(rnd func() float64) {
	const reach, far = 12, 16
	n := len(g.X)
	nears := make([][]int32, n)
	link := func(a, b int32) bool {
		if slices.Contains(nears[a], b) || len(nears[a]) >= MaxDegree ||
			len(nears[b]) >= MaxDegree || g.walled(int(a), int(b)) {
			return false
		}
		nears[a], nears[b] = append(nears[a], b), append(nears[b], a)
		return true
	}
	var cands []found
	for s := range n {
		want := 3 + int(6*rnd())
		if rnd() < 0.02 {
			want = 20 + int(12*rnd())
		}
		// within r of s lies every state within r; r grows till twice as many as wanted are
		for r := 1; ; r = min(2*r, reach) {
			if cands = g.round(s, r, cands[:0]); len(cands) >= 2*want || r == reach {
				break
			}
		}
		for _, c := range cands {
			if len(nears[s]) >= want {
				break
			}
			link(int32(s), c.s)
		}
	}
	for s := range n {
		if rnd() >= 1.0/30 {
			continue
		}
		cands = g.round(s, far, cands[:0])
		lo, _ := slices.BinarySearchFunc(cands, 10.0, func(c found, d float64) int {
			return cmp.Compare(c.d, d)
		})
		if lo < len(cands) {
			link(int32(s), cands[lo+int(rnd()*float64(len(cands)-lo))].s)
		}
	}
	g.first = make([]int32, n+1)
	for s := range n {
		g.first[s+1] = g.first[s] + int32(len(nears[s]))
		g.near = append(g.near, nears[s]...)
	}
}

// walled says whether the step between a and b crosses a wall
func (g *Irregular) walled(a, b int) bool {
	cross := func(ax, ay, bx, by, cx, cy float64) float64 {
		return (bx-ax)*(cy-ay) - (by-ay)*(cx-ax)
	}
	for _, w := range g.walls {
		d1 := cross(w[0], w[1], w[2], w[3], g.X[a], g.Y[a])
		d2 := cross(w[0], w[1], w[2], w[3], g.X[b], g.Y[b])
		d3 := cross(g.X[a], g.Y[a], g.X[b], g.Y[b], w[0], w[1])
		d4 := cross(g.X[a], g.Y[a], g.X[b], g.Y[b], w[2], w[3])
		if (d1 > 0) != (d2 > 0) && (d3 > 0) != (d4 > 0) {
			return true
		}
	}
	return false
}

func (g *Irregular) dist(a, b int) float64 { return math.Hypot(g.X[a]-g.X[b], g.Y[a]-g.Y[b]) }

// Neighbours are the states s is joined to, both ways.
func (g *Irregular) Neighbours(s int) []int32 { return g.near[g.first[s]:g.first[s+1]] }

// Coords is the coordinate s lies at; false for no state of the graph.
func (g *Irregular) Coords(s int) (x, y int, ok bool) {
	if s < 0 || s >= len(g.X) {
		return 0, 0, false
	}
	return int(g.X[s]), int(g.Y[s]), true
}

// States appends the states at x, y but those no step enters.
func (g *Irregular) States(x, y int, buf []int) []int {
	if x < 0 || y < 0 || x >= g.W || y >= g.H {
		return buf
	}
	for _, s := range g.placed[g.at[y*g.W+x]:g.at[y*g.W+x+1]] {
		if g.Share[s] > 0 {
			buf = append(buf, int(s))
		}
	}
	return buf
}

// Forward is the graph's transitions: a step to each neighbour, priced by its length over the
// share of the neighbour, none into one of share 0.
func (g *Irregular) Forward(from, _ int, buf []graph.Transition[int]) []graph.Transition[int] {
	buf = buf[:0]
	for _, n := range g.Neighbours(from) {
		if g.Share[n] > 0 {
			buf = append(buf, graph.Transition[int]{To: int(n),
				Cost: g.dist(from, int(n)) / float64(g.Share[n])})
		}
	}
	return buf
}

// Backward is Forward seen from the destination.
func (g *Irregular) Backward(to, _ int, buf []graph.Transition[int]) []graph.Transition[int] {
	buf = buf[:0]
	if g.Share[to] == 0 {
		return buf
	}
	for _, n := range g.Neighbours(to) {
		buf = append(buf, graph.Transition[int]{To: int(n),
			Cost: g.dist(int(n), to) / float64(g.Share[to])})
	}
	return buf
}

// Euclid is the straight distance between two states, which never overestimates: no step costs
// less than its length.
func (g *Irregular) Euclid(a, b int) float64 { return g.dist(a, b) }

// Graph is the irregular graph laid out in its plane.
func (g *Irregular) Graph() graph.Implicit[int] {
	return graph.Implicit[int]{Forward: g.Forward, Heuristic: g.Euclid, Index: Identity,
		Of: Identity, Size: len(g.X), Layout: &graph.Layout[int]{Coords: g.Coords, At: g.States,
			Width: g.W, Height: g.H, Backward: g.Backward}}
}

// Pairs are n pairs of states no step is refused into, drawn from seed, lo to hi apart.
func (g *Irregular) Pairs(seed uint64, n int, lo, hi float64) [][2]int {
	rnd := Splitmix(seed)
	var pairs [][2]int
	for len(pairs) < n {
		a, b := int(rnd()*float64(len(g.X))), int(rnd()*float64(len(g.X)))
		if d := g.dist(a, b); g.Share[a] > 0 && g.Share[b] > 0 && d >= lo && d <= hi {
			pairs = append(pairs, [2]int{a, b})
		}
	}
	return pairs
}

// Ringed is a state within the ring of walls, which reaches nothing outside it.
func (g *Irregular) Ringed() int {
	x0, y0 := float64(g.W)/4, float64(g.H)/4
	for s := range g.X {
		if g.X[s] > x0+1 && g.X[s] < x0+11 && g.Y[s] > y0+1 && g.Y[s] < y0+11 &&
			g.Share[s] > 0 {
			return s
		}
	}
	return -1
}
