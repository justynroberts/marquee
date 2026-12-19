package dashboard

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sort"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/justynroberts/marquee/internal/feeds"
)

// ---------------------------------------------------------------- dsn

// DSN is NASA's Deep Space Network now: the dishes at Goldstone, Madrid and Canberra, where each
// is pointing, which spacecraft it is working, and the signals passing between them.
type DSN struct {
	fetch func() ([]feeds.DSNSite, error)
	poll  poller[[]feeds.DSNSite]
	cache frameCache
}

func NewDSN() *DSN {
	return &DSN{fetch: feeds.FetchDSN, poll: poller[[]feeds.DSNSite]{every: 15 * time.Second}}
}

// dsnCraft names the spacecraft by the network's codes; others show the code.
var dsnCraft = map[string]string{
	"VGR1": "Voyager 1", "VGR2": "Voyager 2", "JWST": "James Webb", "NHPC": "New Horizons", "JNO": "Juno",
	"MRO": "Mars Reconnaissance", "M01O": "Mars Odyssey", "M01S": "Mars Odyssey", "MVN": "MAVEN, Mars", "MSL": "Curiosity rover",
	"M20": "Perseverance rover", "MEX": "Mars Express", "TGO": "ExoMars Orbiter", "EMM": "Hope, Mars", "LRO": "Lunar Orbiter",
	"KPLO": "Danuri, Moon", "CAPS": "CAPSTONE, Moon", "CH2O": "Chandrayaan-2", "CH3": "Chandrayaan-3", "CHDR": "Chandra X-ray",
	"HST": "Hubble", "ACE": "ACE, solar wind", "WIND": "Wind", "SOHO": "SOHO, Sun", "SPP": "Parker Solar Probe", "STA": "STEREO A, Sun",
	"DSCO": "DSCOVR", "ORX": "OSIRIS-APEX", "LUCY": "Lucy", "PSYC": "Psyche", "EURC": "Europa Clipper", "BEPI": "BepiColombo",
	"HYB2": "Hayabusa2", "TESS": "TESS", "XMM": "XMM-Newton", "GAIA": "Gaia", "INTG": "INTEGRAL", "MMX": "MMX, Phobos",
	"ESCB": "ESCAPADE Blue", "ESCG": "ESCAPADE Gold", "IMAP": "IMAP", "SWFO": "SWFO-L1", "CGO": "Carruthers", "GTL": "Geotail",
	"RST": "Roman Telescope", "EM2": "Artemis II", "EM3": "Artemis III", "THB": "THEMIS B", "THC": "THEMIS C", "PLC": "Akatsuki",
	"MMS1": "MMS 1", "MMS2": "MMS 2", "MMS3": "MMS 3", "MMS4": "MMS 4",
}

func dsnName(code string) string {
	if n, ok := dsnCraft[code]; ok {
		return n
	}
	return code
}

// dsnRate is a data rate in words.
func dsnRate(b float64) string {
	switch {
	case b >= 1e6:
		return fmt.Sprintf("%.1f Mb/s", b/1e6)
	case b >= 1e3:
		return fmt.Sprintf("%.0f kb/s", b/1e3)
	case b > 0:
		return fmt.Sprintf("%.0f b/s", b)
	}
	return ""
}

// dsnAway is how far the light time puts it.
func dsnAway(rtlt float64) string {
	km := rtlt / 2 * lightKmS
	switch {
	case rtlt <= 0:
		return ""
	case km > 1e9:
		return fmt.Sprintf("%.1f billion km", km/1e9)
	case km > 1e6:
		return fmt.Sprintf("%.0f million km", km/1e6)
	}
	return commas(int64(km)) + " km"
}

func dsnLive(d feeds.DSNDish) int {
	for _, l := range d.Links {
		if l.Up || l.Down {
			return 2
		}
	}
	return min(len(d.Links), 1)
}

func (d *DSN) Frame(t, dt float64, now time.Time) *image.RGBA {
	sites, got, ok, err := d.poll.get("", func(string) ([]feeds.DSNSite, error) { return d.fetch() })
	if !ok {
		return waitMessage(&d.cache, "THE DEEP SPACE NETWORK", err)
	}
	const colW, rowH, top = 624, 60, 92
	rows := func(s feeds.DSNSite) []feeds.DSNDish {
		ds := append([]feeds.DSNDish(nil), s.Dishes...)
		sort.SliceStable(ds, func(i, j int) bool { return dsnLive(ds[i]) > dsnLive(ds[j]) })
		return ds[:min(len(ds), 6)]
	}
	sites = sites[:min(len(sites), 3)]
	img := d.cache.get(fmt.Sprint(got.UnixNano(), now.Format("15:04")), func(img *image.RGBA) {
		for i, s := range sites {
			x := pad + i*colW
			if i > 0 {
				vrule(img, x-24)
			}
			head(img, x, pad-4, s.Name, 300)
			tm := now.UTC().Add(s.Offset).Format("15:04")
			text(img, float64(x+colW-72)-measure(tm+" there", 18), pad-2, tm+" there", 18, txt3)
			for r, ds := range rows(s) {
				y := top + r*rowH
				live := dsnLive(ds)
				c := mix(bg, txt3, 0.55)
				if live == 2 {
					c = green
				} else if live == 1 {
					c = cyan
				}
				dsnDish(img, float64(x+22), float64(y+20), ds.Elevation, c)
				text(img, float64(x+50), y+10, "DSS "+strings.TrimPrefix(ds.Name, "DSS"), 22, txt3)
				if len(ds.Links) == 0 {
					a := ds.Activity
					if a == "" {
						a = "Idle"
					}
					text(img, float64(x+190), y+10, fit(a, 18, colW-190-50), 18, mix(bg, txt3, 0.75))
					continue
				}
				l := ds.Links[0]
				for _, q := range ds.Links {
					if q.Up || q.Down {
						l = q
						break
					}
				}
				nc := txt
				if l.Craft == "VGR1" || l.Craft == "VGR2" {
					nc = amber
				}
				text(img, float64(x+190), y, fit(dsnName(l.Craft), 24, colW-190-50), 24, nc)
				var bits []string
				switch {
				case l.Up && l.Down:
					bits = append(bits, "two-way")
				case l.Up:
					bits = append(bits, "sending")
				case l.Down:
					bits = append(bits, "receiving")
				default:
					bits = append(bits, "tracking, no signal")
				}
				for _, b := range []string{dsnRate(l.Rate), dsnAway(l.RTLT)} {
					if b != "" {
						bits = append(bits, b)
					}
				}
				text(img, float64(x+190), y+29, fit(strings.Join(bits, ", "), 16, colW-190-50), 16, txt3)
			}
		}
	})
	// the signals: dots out to the spacecraft in amber, in from it in green
	for i, s := range sites {
		x := float64(pad + i*colW)
		for r, ds := range rows(s) {
			y := float64(top+r*rowH) + 20
			up, down := false, false
			for _, l := range ds.Links {
				up, down = up || l.Up, down || l.Down
			}
			flow := func(y float64, dir float64, c color.RGBA) {
				for k := range 4 {
					u := math.Mod(t*0.5+float64(k)/4, 1)
					if dir < 0 {
						u = 1 - u
					}
					disc(img, x+104+u*70, y, 2.6, mix(bg, c, math.Sin(u*math.Pi)))
				}
			}
			if up {
				flow(y-5, 1, amber)
			}
			if down {
				flow(y+5, -1, green)
			}
		}
	}
	return img
}

// dsnDish draws a dish tipped to its elevation, on its mount.
func dsnDish(img *image.RGBA, x, y, elev float64, c color.RGBA) {
	a := -elev * math.Pi / 180
	ux, uy := math.Cos(a), math.Sin(a) // the way it looks
	px, py := -uy, ux
	var pts [][2]float64
	for i := -6; i <= 6; i++ {
		k := float64(i) / 6
		depth := 7 * k * k
		pts = append(pts, [2]float64{x + px*k*15 + ux*depth, y + py*k*15 + uy*depth})
	}
	polyline(img, pts, c, 3)
	wideLine(img, int(x), int(y), int(x+ux*13), int(y+uy*13), c, 1)
	disc(img, x+ux*13, y+uy*13, 2, c)
	wideLine(img, int(x), int(y), int(x), int(y)+20, c, 3)
	wideLine(img, int(x)-9, int(y)+20, int(x)+9, int(y)+20, c, 3)
}

// ---------------------------------------------------------------- asteroids

// Asteroids is the rocks about to pass Earth: how close each comes measured in trips to the
// Moon, how big and how fast, with a countdown to the next.
type Asteroids struct {
	fetch func() ([]feeds.Asteroid, error)
	poll  poller[[]feeds.Asteroid]
	cache frameCache
}

func NewAsteroids() *Asteroids {
	return &Asteroids{fetch: feeds.FetchAsteroids, poll: poller[[]feeds.Asteroid]{every: 3 * time.Hour}}
}

// asSize puts a diameter beside the familiar thing nearest in size.
func asSize(m float64) string {
	best, off := "", math.MaxFloat64
	for _, s := range []struct {
		m float64
		s string
	}{{4.5, "a car"}, {11, "a bus"}, {24, "a tennis court"}, {37, "an airliner"}, {71, "a jumbo jet"}, {105, "a football pitch"},
		{135, "the London Eye"}, {310, "the Shard"}, {828, "the Burj Khalifa"}, {1345, "Ben Nevis"}, {8849, "Everest"}} {
		if d := math.Abs(math.Log(m / s.m)); d < off {
			best, off = s.s, d
		}
	}
	return best
}

func asMetres(a feeds.Asteroid) string {
	s := fmt.Sprintf("%.0f m", a.Metres)
	if a.Metres >= 1000 {
		s = fmt.Sprintf("%.1f km", a.Metres/1000)
	}
	if !a.Measured {
		s = "about " + s
	}
	return s
}

const asX1 = 1170 // the list

// asX is where a distance in lunar distances falls on the road out from Earth.
func asX(ld float64) float64 { return 110 + math.Sqrt(ld/20)*(asX1-70-110) }

func (a *Asteroids) Frame(t, dt float64, now time.Time) *image.RGBA {
	all, got, ok, err := a.poll.get("", func(string) ([]feeds.Asteroid, error) { return a.fetch() })
	if !ok {
		return waitMessage(&a.cache, "ASTEROIDS", err)
	}
	var as []feeds.Asteroid
	for _, x := range all {
		if x.At.After(now.Add(-time.Minute)) {
			as = append(as, x)
		}
	}
	if len(as) == 0 {
		return waitMessage(&a.cache, "ASTEROIDS", fmt.Errorf("nothing due within 20 lunar distances"))
	}
	n := as[0]
	img := a.cache.get(fmt.Sprint(got.UnixNano(), now.Unix()), func(img *image.RGBA) {
		head(img, pad, pad-4, "passing Earth", 400)
		w := text(img, pad, 72, n.Name, 40, txt)
		text(img, pad+w+24, 72, lnCountdown(n.At.Sub(now)), 40, amber)
		text(img, pad, 124, fit(fmt.Sprintf("%.1f times the Moon's distance, %.0f km/s, %s: roughly %s", n.AU/feeds.LunarAU, n.KmS, asMetres(n), asSize(n.Metres)), 20, asX1-pad-60), 20, txt2)

		// the road out, with rings at round distances
		const y = 290
		wideLine(img, 60, y, asX1-60, y, line, 2)
		for _, ld := range []float64{1, 5, 10, 15, 20} {
			x := asX(ld)
			r := x - 60
			span := math.Min(0.9, math.Asin(math.Min(1, 100/r)))
			var pts [][2]float64
			for i := -16; i <= 16; i++ {
				q := span * float64(i) / 16
				pts = append(pts, [2]float64{60 + r*math.Cos(q), y + r*math.Sin(q)})
			}
			polyline(img, pts, mix(bg, txt3, 0.35), 1)
			s := fmt.Sprintf("%.0f", ld)
			if ld == 1 {
				s = "Moon"
			}
			text(img, x-measure(s, 16)/2, 408, s, 16, txt3)
		}
		disc(img, 60, y, 20, color.RGBA{86, 170, 255, 255})
		disc(img, asX(1), y, 6, txt2)

		vrule(img, asX1-30)
		head(img, asX1, pad-4, "coming up", 300)
		yy := 80
		for _, x := range as[1:min(len(as), 8)] {
			text(img, asX1, yy, lnShort(x.At.Sub(now)), 22, amber)
			text(img, asX1+150, yy, fit(x.Name, 22, 180), 22, txt)
			s := fmt.Sprintf("%.1f", x.AU/feeds.LunarAU)
			text(img, asX1+420-measure(s, 22), yy, s, 22, cyan)
			text(img, asX1+432, yy+4, "Moons", 16, txt3)
			text(img, W-pad-measure(asMetres(x), 18), yy+2, asMetres(x), 18, txt2)
			yy += 49
		}
	})
	// each rock drifts along its own lane past the road
	for i := min(len(as), 12) - 1; i >= 0; i-- {
		x := as[i]
		ld := math.Min(x.AU/feeds.LunarAU, 20)
		r := math.Max(3, math.Min(13, math.Sqrt(x.Metres)*0.75))
		lane := math.Mod(t*x.KmS*1.1+float64(i*67), 190) - 95
		c := mix(bg, txt2, 0.6*(1-math.Pow(math.Abs(lane)/95, 4))+0.05)
		if i == 0 {
			lane = 5 * math.Sin(t*0.8)
			c = amber
			ring(img, int(asX(ld)), int(290+lane), r+9+2*math.Sin(t*3), mix(bg, amber, 0.7))
		}
		disc(img, asX(ld), 290+lane, r, c)
		disc(img, asX(ld)-r*0.25, 290+lane-r*0.2, r*0.3, mix(c, bg, 0.35))
	}
	return img
}

// ---------------------------------------------------------------- sunwatch

// SunWatch is the Sun as NASA's Solar Dynamics Observatory sees it now, in four kinds of light,
// with the solar wind and the X-rays that flares send.
type SunWatch struct {
	fetch func() (*feeds.SolarNow, error)
	pics  func() ([]feeds.SunView, error)
	poll  poller[*feeds.SolarNow]
	sun   poller[[]feeds.SunView]
	disc  []*image.RGBA
	at    time.Time
	cache frameCache
}

func NewSunWatch() *SunWatch {
	return &SunWatch{fetch: feeds.FetchSolar, pics: feeds.FetchSun,
		poll: poller[*feeds.SolarNow]{every: 5 * time.Minute}, sun: poller[[]feeds.SunView]{every: 20 * time.Minute}}
}

// flareClass writes an X-ray flux as A, B, C, M or X and a number.
func flareClass(f float64) string {
	for _, c := range []struct {
		s string
		v float64
	}{{"X", 1e-4}, {"M", 1e-5}, {"C", 1e-6}, {"B", 1e-7}} {
		if f >= c.v {
			return fmt.Sprintf("%s%.1f", c.s, f/c.v)
		}
	}
	return fmt.Sprintf("A%.1f", f/1e-8)
}

func flareColour(f float64) color.RGBA {
	switch {
	case f >= 1e-5:
		return hot
	case f >= 1e-6:
		return amber
	}
	return green
}

// windWords says what the solar wind amounts to.
func windWords(v float64) (string, color.RGBA) {
	switch {
	case v >= 700:
		return "very fast", hot
	case v >= 500:
		return "fast", amber
	case v >= 350:
		return "normal", green
	}
	return "slow", cyan
}

const swSize = 440

func (s *SunWatch) Frame(t, dt float64, now time.Time) *image.RGBA {
	d, got, ok, err := s.poll.get("", func(string) (*feeds.SolarNow, error) { return s.fetch() })
	pics, pgot, pok, _ := s.sun.get("", func(string) ([]feeds.SunView, error) { return s.pics() })
	if !ok {
		return waitMessage(&s.cache, "THE SUN", err)
	}
	if pok && !pgot.Equal(s.at) {
		s.at, s.disc = pgot, nil
		for _, p := range pics {
			im := image.NewRGBA(image.Rect(0, 0, swSize, swSize))
			p.Image = withoutStamp(p.Image)
			xdraw.CatmullRom.Scale(im, im.Bounds(), p.Image, p.Image.Bounds(), xdraw.Src, nil)
			vignette(im, 0.97)
			s.disc = append(s.disc, im)
		}
	}
	const x0 = 560
	img := s.cache.get(fmt.Sprint(got.UnixNano(), now.Format("15:04")), func(img *image.RGBA) {
		head(img, x0, pad-4, "the Sun now", 400)
		// wind
		text(img, x0, 80, "Solar wind", 18, txt3)
		if d.Wind > 0 {
			word, c := windWords(d.Wind)
			v := fmt.Sprintf("%.0f", d.Wind)
			w := text(img, x0, 102, v, 64, txt)
			text(img, x0+w+12, 138, "km/s", 22, txt2)
			text(img, x0, 178, word, 22, c)
		} else {
			text(img, x0, 102, "no reading", 30, txt3)
		}
		// the field: southward (negative) lets the wind in, which makes aurora
		text(img, x0+330, 80, "Magnetic field", 18, txt3)
		if d.HasMag {
			w := text(img, x0+330, 102, fmt.Sprintf("%+.0f", d.Bz), 64, txt)
			text(img, x0+330+w+12, 138, "nT", 22, txt2)
			word, c := "north: shut", green
			if d.Bz <= -5 {
				word, c = "south: aurora likely", hot
			} else if d.Bz < 0 {
				word, c = "south: ajar", amber
			} else if d.Bz == 0 {
				word, c = "balanced", cyan
			}
			text(img, x0+330, 178, word, 22, c)
		} else {
			text(img, x0+330, 102, "no reading", 30, txt3)
		}
		text(img, x0+660, 80, "X-rays", 18, txt3)
		cur := d.XRay[len(d.XRay)-1].WM2
		text(img, x0+660, 102, flareClass(cur), 64, flareColour(cur))
		spots := fmt.Sprintf("%d sunspot groups", d.Spots)
		if d.Spots == 1 {
			spots = "1 sunspot group"
		}
		text(img, x0+660, 178, spots, 22, txt2)
		// the biggest flare of the week
		if len(d.Flares) > 0 {
			big := d.Flares[0]
			for _, f := range d.Flares {
				if f.WM2 > big.WM2 {
					big = f
				}
			}
			text(img, x0+1000, 80, "Biggest flare this week", 18, txt3)
			text(img, x0+1000, 102, big.Class, 64, flareColour(big.WM2))
			text(img, x0+1000, 178, big.At.In(now.Location()).Format("Mon 15:04"), 22, txt2)
		}
		// six hours of X-rays on a log scale with the flare classes ruled in
		gx0, gx1, gy0, gy1 := x0+36, W-pad, 232, 402
		yOf := func(f float64) float64 {
			k := (math.Log10(math.Max(f, 1e-8)) + 8) / 5 // A to the top of X
			return float64(gy1) - clamp01(k)*float64(gy1-gy0)
		}
		for i, c := range []string{"A", "B", "C", "M", "X"} {
			y := gy1 - i*(gy1-gy0)/5
			wideLine(img, gx0, y, gx1, y, line, 1)
			text(img, x0, y-26, c, 18, txt3)
		}
		end := d.XRay[len(d.XRay)-1].At
		xOf := func(at time.Time) float64 {
			return float64(gx1) - end.Sub(at).Hours()/6*float64(gx1-gx0)
		}
		for i := 1; i < len(d.XRay); i++ {
			a, b := d.XRay[i-1], d.XRay[i]
			if b.At.Sub(a.At) > 5*time.Minute || xOf(a.At) < float64(gx0) {
				continue
			}
			wideLine(img, int(xOf(a.At)), int(yOf(a.WM2)), int(xOf(b.At)), int(yOf(b.WM2)), flareColour(b.WM2), 3)
		}
		for h := 0; h <= 6; h += 2 {
			at := end.Add(-time.Duration(h) * time.Hour)
			s := at.In(now.Location()).Format("15:04")
			x := xOf(at) - measure(s, 16)/2
			text(img, math.Min(math.Max(x, float64(gx0)), float64(gx1)-measure(s, 16)), gy1+8, s, 16, txt3)
		}
	})
	if len(s.disc) == 0 {
		text(img, pad, 220, "fetching the picture", 20, txt3)
		return img
	}
	const each = 12.0
	i := int(t/each) % len(s.disc)
	k := clamp01((math.Mod(t, each) - (each - 1)) / 1)
	crossfade(img, 50, 0, s.disc[i], s.disc[(i+1)%len(s.disc)], k)
	text(img, pad, H-24, fit(pics[i].Label, 16, 520), 16, txt2)
	return img
}

// withoutStamp blacks out the caption NASA prints along the bottom left.
func withoutStamp(src image.Image) image.Image {
	b := src.Bounds()
	im := image.NewRGBA(b)
	draw.Draw(im, b, src, b.Min, draw.Src)
	h, w := b.Dy()*20/512, b.Dx()*290/512
	draw.Draw(im, image.Rect(b.Min.X, b.Max.Y-h, b.Min.X+w, b.Max.Y), image.Black, image.Point{}, draw.Src)
	return im
}

// vignette cuts a picture to a disc of frac its width, with a soft edge, over the ground.
func vignette(im *image.RGBA, frac float64) {
	b := im.Bounds()
	r := float64(b.Dx()) / 2
	for y := range b.Dy() {
		for x := range b.Dx() {
			d := math.Hypot(float64(x)+0.5-r, float64(y)+0.5-r)
			k := clamp01((r*frac - d) / (r * 0.06))
			o := im.PixOffset(x, y)
			im.Pix[o] = uint8(float64(im.Pix[o])*k + float64(bg.R)*(1-k))
			im.Pix[o+1] = uint8(float64(im.Pix[o+1])*k + float64(bg.G)*(1-k))
			im.Pix[o+2] = uint8(float64(im.Pix[o+2])*k + float64(bg.B)*(1-k))
			im.Pix[o+3] = 255
		}
	}
}

// crossfade draws a turning into b (same size) by k at x, y.
func crossfade(dst *image.RGBA, x, y int, a, b *image.RGBA, k float64) {
	r := a.Bounds().Add(image.Pt(x, y)).Intersect(dst.Bounds())
	if k <= 0 {
		draw.Draw(dst, r, a, r.Min.Sub(image.Pt(x, y)), draw.Src)
		return
	}
	kb := uint32(k * 256)
	ka := 256 - kb
	n := r.Dx() * 4
	for yy := r.Min.Y; yy < r.Max.Y; yy++ {
		do := dst.PixOffset(r.Min.X, yy)
		so := a.PixOffset(r.Min.X-x, yy-y)
		d, pa, pb := dst.Pix[do:do+n], a.Pix[so:so+n], b.Pix[so:so+n]
		for i := range d {
			d[i] = uint8((uint32(pa[i])*ka + uint32(pb[i])*kb) >> 8)
		}
	}
}

// ---------------------------------------------------------------- earth

// EarthPhoto is the whole sunlit Earth, photographed from a million miles away by NASA's EPIC
// camera: the latest day's pictures in turn, so the planet rotates.
type EarthPhoto struct {
	fetch func() ([]feeds.EarthView, error)
	poll  poller[[]feeds.EarthView]
	at    time.Time
	disc  []*image.RGBA
	small []*image.RGBA
	cache frameCache
}

func NewEarthPhoto() *EarthPhoto {
	return &EarthPhoto{fetch: feeds.FetchEarth, poll: poller[[]feeds.EarthView]{every: 3 * time.Hour}}
}

// epOver names the part of the world under a point, roughly.
func epOver(lat, lon float64) string {
	switch {
	case lon >= -30 && lon < 50 && lat > 32:
		return "Europe"
	case lon >= -20 && lon < 45:
		return "Africa"
	case lon >= 45 && lon < 75:
		if lat > 10 {
			return "the Middle East"
		}
		return "the Indian Ocean"
	case lon >= 75 && lon < 110:
		if lat > 5 {
			return "Asia"
		}
		return "the Indian Ocean"
	case lon >= 110 && lon < 155:
		if lat < -8 {
			return "Australia"
		}
		return "East Asia"
	case lon >= 155 || lon < -120:
		return "the Pacific"
	case lon >= -120 && lon < -85:
		if lat > 15 {
			return "North America"
		}
		return "the Pacific"
	case lon >= -85 && lon < -35:
		if lat < 12 {
			return "South America"
		}
		return "the western Atlantic"
	}
	return "the Atlantic"
}

const epSize, epSmall = 454, 92

func (e *EarthPhoto) Frame(t, dt float64, now time.Time) *image.RGBA {
	vs, got, ok, err := e.poll.get("", func(string) ([]feeds.EarthView, error) { return e.fetch() })
	if !ok {
		return waitMessage(&e.cache, "THE EARTH", err)
	}
	if !got.Equal(e.at) {
		e.at, e.disc, e.small = got, nil, nil
		for _, v := range vs {
			// the disc's width in the picture: the camera sees 0.609° across
			b := v.Image.Bounds()
			d := 2 * math.Asin(6371/math.Max(v.Km, 1e6)) * 180 / math.Pi / 0.609 * float64(b.Dx()) * 1.03
			m := int((float64(b.Dx()) - math.Min(d, float64(b.Dx()))) / 2)
			src := b.Inset(m)
			big := image.NewRGBA(image.Rect(0, 0, epSize, epSize))
			xdraw.CatmullRom.Scale(big, big.Bounds(), v.Image, src, xdraw.Src, nil)
			vignette(big, 1)
			sm := image.NewRGBA(image.Rect(0, 0, epSmall, epSmall))
			xdraw.CatmullRom.Scale(sm, sm.Bounds(), big, big.Bounds(), xdraw.Src, nil)
			e.disc, e.small = append(e.disc, big), append(e.small, sm)
		}
	}
	const each, fade, x0 = 4.0, 1.4, 640
	i := int(t/each) % len(vs)
	k := clamp01((math.Mod(t, each) - (each - fade)) / fade)
	v := vs[i]
	img := e.cache.get(fmt.Sprint(got.UnixNano(), i, now.Format("2006-01-02")), func(img *image.RGBA) {
		head(img, x0, pad-4, "the whole Earth", 500)
		text(img, x0, 78, fit("Over "+epOver(v.Lat, v.Lon), 54, W-pad-x0), 54, txt)
		at := v.At.In(now.Location())
		when := at.Format("Monday 2 January, 15:04")
		if at.Format("2006-01-02") == now.Format("2006-01-02") {
			when = "Today, " + at.Format("15:04")
		}
		text(img, x0, 150, when, 26, amber)
		text(img, x0, 192, fit(fmt.Sprintf("Photographed from %.2f million km away, %.1f times as far as the Moon", v.Km/1e6, v.Km/384400), 20, W-pad-x0), 20, txt2)
		text(img, x0, 222, "NASA's EPIC camera, on the DSCOVR spacecraft between us and the Sun", 18, txt3)
		// the day's pictures, this one ringed
		n := len(e.small)
		step := math.Min(epSmall+8, float64(W-pad-x0-epSmall)/math.Max(1, float64(n-1)))
		for j, s := range e.small {
			x := x0 + int(float64(j)*step)
			draw.Draw(img, image.Rect(x, 290, x+epSmall, 290+epSmall), s, image.Point{}, draw.Src)
		}
		x := x0 + int(float64(i)*step)
		draw.Draw(img, image.Rect(x, 290, x+epSmall, 290+epSmall), e.small[i], image.Point{}, draw.Src)
		ring(img, x+epSmall/2, 290+epSmall/2, epSmall/2+3, amber)
		text(img, float64(x), 396, v.At.In(now.Location()).Format("15:04"), 18, txt2)
	})
	crossfade(img, 90, 4, e.disc[i], e.disc[(i+1)%len(e.disc)], k)
	return img
}
