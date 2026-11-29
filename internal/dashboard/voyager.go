package dashboard

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"
)

// The two Voyagers: where they are now, from JPL's ephemeris (voyagerdata.go), and the grand
// tour that got them there.

const (
	auKm     = 149597870.7
	lightKmS = 299792.458
)

// vySeg is a run of heliocentric ecliptic positions (AU), one every step days from Julian day jd0.
type vySeg struct {
	jd0, step float64
	xyz       []float32
}

type vyProbe struct {
	name   string
	short  string
	c      color.RGBA
	launch time.Time
	path   []vySeg
	// heliopause crossing and planet flybys, for the board's track
	marks []vyMark
}

type vyMark struct {
	au    float64
	label string
}

var vyProbes = []vyProbe{
	{"VOYAGER 1", "V1", cyan, time.Date(1977, 9, 5, 12, 56, 0, 0, time.UTC), vy1Path,
		[]vyMark{{5.2, "1979"}, {9.5, "1980"}, {121.6, "2012"}}},
	{"VOYAGER 2", "V2", amber, time.Date(1977, 8, 20, 14, 29, 0, 0, time.UTC), vy2Path,
		[]vyMark{{5.2, "1979"}, {9.6, "1981"}, {19.2, "1986"}, {30.1, "1989"}, {119.0, "2018"}}},
}

func julian(t time.Time) float64 { return float64(t.UnixNano())/86400e9 + 2440587.5 }

// vyAt is the probe's heliocentric position (AU) at t, nil before launch. Past the end of the
// table it carries on in a straight line, which is what a Voyager does.
func vyAt(path []vySeg, t time.Time) ([3]float64, bool) {
	jd := julian(t)
	if jd < path[0].jd0 {
		return [3]float64{}, false
	}
	row := func(s vySeg, i int) [3]float64 {
		return [3]float64{float64(s.xyz[3*i]), float64(s.xyz[3*i+1]), float64(s.xyz[3*i+2])}
	}
	for k, s := range path {
		n := len(s.xyz) / 3
		end := s.jd0 + float64(n-1)*s.step
		if jd > end && k < len(path)-1 {
			continue
		}
		f := (jd - s.jd0) / s.step
		i := min(max(int(f), 0), n-2)
		a, b := row(s, i), row(s, i+1)
		u := f - float64(i)
		return [3]float64{a[0] + (b[0]-a[0])*u, a[1] + (b[1]-a[1])*u, a[2] + (b[2]-a[2])*u}, true
	}
	return [3]float64{}, false
}

func vyLen(p [3]float64) float64 { return math.Sqrt(p[0]*p[0] + p[1]*p[1] + p[2]*p[2]) }

// vyLight is a light time as 23H 58M 41S.
func vyLight(au float64) string {
	s := int(au * auKm / lightKmS)
	return fmt.Sprintf("%dH %02dM %02dS", s/3600, s/60%60, s%60)
}

// vyAge is the time since launch as 49 YEARS 2 MONTHS.
func vyAge(from, now time.Time) string {
	m := (now.Year()-from.Year())*12 + int(now.Month()-from.Month())
	if now.Day() < from.Day() {
		m--
	}
	return fmt.Sprintf("%d YEARS %d MONTHS", m/12, m%12)
}

var vyFacts = []string{
	"Each carries a Golden Record: greetings in 55 languages, whale song, a heartbeat, Bach, Chuck Berry and 115 pictures of Earth.",
	"The planets lined up for a grand tour of all four giants only once every 175 years. Voyager 2 is still the only visitor to Uranus and Neptune.",
	"Their radios transmit with about 23 watts, roughly a fridge bulb. By the time the signal reaches Earth it is a billionth of a billionth of that.",
	"Voyager 1 sends its science home at 160 bits a second, slower than the first dial-up modems.",
	"Each Voyager has about 69 kilobytes of memory and recorded its pictures on an eight-track digital tape.",
	"Power comes from decaying plutonium and falls by about four watts a year, so instruments are switched off one by one to keep them talking.",
	"Voyager 2 is so far below the plane of the planets that only one dish on Earth can command it: DSS-43 in Canberra.",
	"On Valentine's Day 1990 Voyager 1 turned round and photographed Earth from 6 billion km: the Pale Blue Dot, less than a pixel wide.",
	"Voyager 2 launched first, on 20 August 1977. Voyager 1 left 16 days later on a faster path and overtook it within months.",
	"Voyager 1 has been the most distant human-made object since February 1998, when it passed Pioneer 10.",
	"In about 40,000 years Voyager 1 will drift within 1.6 light-years of the star Gliese 445, and Voyager 2 near Ross 248.",
	"In 2024 engineers moved Voyager 1's flight software around a failed memory chip from 24 billion km away, and it started making sense again.",
	"Voyager 1 left the Sun's bubble, the heliosphere, on 25 August 2012. Voyager 2 followed on 5 November 2018.",
}

// ---------------------------------------------------------------- the board

// Voyager is the two probes now: how far from the Sun and from us, how long their signal takes,
// and both on one logarithmic road out from the Sun past the planets and the heliopause.
type Voyager struct {
	cache frameCache
	pos   [2][3]float64
	vel   [2]float64 // km/s from the Sun
	earth [3]float64
	at    string
}

func NewVoyager() *Voyager { return &Voyager{} }

const (
	vyX0, vyX1     = 760.0, 1872.0 // the road
	vyAU0, vyAU1   = 0.3, 260.0
	vyRoadTop      = 92
	vyRoadBot      = 336
	vyFactY        = 384
	vyColumnRightX = 700
)

func vyRoadX(au float64) float64 {
	k := (math.Log10(au) - math.Log10(vyAU0)) / (math.Log10(vyAU1) - math.Log10(vyAU0))
	return vyX0 + k*(vyX1-vyX0)
}

func vyRoadY(i int) float64 { return []float64{172, 266}[i] }

func (v *Voyager) update(now time.Time) {
	key := now.Format("2006-01-02 15:04")
	if key == v.at {
		return
	}
	v.at = key
	v.earth = orrPlanets[orrEarth].Position(now)
	for i, p := range vyProbes {
		a, _ := vyAt(p.path, now)
		b, _ := vyAt(p.path, now.Add(24*time.Hour))
		v.pos[i] = a
		v.vel[i] = (vyLen(b) - vyLen(a)) * auKm / 86400
	}
}

func (v *Voyager) Frame(t, dt float64, now time.Time) *image.RGBA {
	v.update(now)
	img := v.cache.get(v.at, func(img *image.RGBA) { v.base(img, now) })

	for i, p := range vyProbes {
		// the distance from the Sun, counting up as it goes
		au := vyLen(v.pos[i]) + v.vel[i]*float64(now.Second())/auKm
		y := 96 + i*152
		km := int64(au * auKm)
		text(img, pad, y, commas(km)+" KM", 46, txt)

		// the probe on the road, with a signal running out to it from Earth
		x, ry := vyRoadX(vyLen(v.pos[i])), vyRoadY(i)
		ex := vyRoadX(1)
		period := 5.0
		u := math.Mod(t+float64(i)*period/2, period) / period
		sx := ex + (x-ex)*u
		for k := 0; k < 26; k++ { // a short comet of light
			kx := sx - float64(k)*3
			if kx < ex {
				break
			}
			disc(img, kx, ry, 3.2-float64(k)*0.1, mix(bg, p.c, 1-float64(k)/26))
		}
		pulse := 0.5 + 0.5*math.Sin(t*2.4+float64(i))
		disc(img, x, ry, 16+4*pulse, mix(bg, p.c, 0.16))
		disc(img, x, ry, 10, mix(bg, p.c, 0.45))
		disc(img, x, ry, 6, mix(p.c, color.RGBA{255, 255, 255, 255}, 0.5))
	}

	// a fact a while, then the next
	n := int(t / 10)
	f := vyFacts[n%len(vyFacts)]
	k := clamp01(math.Min(math.Mod(t, 10)/0.4, (10-math.Mod(t, 10))/0.4))
	rect(img, pad, vyFactY, W-pad, H-1, bg)
	lines := wrap(f, 22, float64(W-2*pad-180), 2)
	text(img, pad, vyFactY+2, "DID YOU KNOW", 16, mix(bg, txt3, k))
	for j, l := range lines {
		text(img, pad+180, vyFactY+j*30, l, 22, mix(bg, txt2, k))
	}
	return img
}

func (v *Voyager) base(img *image.RGBA, now time.Time) {
	head(img, pad, pad-4, "the voyagers  "+now.Format("2 Jan 2006"), 640)

	for i, p := range vyProbes {
		y := 66 + i*152
		r := vyLen(v.pos[i])
		er := orrDist(v.earth, v.pos[i])
		w := text(img, pad, y, p.name, 22, p.c)
		text(img, pad+w+16, y+4, "OUT "+vyAge(p.launch, now), 16, txt3)
		text(img, pad, y+84, fmt.Sprintf("FROM THE SUN  %.2f AU  %.1f KM/S", r, v.vel[i]), 18, txt2)
		sig := "SIGNAL FROM EARTH  " + vyLight(er)
		w = text(img, pad, y+108, sig, 18, txt2)
		if er*auKm/lightKmS >= 86400 {
			text(img, pad+w+14, y+108, "OVER A LIGHT-DAY", 18, p.c)
		}
	}
	vrule(img, vyColumnRightX)

	// the bands along the road
	shade := func(a, b float64, c color.RGBA, k float64) {
		rect(img, int(vyRoadX(a)), vyRoadTop, int(vyRoadX(b)), vyRoadBot, mix(bg, c, k))
	}
	shade(30, 50, txt3, 0.10)
	shade(90, 121, violet, 0.14)
	shade(121, vyAU1, violet, 0.07)
	text(img, vyRoadX(31), vyRoadBot-22, "KUIPER BELT", 14, txt3)
	hx := vyRoadX(121)
	wideLine(img, int(hx), vyRoadTop, int(hx), vyRoadBot, mix(bg, violet, 0.6), 1)
	text(img, hx-4-measure("HELIOSHEATH", 14), vyRoadBot-40, "HELIOSHEATH", 14, mix(bg, violet, 0.9))
	text(img, hx+4, vyRoadBot-22, "INTERSTELLAR", 14, mix(bg, violet, 0.9))

	// the planets as posts
	for _, p := range orrPlanets {
		x := vyRoadX(p.el[0])
		wideLine(img, int(x), vyRoadTop+12, int(x), vyRoadBot, mix(bg, p.c, 0.28), 1)
		disc(img, x, vyRoadTop, math.Max(3, p.size*0.55), p.c)
	}
	// names, alternating rows where the inner planets crowd
	for i, p := range orrPlanets {
		name := p.name[:1] + strings.ToLower(p.name[1:])
		x := vyRoadX(p.el[0]) - measure(name, 15)/2
		y := vyRoadTop - 30
		if i%2 == 1 && i < 4 {
			y -= 18
		}
		text(img, x, y, name, 15, txt3)
	}
	// one light-day, dashed
	ld := lightKmS * 86400 / auKm
	lx := int(vyRoadX(ld))
	for y := vyRoadTop - 4; y < vyRoadBot; y += 10 {
		wideLine(img, lx, y, lx, y+5, txt3, 1)
	}
	text(img, float64(lx)-measure("1 LIGHT-DAY", 14)/2, vyRoadTop-30, "1 LIGHT-DAY", 14, txt2)

	// scale
	for _, a := range []float64{1, 10, 100} {
		x := vyRoadX(a)
		wideLine(img, int(x), vyRoadBot, int(x), vyRoadBot+6, txt3, 1)
		s := fmt.Sprintf("%g AU", a)
		text(img, x-measure(s, 14)/2, vyRoadBot+8, s, 14, txt3)
	}

	// each probe's road so far, with where it met each planet and crossed into interstellar space
	for i, p := range vyProbes {
		y := vyRoadY(i)
		x0, x1 := vyRoadX(1), vyRoadX(vyLen(v.pos[i]))
		wideLine(img, int(x0), int(y), int(x1), int(y), mix(bg, p.c, 0.55), 3)
		for _, m := range p.marks {
			x := vyRoadX(m.au)
			disc(img, x, y, 4, p.c)
			text(img, x-measure(m.label, 14)/2, int(y)+10, m.label, 14, mix(bg, p.c, 0.85))
		}
		text(img, vyRoadX(1)-measure(p.short, 16)-12, int(y)-9, p.short, 16, p.c)
	}
}

// ---------------------------------------------------------------- the grand tour

// VoyagerTour replays 1977 to now seen from above the Sun: both probes leaving Earth, swinging
// round the giant planets and heading out past the heliopause, the planets turning as the years
// go by and each encounter captioned as it happens.
type VoyagerTour struct {
	cache  frameCache
	orbits [][][2]float64
	stars  [][3]float64
	now    time.Time
}

func NewVoyagerTour() *VoyagerTour {
	o := &VoyagerTour{}
	for _, p := range orrPlanets {
		var pts [][2]float64
		for i := 0; i <= 200; i++ {
			x, y := vtXY(p.at(1990, float64(i)/200*360))
			pts = append(pts, [2]float64{x, y})
		}
		o.orbits = append(o.orbits, pts)
	}
	s := uint32(7)
	rnd := func() float64 { s = s*1664525 + 1013904223; return float64(s>>8) / (1 << 24) }
	for range 260 {
		o.stars = append(o.stars, [3]float64{rnd() * W, rnd() * H, rnd()})
	}
	return o
}

const (
	vtSX, vtSY = 330.0, 236.0 // the Sun on screen
	vtKX, vtKY = 1480.0, 560.0
	vtMax      = 180.0 // AU at full scale
	vtTurn     = 274.0 // degrees: the probes' heading, turned to point right
)

// vtXY projects a heliocentric point from above, radius square-rooted so the inner planets and
// the heliopause both fit.
func vtXY(p [3]float64) (float64, float64) {
	r := math.Hypot(p[0], p[1])
	a := math.Atan2(p[1], p[0]) - vtTurn*math.Pi/180
	s := math.Sqrt(r / vtMax)
	return vtSX + s*vtKX*math.Cos(a), vtSY - s*vtKY*math.Sin(a)
}

type vtEvent struct {
	at    time.Time
	probe int // 0, 1, or -1 for both
	what  string
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }

var vtEvents = []vtEvent{
	{day(1977, 8, 20), 1, "Voyager 2 lifts off from Cape Canaveral on a Titan IIIE"},
	{day(1977, 9, 5), 0, "Voyager 1 follows, on a faster road"},
	{day(1979, 3, 5), 0, "Voyager 1 at Jupiter: volcanoes erupting on Io, the first seen beyond Earth"},
	{day(1979, 7, 9), 1, "Voyager 2 at Jupiter: Europa's cracked ice shell"},
	{day(1980, 11, 12), 0, "Voyager 1 at Saturn: close past Titan, then flung up and out of the planets' plane"},
	{day(1981, 8, 25), 1, "Voyager 2 at Saturn, bent on towards Uranus"},
	{day(1986, 1, 24), 1, "Voyager 2 at Uranus: the first and still the only visit"},
	{day(1989, 8, 25), 1, "Voyager 2 at Neptune: the Great Dark Spot, and geysers on Triton"},
	{day(1990, 2, 14), 0, "Voyager 1 turns round for the Pale Blue Dot, 6 billion km out"},
	{day(1998, 2, 17), 0, "Voyager 1 passes Pioneer 10: the farthest anything made by people has gone"},
	{day(2004, 12, 16), 0, "Voyager 1 crosses the termination shock, where the solar wind slows"},
	{day(2007, 8, 30), 1, "Voyager 2 crosses the termination shock"},
	{day(2012, 8, 25), 0, "Voyager 1 leaves the heliosphere: interstellar space"},
	{day(2018, 11, 5), 1, "Voyager 2 enters interstellar space too"},
	{day(2024, 4, 20), 0, "Voyager 1 talks sense again after a memory chip failed, fixed from 24 billion km"},
}

// The replay's clock runs from knot to knot: it slows to a crawl round each encounter so the
// probe can be seen at the planet, takes longer over the long gaps (by the square root, so the
// cruise doesn't drag), then holds on today.
const (
	vtDwell = 2.2 // seconds at each encounter
	vtHold  = 8.0
)

var vtStart = day(1977, 8, 14)

type vtKnot struct {
	sim  time.Time
	real float64 // replay second it is reached
	ev   int     // the encounter this knot opens, or -1
}

func vtKnots(now time.Time) []vtKnot {
	ks := []vtKnot{{vtStart, 0, -1}}
	add := func(t time.Time, dur float64, ev int) {
		last := ks[len(ks)-1]
		if t.Before(last.sim) {
			t = last.sim
		}
		ks = append(ks, vtKnot{t, last.real + dur, ev})
	}
	for i, e := range vtEvents {
		from := e.at.Add(-6 * 24 * time.Hour)
		gap := from.Sub(ks[len(ks)-1].sim).Hours() / 24 / 365.25
		add(from, 0.3+1.1*math.Sqrt(math.Max(gap, 0)), i)
		add(e.at.Add(10*24*time.Hour), vtDwell, -1)
	}
	gap := now.Sub(ks[len(ks)-1].sim).Hours() / 24 / 365.25
	add(now, 0.3+1.1*math.Sqrt(math.Max(gap, 0)), -1)
	return ks
}

// vtSim is the date shown at replay second u, and the encounter being captioned with how long
// ago (replay seconds) it began, or -1.
func vtSim(ks []vtKnot, u float64) (time.Time, int, float64) {
	ev, since := -1, 0.0
	for i := 1; i < len(ks); i++ {
		a, b := ks[i-1], ks[i]
		if a.ev >= 0 {
			ev, since = a.ev, u-a.real
		}
		if u < b.real {
			k := (u - a.real) / (b.real - a.real)
			return a.sim.Add(time.Duration(float64(b.sim.Sub(a.sim)) * k)), ev, since
		}
	}
	return ks[len(ks)-1].sim, -1, 0
}

func (o *VoyagerTour) Frame(t, dt float64, now time.Time) *image.RGBA {
	img := o.cache.get("base", o.base)
	ks := vtKnots(now)
	end := ks[len(ks)-1].real
	u := math.Mod(t, end+vtHold)
	sim, ev, since := vtSim(ks, u)

	// the planets where they were
	for i, p := range orrPlanets {
		x, y := vtXY(p.Position(sim))
		disc(img, x, y, p.size*0.7+2, mix(bg, p.c, 0.25))
		disc(img, x, y, p.size*0.7, p.c)
		if i >= 4 && !(x < 560 && y < 120) { // clear of the date
			name := p.name[:1] + strings.ToLower(p.name[1:])
			text(img, x+p.size+4, int(y)-22, name, 14, mix(bg, p.c, 0.8))
		}
	}

	// the probes' roads so far
	for _, p := range vyProbes {
		var pts [][2]float64
		for _, s := range p.path {
			for k := 0; k < len(s.xyz)/3; k++ {
				jd := s.jd0 + float64(k)*s.step
				if jd > julian(sim) {
					break
				}
				if len(pts) > 0 && s.step > 10 && k == 0 {
					continue
				}
				x, y := vtXY([3]float64{float64(s.xyz[3*k]), float64(s.xyz[3*k+1]), float64(s.xyz[3*k+2])})
				pts = append(pts, [2]float64{x, y})
			}
		}
		at, ok := vyAt(p.path, sim)
		if !ok {
			continue
		}
		x, y := vtXY(at)
		pts = append(pts, [2]float64{x, y})
		polyline(img, pts, mix(bg, p.c, 0.6), 2)
		disc(img, x, y, 9, mix(bg, p.c, 0.3))
		disc(img, x, y, 5, mix(p.c, color.RGBA{255, 255, 255, 255}, 0.4))
		text(img, x+12, int(y)+2, p.short, 16, p.c)
	}

	// the date and how far each has come
	text(img, pad, pad-6, strings.ToUpper(sim.Format("2 Jan 2006")), 44, txt)
	x := float64(pad)
	for _, p := range vyProbes {
		at, ok := vyAt(p.path, sim)
		s := p.short + "  —"
		if ok {
			s = fmt.Sprintf("%s  %.1f AU", p.short, vyLen(at))
		}
		x += text(img, x, pad+48, s, 18, p.c) + 28
	}

	// the encounter, captioned until the next one or a few seconds on
	if ev >= 0 && since < vtDwell+2.4 {
		e := vtEvents[ev]
		k := clamp01(math.Min(since/0.25, (vtDwell+2.4-since)/0.5))
		c := txt
		if e.probe >= 0 {
			c = vyProbes[e.probe].c
		}
		text(img, pad, H-pad-26, strings.ToUpper(e.at.Format("2 Jan 2006")), 16, mix(bg, txt3, k))
		text(img, pad+150, H-pad-30, e.what, 22, mix(bg, c, k))
	}
	if u > end {
		k := clamp01((u - end) / 0.5)
		text(img, pad, H-pad-30, "Both still talking to us, "+strings.ToLower(vyAge(vyProbes[1].launch, now))+" on", 22, mix(bg, txt, k))
	}
	return img
}

func (o *VoyagerTour) base(img *image.RGBA) {
	for _, s := range o.stars {
		disc(img, s[0], s[1], 0.6+s[2]*0.6, mix(bg, txt, 0.12+0.3*s[2]*s[2]))
	}
	for i, orb := range o.orbits {
		polyline(img, orb, mix(bg, orrPlanets[i].c, 0.22), 1)
	}
	// the heliopause, roughly where both crossed it
	var hp [][2]float64
	for i := 0; i <= 240; i++ {
		a := float64(i) / 240 * 2 * math.Pi
		x, y := vtXY([3]float64{120 * math.Cos(a), 120 * math.Sin(a), 0})
		hp = append(hp, [2]float64{x, y})
	}
	for i := 0; i+1 < len(hp); i += 2 {
		polyline(img, hp[i:i+2], mix(bg, violet, 0.5), 2)
	}
	hx, hy := vtXY([3]float64{120 * math.Cos((vtTurn+24)*math.Pi/180), 120 * math.Sin((vtTurn+24)*math.Pi/180), 0})
	text(img, hx+8, int(hy), "HELIOPAUSE", 14, mix(bg, violet, 0.9))
	disc(img, vtSX, vtSY, 16, mix(bg, amber, 0.35))
	disc(img, vtSX, vtSY, 10, color.RGBA{255, 214, 100, 255})
	text(img, W-pad-measure("THE GRAND TOUR  SEEN FROM ABOVE THE SUN", 14), H-pad-14, "THE GRAND TOUR  SEEN FROM ABOVE THE SUN", 14, txt3)
}
