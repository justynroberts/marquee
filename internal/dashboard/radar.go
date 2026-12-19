package dashboard

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"sync"
	"time"

	"github.com/justynroberts/marquee/internal/feeds"
)

// coastData is Natural Earth's 1:50m coastline (public domain): for each line a count, then
// longitude and latitude steps in ten-thousandths of a degree, as zigzag varints.
//
//go:embed coast50m.bin.gz
var coastData []byte

var coastLines = sync.OnceValue(func() [][][2]float64 {
	z, err := gzip.NewReader(bytes.NewReader(coastData))
	if err != nil {
		return nil
	}
	b, err := io.ReadAll(z)
	if err != nil {
		return nil
	}
	next := func() int64 {
		u, n := binary.Uvarint(b)
		if n <= 0 {
			b = nil
			return 0
		}
		b = b[n:]
		return int64(u>>1) ^ -int64(u&1)
	}
	var out [][][2]float64
	for len(b) > 0 {
		n := next()
		var x, y int64
		l := make([][2]float64, 0, n)
		for range n {
			x += next()
			y += next()
			l = append(l, [2]float64{float64(x) / 1e4, float64(y) / 1e4})
		}
		out = append(out, l)
	}
	return out
})

// radarTowns are for finding your way about; only those in view are drawn.
var radarTowns = []struct {
	name     string
	lat, lon float64
}{
	{"London", 51.51, -0.13}, {"Birmingham", 52.48, -1.90}, {"Manchester", 53.48, -2.24}, {"Leeds", 53.80, -1.55}, {"Newcastle", 54.97, -1.61},
	{"Bristol", 51.45, -2.59}, {"Cardiff", 51.48, -3.18}, {"Plymouth", 50.38, -4.14}, {"Norwich", 52.63, 1.30}, {"Nottingham", 52.95, -1.15},
	{"Edinburgh", 55.95, -3.19}, {"Glasgow", 55.86, -4.25}, {"Aberdeen", 57.15, -2.09}, {"Inverness", 57.48, -4.22}, {"Belfast", 54.60, -5.93},
	{"Dublin", 53.35, -6.26}, {"Cork", 51.90, -8.47}, {"Galway", 53.27, -9.05}, {"Southampton", 50.91, -1.40}, {"Hull", 53.74, -0.33},
	{"Paris", 48.86, 2.35}, {"Brussels", 50.85, 4.35}, {"Amsterdam", 52.37, 4.90}, {"Cologne", 50.94, 6.96}, {"Hamburg", 53.55, 9.99},
	{"Berlin", 52.52, 13.40}, {"Frankfurt", 50.11, 8.68}, {"Munich", 48.14, 11.58}, {"Lyon", 45.76, 4.84}, {"Nantes", 47.22, -1.55},
	{"Madrid", 40.42, -3.70}, {"Barcelona", 41.39, 2.17}, {"Lisbon", 38.72, -9.14}, {"Rome", 41.90, 12.50}, {"Milan", 45.46, 9.19},
	{"Copenhagen", 55.68, 12.57}, {"Oslo", 59.91, 10.75}, {"Stockholm", 59.33, 18.07}, {"Warsaw", 52.23, 21.01}, {"Vienna", 48.21, 16.37},
	{"New York", 40.71, -74.01}, {"Boston", 42.36, -71.06}, {"Washington", 38.91, -77.04}, {"Chicago", 41.88, -87.63}, {"Toronto", 43.65, -79.38},
	{"Atlanta", 33.75, -84.39}, {"Dallas", 32.78, -96.80}, {"Denver", 39.74, -104.99}, {"Seattle", 47.61, -122.33}, {"San Francisco", 37.77, -122.42},
	{"Los Angeles", 34.05, -118.24}, {"Tokyo", 35.68, 139.69}, {"Osaka", 34.69, 135.50}, {"Sydney", -33.87, 151.21}, {"Melbourne", -37.81, 144.96},
	{"Singapore", 1.35, 103.82}, {"Delhi", 28.61, 77.21}, {"Mumbai", 19.08, 72.88},
}

// Radar is the rain around you over the last hour, from RainViewer's radar mosaic, moving over
// a coastline, with how far off the nearest rain is.
type Radar struct {
	home  dnPlace
	fetch func(lat, lon float64) ([]feeds.RadarFrame, error)
	poll  poller[[]feeds.RadarFrame]
	base  *image.RGBA
	key   string
	cache frameCache
}

const (
	rdW    = 1440 // the map
	rdKeep = 7    // frames, ten minutes apart
)

func NewRadar(place func() string) *Radar {
	f := &feeds.RadarFetcher{}
	return &Radar{
		home:  dnPlace{place: place, locate: feeds.Geocode},
		fetch: func(lat, lon float64) ([]feeds.RadarFrame, error) { return f.Fetch(lat, lon, rdW, H, rdKeep) },
		poll:  poller[[]feeds.RadarFrame]{every: 5 * time.Minute},
	}
}

// radarNearest finds the closest rain to the middle of a frame: kilometres and compass point,
// or ok false if there is none in view. A speck of fewer than five wet pixels doesn't count.
func radarNearest(f *image.RGBA, kmPx float64) (km float64, dir string, ok bool) {
	b := f.Bounds()
	wet := func(x, y int) bool {
		return image.Pt(x, y).In(b) && f.Pix[f.PixOffset(x, y)+3] > 160
	}
	cx, cy := b.Dx()/2, b.Dy()/2
	best, bx, by := math.MaxFloat64, 0, 0
	for y := 0; y < b.Dy(); y += 2 {
		for x := 0; x < b.Dx(); x += 2 {
			d := math.Hypot(float64(x-cx), float64(y-cy))
			if d >= best || !wet(x, y) {
				continue
			}
			n := 0
			for _, o := range [][2]int{{-3, 0}, {3, 0}, {0, -3}, {0, 3}, {-2, -2}, {2, 2}} {
				if wet(x+o[0], y+o[1]) {
					n++
				}
			}
			if n >= 4 {
				best, bx, by = d, x-cx, y-cy
			}
		}
	}
	if best == math.MaxFloat64 {
		return 0, "", false
	}
	a := math.Atan2(float64(bx), float64(-by)) * 180 / math.Pi
	dirs := []string{"north", "north-east", "east", "south-east", "south", "south-west", "west", "north-west"}
	return best * kmPx, dirs[((int(math.Round(a/45))%8)+8)%8], true
}

func (r *Radar) Frame(t, dt float64, now time.Time) *image.RGBA {
	home, herr := r.home.where()
	if home == nil {
		return waitMessage(&r.cache, "THE RADAR", herr)
	}
	// about a kilometre: no more precise than the weather screens send
	lat, lon := math.Round(home.Latitude*100)/100, math.Round(home.Longitude*100)/100
	fs, got, ok, err := r.poll.get(fmt.Sprint(lat, lon), func(string) ([]feeds.RadarFrame, error) { return r.fetch(lat, lon) })
	if !ok {
		return waitMessage(&r.cache, "THE RADAR", err)
	}
	kmPx := feeds.RadarKm(lat)
	if k := fmt.Sprint(lat, lon); k != r.key || r.base == nil {
		r.key = k
		r.base = image.NewRGBA(image.Rect(0, 0, rdW, H))
		fill(r.base, bg)
		r.land(r.base, lat, lon)
	}
	// play the hour, then rest on now
	const step, hold = 0.45, 3.0
	u := math.Mod(t, step*float64(len(fs))+hold)
	i := min(int(u/step), len(fs)-1)
	f := fs[i]
	last := fs[len(fs)-1]
	return r.cache.get(fmt.Sprint(got.UnixNano(), i, r.key, now.Format("15:04")), func(img *image.RGBA) {
		draw.Draw(img, r.base.Bounds(), r.base, image.Point{}, draw.Src)
		draw.Draw(img, f.Image.Bounds(), f.Image, image.Point{}, draw.Over)
		r.towns(img, lat, lon)
		cx, cy := rdW/2, H/2
		for _, km := range []float64{50, 100} {
			ring(img, cx, cy, km/kmPx, mix(bg, txt, 0.5))
			s := fmt.Sprintf("%.0f km", km)
			text(img, float64(cx)-measure(s, 14)/2, cy-int(km/kmPx)-20, s, 14, txt3)
		}
		disc(img, float64(cx), float64(cy), 7, bg)
		disc(img, float64(cx), float64(cy), 5, txt)

		x := float64(rdW + 32)
		wideLine(img, rdW, 0, rdW, H, line, 2)
		w := float64(W-pad) - x
		head(img, int(x), pad-4, "rain radar", int(w))
		text(img, x, 64, fit(home.Name, 20, w), 20, txt2)
		km, dir, wet := radarNearest(last.Image, kmPx)
		switch {
		case !wet:
			text(img, x, 112, "No rain", 48, green)
			text(img, x, 172, "anywhere in view", 22, txt2)
		case km < 4:
			text(img, x, 112, "Raining", 48, cyan)
			text(img, x, 172, "where you are", 22, txt2)
		default:
			s := fmt.Sprintf("%.0f km", km)
			text(img, x, 112, s, fitPx(s, 56, int(w), 60), amber)
			text(img, x, 172, "to the nearest rain,", 22, txt2)
			text(img, x, 200, dir+" of you", 22, txt2)
		}
		c := amber
		when := f.At.In(now.Location()).Format("15:04")
		if i == len(fs)-1 {
			c = green
		}
		text(img, x, 300, when, 48, c)
		if m := int(now.Sub(f.At).Minutes()); m > 0 {
			text(img, x, 356, fmt.Sprintf("%d minutes ago", m), 18, txt3)
		}
		bar(img, int(x), 390, W-pad, 394, float64(i+1)/float64(len(fs)), c)
		text(img, x, 410, "Radar by RainViewer", 16, txt3)
	})
}

// land draws the coastline in view.
func (r *Radar) land(img *image.RGBA, lat, lon float64) {
	cx, cy := feeds.RadarXY(lat, lon)
	c := mix(bg, txt3, 0.62)
	for _, l := range coastLines() {
		var px, py float64
		for i, p := range l {
			x, y := feeds.RadarXY(p[1], p[0])
			x, y = x-cx+rdW/2, y-cy+H/2
			if i > 0 && math.Max(x, px) > -50 && math.Min(x, px) < rdW+50 && math.Max(y, py) > -50 && math.Min(y, py) < H+50 && math.Abs(x-px) < rdW {
				wideLine(img, int(px), int(py), int(x), int(y), c, 2)
			}
			px, py = x, y
		}
	}
}

func (r *Radar) towns(img *image.RGBA, lat, lon float64) {
	cx, cy := feeds.RadarXY(lat, lon)
	var taken []image.Rectangle
	for _, p := range radarTowns {
		x, y := feeds.RadarXY(p.lat, p.lon)
		x, y = x-cx+rdW/2, y-cy+H/2
		if x < 10 || y < 14 || x > rdW-110 || y > H-14 || math.Hypot(x-rdW/2, y-H/2) < 40 {
			continue
		}
		box := image.Rect(int(x)-6, int(y)-12, int(x+10+measure(p.name, 16)), int(y)+12)
		clash := false
		for _, o := range taken {
			clash = clash || o.Overlaps(box)
		}
		if clash {
			continue // the one listed first keeps its place
		}
		taken = append(taken, box)
		disc(img, x, y, 3, txt2)
		text(img, x+8+1, int(y)-9+1, p.name, 16, bg) // a shadow keeps it readable over rain
		text(img, x+8, int(y)-9, p.name, 16, txt2)
	}
}
