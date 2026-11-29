package dashboard

import (
	"math"
	"testing"
	"time"
)

func TestVoyagerPositions(t *testing.T) {
	at := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	for i, want := range []float64{172.4, 144.6} {
		p, ok := vyAt(vyProbes[i].path, at)
		if !ok || math.Abs(vyLen(p)-want) > 0.3 {
			t.Errorf("%s at %.2f AU, want about %.1f", vyProbes[i].name, vyLen(p), want)
		}
	}
	if _, ok := vyAt(vy1Path, time.Date(1977, 9, 1, 0, 0, 0, 0, time.UTC)); ok {
		t.Error("Voyager 1 placed before launch")
	}
	// past the table it carries straight on
	p, _ := vyAt(vy1Path, time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC))
	if r := vyLen(p); r < 200 || r > 230 {
		t.Errorf("Voyager 1 in 2040 at %.1f AU", r)
	}
}

func TestVoyagerTourClock(t *testing.T) {
	now := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	ks := vtKnots(now)
	for i := 1; i < len(ks); i++ {
		if ks[i].real < ks[i-1].real || ks[i].sim.Before(ks[i-1].sim) {
			t.Fatalf("knot %d goes backwards", i)
		}
	}
	prev := time.Time{}
	for u := 0.0; u < ks[len(ks)-1].real; u += 0.1 {
		s, _, _ := vtSim(ks, u)
		if s.Before(prev) {
			t.Fatalf("replay runs backwards at %.1fs", u)
		}
		prev = s
	}
	if end := ks[len(ks)-1].real; end < 40 || end > 90 {
		t.Errorf("replay lasts %.0fs", end)
	}
	v, o := NewVoyager(), NewVoyagerTour()
	for _, s := range []float64{0, 5, 30, 80} {
		v.Frame(s, 0.08, now)
		o.Frame(s, 0.08, now)
	}
}
