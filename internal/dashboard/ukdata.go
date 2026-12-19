package dashboard

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"strings"
	"time"

	"github.com/justynroberts/marquee/internal/feeds"
)

// ---------------------------------------------------------------- agile

// AgilePrices is what electricity costs each half hour on Octopus Agile, now and as far ahead
// as is published, with the cheapest time to run something.
type AgilePrices struct {
	region func() string
	fetch  func(string) (*feeds.Agile, error)
	poll   poller[*feeds.Agile]
	cache  frameCache
}

// NewAgile takes a function giving a region letter or a postcode district.
func NewAgile(region func() string) *AgilePrices {
	return &AgilePrices{region: region, fetch: feeds.FetchAgile, poll: poller[*feeds.Agile]{every: 20 * time.Minute}}
}

// LoadAgile is agile.txt's region letter, or "" for none.
func LoadAgile(path string) string {
	b, _ := os.ReadFile(path)
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.ToUpper(strings.TrimSpace(l))
		if _, ok := feeds.AgileRegions[l]; ok {
			return l
		}
	}
	return ""
}

// agColour is green when cheap, through amber, to hot at the dearest.
func agColour(p float64) color.RGBA {
	if p <= 0 {
		return cyan // they pay you
	}
	return ramp((p - 12) / 28)
}

// agCheapest is the start of the cheapest run of n slots that begins at or after the one now is
// in, and its mean price.
func agCheapest(s []feeds.AgileSlot, n int, now time.Time) (from, to time.Time, mean float64, ok bool) {
	mean = math.MaxFloat64
	for i := 0; i+n <= len(s); i++ {
		if !s[i].To.After(now) || !s[i+n-1].To.Equal(s[i].From.Add(time.Duration(n)*30*time.Minute)) {
			continue
		}
		sum := 0.0
		for _, x := range s[i : i+n] {
			sum += x.Pence
		}
		if m := sum / float64(n); m < mean {
			from, to, mean, ok = s[i].From, s[i+n-1].To, m, true
		}
	}
	return
}

const agX = 470

func (a *AgilePrices) Frame(t, dt float64, now time.Time) *image.RGBA {
	d, got, ok, err := a.poll.get(a.region(), a.fetch)
	if !ok {
		return waitMessage(&a.cache, "ELECTRICITY PRICES", err)
	}
	return a.cache.get(fmt.Sprint(got.UnixNano(), now.Format("15:04")), func(img *image.RGBA) { agRender(img, d, now) })
}

func agRender(img *image.RGBA, d *feeds.Agile, now time.Time) {
	loc := now.Location()
	day := func(t time.Time) string {
		if t.In(loc).YearDay() != now.YearDay() {
			return " tomorrow"
		}
		return ""
	}
	head(img, pad, pad-4, "electricity now", agX-pad-50)
	var s []feeds.AgileSlot
	for _, x := range d.Slots {
		if x.To.After(now.Add(-3 * time.Hour)) {
			s = append(s, x)
		}
	}
	cur := -1
	for i, x := range s {
		if !now.Before(x.From) && now.Before(x.To) {
			cur = i
		}
	}
	if cur >= 0 {
		p := fmt.Sprintf("%.1f", s[cur].Pence)
		w := text(img, pad, 70, p, 96, agColour(s[cur].Pence))
		text(img, pad+w+10, 128, "p", 36, txt2)
	} else {
		text(img, pad, 90, "no price", 48, txt3)
	}
	text(img, pad, 176, fit("per kWh, "+feeds.AgileRegions[d.Region], 20, agX-pad-50), 20, txt2)
	y := 226
	for _, r := range []struct {
		n int
		s string
	}{{2, "Cheapest hour"}, {6, "Cheapest three hours"}} {
		if from, to, mean, ok := agCheapest(s, r.n, now); ok {
			text(img, pad, y, r.s, 18, txt3)
			text(img, pad, y+22, from.In(loc).Format("15:04")+" to "+to.In(loc).Format("15:04"), 30, txt)
			text(img, pad, y+58, fmt.Sprintf("%.1fp%s", mean, day(from)), 20, green)
			y += 102
		}
	}
	vrule(img, agX-30)

	lo, hi := 0.0, 30.0
	for _, x := range s {
		lo, hi = math.Min(lo, x.Pence), math.Max(hi, x.Pence)
	}
	const y0, y1 = 64, 392
	yOf := func(p float64) int { return y1 - int((p-lo)/(hi-lo)*(y1-y0)) }
	for p := math.Ceil(lo/10) * 10; p <= hi; p += 10 {
		wideLine(img, agX+40, yOf(p), W-pad, yOf(p), line, 1)
		text(img, agX, yOf(p)-10, fmt.Sprintf("%.0fp", p), 18, txt3)
	}
	step := float64(W-pad-agX-50) / float64(max(len(s), 1))
	for i, x := range s {
		bx := agX + 50 + float64(i)*step
		c := agColour(x.Pence)
		if i < cur {
			c = mix(bg, c, 0.35)
		}
		a, b := yOf(math.Max(x.Pence, 0)), yOf(math.Min(x.Pence, 0))
		rect(img, int(bx), min(a, b-2), int(bx+math.Max(step-4, 2)), b, c)
		at := x.From.In(loc)
		if at.Minute() == 0 && at.Hour()%3 == 0 {
			l := at.Format("15:04")
			if at.Hour() == 0 {
				l = at.Format("Mon")
				wideLine(img, int(bx)-2, y0-20, int(bx)-2, y1, mix(bg, txt3, 0.6), 1)
			}
			if bx+measure(l, 16) < W-pad {
				text(img, bx, y1+10, l, 16, txt3)
			}
		}
		if i == cur {
			text(img, bx+step/2-measure("now", 18)/2, min(a, b)-26, "now", 18, txt)
		}
	}
}

// ---------------------------------------------------------------- rivers

// RiverLevels is the river gauges near you against their usual range, the last day's trend, and
// the Environment Agency's flood warnings.
type RiverLevels struct {
	home  dnPlace
	fetch func(lat, lon float64, n int) (*feeds.Rivers, error)
	poll  poller[*feeds.Rivers]
	cache frameCache
}

func NewRiverLevels(place func() string) *RiverLevels {
	return &RiverLevels{home: dnPlace{place: place, locate: feeds.Geocode}, fetch: feeds.FetchRivers, poll: poller[*feeds.Rivers]{every: 15 * time.Minute}}
}

// riverState says where a level stands against the usual range.
func riverState(r feeds.River) (string, color.RGBA) {
	switch {
	case r.Level > r.High:
		return "above usual", hot
	case r.Level < r.Low:
		return "below usual", violet
	case r.Level > r.Low+(r.High-r.Low)*0.75:
		return "high", amber
	}
	return "normal", green
}

// riverTrend compares now with three hours ago.
func riverTrend(h []float64) string {
	if len(h) < 13 {
		return ""
	}
	d := h[len(h)-1] - h[len(h)-13]
	switch {
	case d > 0.02:
		return fmt.Sprintf("rising, +%.0f cm in 3 hours", d*100)
	case d < -0.02:
		return fmt.Sprintf("falling, −%.0f cm in 3 hours", -d*100)
	}
	return "steady"
}

var floodWords = [4]string{"", "Severe warning", "Flood warning", "Flood alert"}

const rvX = 1330

func (r *RiverLevels) Frame(t, dt float64, now time.Time) *image.RGBA {
	home, herr := r.home.where()
	if home == nil {
		return waitMessage(&r.cache, "THE RIVERS", herr)
	}
	d, got, ok, err := r.poll.get(fmt.Sprintf("%.2f,%.2f", home.Latitude, home.Longitude), func(string) (*feeds.Rivers, error) {
		return r.fetch(home.Latitude, home.Longitude, 5)
	})
	if !ok {
		return waitMessage(&r.cache, "THE RIVERS", err)
	}
	return r.cache.get(fmt.Sprint(got.UnixNano()), func(img *image.RGBA) { riverRender(img, home.Name, d, now) })
}

func riverRender(img *image.RGBA, place string, d *feeds.Rivers, now time.Time) {
	head(img, pad, pad-4, "rivers near "+place, rvX-pad-60)
	y := 82
	const gx0, gx1 = 560, 930
	for _, g := range d.Gauges {
		word, c := riverState(g)
		text(img, pad, y, fit(g.River, 26, 500), 26, txt)
		text(img, pad, y+31, fit(fmt.Sprintf("%s, %.0f km", g.Station, g.Km), 16, 500), 16, txt3)
		// the gauge: the usual range is the band, the mark is now
		lo := math.Min(g.Low, g.Level) - (g.High-g.Low)*0.15
		hi := math.Max(g.High, g.Level) + (g.High-g.Low)*0.15
		xOf := func(v float64) int { return gx0 + int((v-lo)/(hi-lo)*(gx1-gx0)) }
		rect(img, gx0, y+18, gx1, y+20, line)
		rect(img, xOf(g.Low), y+12, xOf(g.High), y+26, mix(bg, cyan, 0.45))
		rect(img, xOf(g.Level)-3, y+2, xOf(g.Level)+3, y+36, c)
		text(img, gx1+24, y, fmt.Sprintf("%.2f m", g.Level), 26, txt)
		w := text(img, gx1+24, y+31, word, 16, c)
		if tr := riverTrend(g.History); tr != "" {
			text(img, gx1+24+w, y+31, ", "+tr, 16, txt3)
		}
		y += 73
	}
	vrule(img, rvX-30)
	head(img, rvX, pad-4, "flood warnings", W-pad-rvX)
	if !d.Known {
		text(img, rvX, 90, "Could not be read", 28, amber)
		text(img, rvX, 130, "Check gov.uk if you are worried", 18, txt2)
		return
	}
	y = 84
	if len(d.Near) == 0 {
		text(img, rvX, y, "None within 40 km", 28, green)
		y += 60
	}
	for i, f := range d.Near {
		if i == 4 {
			text(img, rvX, y, fmt.Sprintf("and %d more", len(d.Near)-4), 18, txt3)
			y += 30
			break
		}
		c := amber
		if f.Level <= 2 {
			c = hot
		}
		text(img, rvX, y, floodWords[f.Level], 22, c)
		text(img, rvX, y+27, fit(f.Area, 16, W-pad-rvX), 16, txt2)
		y += 58
	}
	text(img, rvX, 348, "Across England", 18, txt3)
	x := float64(rvX)
	for l, s := range []string{"", "severe", "warnings", "alerts"} {
		if l == 0 {
			continue
		}
		c := txt
		if l <= 2 && d.England[l] > 0 {
			c = hot
		}
		w := text(img, x, 372, commas(int64(d.England[l])), 34, c)
		w = math.Max(w, text(img, x, 410, s, 16, txt3))
		x += w + 44
	}
}
