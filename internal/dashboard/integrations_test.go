package dashboard

import (
	"context"
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/justynroberts/marquee/internal/feeds"
)

func TestIntegrationScreens(t *testing.T) {
	now := time.Date(2026, 12, 15, 17, 10, 0, 0, time.UTC)
	frame := func(name string, f func(t, dt float64, now time.Time) *image.RGBA, ready func() bool) {
		onlineFrame(t, name, func() *image.RGBA { return f(3, 0.08, now) }, ready)
	}
	d := NewDSN()
	d.fetch = func() ([]feeds.DSNSite, error) {
		l := []feeds.DSNLink{{Craft: "VGR1", Up: true, Down: true, Rate: 160, RTLT: 172000}}
		dishes := []feeds.DSNDish{{Name: "DSS14", Elevation: 90, Activity: "Upgrades"}, {Name: "DSS43", Elevation: 40, Links: l}, {Name: "DSS34", Elevation: 20, Links: []feeds.DSNLink{{Craft: "JWST"}}}}
		return []feeds.DSNSite{{Name: "Goldstone", Dishes: dishes}, {Name: "Madrid", Dishes: dishes}, {Name: "Canberra", Dishes: dishes}}, nil
	}
	frame("dsn", d.Frame, pollReady(&d.poll))

	a := NewAsteroids()
	a.fetch = func() ([]feeds.Asteroid, error) {
		return []feeds.Asteroid{{Name: "2026 OLD", At: now.Add(-time.Hour), AU: 0.01, KmS: 5, Metres: 10}, {Name: "2026 XY", At: now.Add(5 * time.Hour), AU: 0.0199, KmS: 16, Metres: 37}, {Name: "2018 FQ4", At: now.Add(50 * time.Hour), AU: 0.04, KmS: 9, Metres: 1400, Measured: true}}, nil
	}
	frame("asteroids", a.Frame, pollReady(&a.poll))

	sun := image.NewRGBA(image.Rect(0, 0, 512, 512))
	for i := range sun.Pix {
		sun.Pix[i] = 200
	}
	s := NewSunWatch()
	s.fetch = func() (*feeds.SolarNow, error) {
		n := &feeds.SolarNow{Wind: 612, Bt: 9, Bz: -7, HasMag: true, Spots: 3, Flares: []feeds.SolarFlare{{At: now, Class: "M1.4", WM2: 1.4e-5}}}
		for i := range 360 {
			n.XRay = append(n.XRay, feeds.Flux{At: now.Add(time.Duration(i-360) * time.Minute), WM2: 1e-7 * math.Exp(5*math.Exp(-math.Pow(float64(i-200)/30, 2)))})
		}
		return n, nil
	}
	s.pics = func() ([]feeds.SunView, error) {
		return []feeds.SunView{{Code: "0171", Label: "Corona", Image: sun}, {Code: "0304", Label: "Prominences", Image: sun}}, nil
	}
	frame("sunwatch", s.Frame, func() bool { return pollReady(&s.poll)() && pollReady(&s.sun)() })

	e := NewEarthPhoto()
	e.fetch = func() ([]feeds.EarthView, error) {
		return []feeds.EarthView{{At: now, Lat: -20, Lon: 130, Km: 1.4e6, Image: sun}, {At: now.Add(time.Hour), Lat: -20, Lon: 115, Km: 1.4e6, Image: sun}}, nil
	}
	frame("earth", e.Frame, pollReady(&e.poll))

	r := NewRadar(func() string { return "@51.5,-0.13|London" })
	rain := image.NewRGBA(image.Rect(0, 0, rdW, H))
	for y := 100; y < 160; y++ {
		for x := rdW / 2; x < rdW/2+60; x++ {
			rain.SetRGBA(x, y, color.RGBA{0, 120, 200, 255})
		}
	}
	r.fetch = func(lat, lon float64) ([]feeds.RadarFrame, error) {
		return []feeds.RadarFrame{{At: now, Image: rain}}, nil
	}
	frame("radar", r.Frame, func() bool { r.Frame(3, 0.08, now); return pollReady(&r.poll)() }) // the place comes first
	if km, dir, ok := radarNearest(rain, 1); !ok || dir != "north" || math.Abs(km-72) > 4 {
		t.Errorf("rain %.0f px %s, %v", km, dir, ok)
	}
	if _, _, ok := radarNearest(image.NewRGBA(rain.Bounds()), 1); ok {
		t.Error("rain in a dry sky")
	}

	g := NewAgile(func() string { return "B" })
	g.fetch = func(string) (*feeds.Agile, error) {
		ag := &feeds.Agile{Region: "B"}
		for i := range 60 {
			at := now.Truncate(30 * time.Minute).Add(time.Duration(i-5) * 30 * time.Minute)
			ag.Slots = append(ag.Slots, feeds.AgileSlot{From: at, To: at.Add(30 * time.Minute), Pence: 18 + 20*math.Sin(float64(i)/6)})
		}
		return ag, nil
	}
	frame("agile", g.Frame, pollReady(&g.poll))

	v := NewRiverLevels(func() string { return "@52.9,-1.2|Here" })
	v.fetch = func(lat, lon float64, n int) (*feeds.Rivers, error) {
		return &feeds.Rivers{Known: true, Gauges: []feeds.River{{Station: "Weir", River: "Trent", Level: 2.2, Low: 0.4, High: 1.9}, {Station: "Mill", River: "Erewash", Level: 0.3, Low: 0.2, High: 1}},
			Near: []feeds.FloodAlert{{Level: 2, Area: "Trent at the weir"}}, England: [4]int{0, 0, 3, 12}}, nil
	}
	frame("rivers", v.Frame, func() bool { v.Frame(3, 0.08, now); return pollReady(&v.poll)() })

	x := NewExploits()
	x.fetch = func() ([]feeds.Exploit, error) {
		var es []feeds.Exploit
		for i := range 40 {
			es = append(es, feeds.Exploit{CVE: "CVE-2026-1", Vendor: "Acme", Product: "Box", Name: "Acme Box Path Traversal Vulnerability", Added: now.AddDate(0, 0, -i*3), Ransomware: i == 1})
		}
		return es, nil
	}
	frame("exploits", x.Frame, pollReady(&x.poll))
	if got := exTitle(feeds.Exploit{Vendor: "Acme", Product: "Box", Name: "Acme Box Path Traversal Vulnerability"}); got != "Path Traversal" {
		t.Error(got)
	}

	p := NewRepoWatch(func() []string { return []string{"me"} })
	p.fetch = func([]string, int) (*feeds.Repos, error) {
		return &feeds.Repos{Owner: "me", Days: [14]int{-1, -1, 3, 9}, List: []feeds.Repo{{Name: "me/thing", Language: "Go", Stars: 1200, Open: 3, Pushed: now.Add(-time.Hour), CI: "failure"}, {Name: "me/other", Pushed: now.AddDate(0, 0, -5), CI: "success"}}}, nil
	}
	frame("repos", p.Frame, pollReady(&p.poll))

	w := NewWikiLive()
	w.stream = func(ctx context.Context, f func(feeds.WikiEdit)) error {
		for i, n := range []string{"Otter", "Long Eaton", "日本", "Voyager 1"} {
			f(feeds.WikiEdit{Title: n, Lang: "en", Delta: 400*i - 300, New: i == 3})
		}
		<-ctx.Done()
		return ctx.Err()
	}
	ready := func() bool { w.mu.Lock(); defer w.mu.Unlock(); return len(w.queue) >= 4 }
	onlineFrame(t, "wikilive", func() *image.RGBA { return w.Frame(3, 0.08, now) }, ready)
}

func TestAgileCheapest(t *testing.T) {
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	var s []feeds.AgileSlot
	for i, p := range []float64{1, 1, 30, 10, 12, 20} {
		f := at.Add(time.Duration(i) * 30 * time.Minute)
		s = append(s, feeds.AgileSlot{From: f, To: f.Add(30 * time.Minute), Pence: p})
	}
	// the cheapest hour of all has gone by
	from, _, mean, ok := agCheapest(s, 2, at.Add(65*time.Minute))
	if !ok || !from.Equal(at.Add(90*time.Minute)) || mean != 11 {
		t.Fatal(from, mean, ok)
	}
}

func TestCoastline(t *testing.T) {
	n := 0
	for _, l := range coastLines() {
		for _, p := range l {
			if math.Abs(p[0]) > 180.001 || math.Abs(p[1]) > 90.001 {
				t.Fatalf("off the map: %v", p)
			}
			n++
		}
	}
	if n < 40000 {
		t.Fatalf("%d points", n)
	}
}

func TestParseRepos(t *testing.T) {
	names, bad := ParseRepos("# mine\nhttps://github.com/golang/go\noctocat\nnot a repo\n../etc/passwd\n")
	if len(names) != 2 || names[0] != "golang/go" || len(bad) != 2 {
		t.Fatal(names, bad)
	}
}
