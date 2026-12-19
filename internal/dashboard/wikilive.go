package dashboard

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"sort"
	"sync"
	"time"

	"github.com/justynroberts/marquee/internal/feeds"
)

// WikiLive is every article edit people make to Wikipedia, as they make it: each a ripple as
// big as the change, green for words added, violet for words taken away, amber for an article
// that did not exist a moment ago. The stream is only open while the screen is showing.
type WikiLive struct {
	stream func(context.Context, func(feeds.WikiEdit)) error

	mu      sync.Mutex
	seen    time.Time // the last frame
	running bool
	err     error
	queue   []feeds.WikiEdit

	drops []wikiDrop
	times []float64 // when recent edits came, for the rate
	langs map[string]int
	total int
	big   feeds.WikiEdit
	since float64
	began bool
	cache frameCache
}

type wikiDrop struct {
	x, y, r, born float64
	c             color.RGBA
	label         string
}

func NewWikiLive() *WikiLive {
	return &WikiLive{stream: feeds.StreamWiki, langs: map[string]int{}}
}

const (
	wkIdle = 20 * time.Second // the stream closes this long after the last frame
	wkLife = 7.0              // seconds a ripple lasts
	wkX    = 1500
)

var wikiLangs = map[string]string{
	"en": "English", "de": "German", "fr": "French", "es": "Spanish", "it": "Italian", "ru": "Russian", "ja": "Japanese",
	"zh": "Chinese", "pt": "Portuguese", "pl": "Polish", "nl": "Dutch", "ar": "Arabic", "fa": "Persian", "uk": "Ukrainian",
	"sv": "Swedish", "tr": "Turkish", "he": "Hebrew", "ko": "Korean", "cs": "Czech", "vi": "Vietnamese", "id": "Indonesian",
	"fi": "Finnish", "hu": "Hungarian", "no": "Norwegian", "ca": "Catalan", "ro": "Romanian", "el": "Greek", "da": "Danish",
	"hy": "Armenian", "sr": "Serbian", "bg": "Bulgarian", "eu": "Basque", "cy": "Welsh", "simple": "Simple English",
	"uz": "Uzbek", "hi": "Hindi", "bn": "Bengali", "ta": "Tamil", "th": "Thai", "az": "Azerbaijani", "ka": "Georgian",
	"be": "Belarusian", "sk": "Slovak", "hr": "Croatian", "lt": "Lithuanian", "sl": "Slovenian", "et": "Estonian", "gl": "Galician", "as": "Assamese", "mr": "Marathi", "te": "Telugu", "ml": "Malayalam", "kn": "Kannada", "gu": "Gujarati",
	"pa": "Punjabi", "ur": "Urdu", "ne": "Nepali", "si": "Sinhala", "my": "Burmese", "km": "Khmer", "lv": "Latvian", "mk": "Macedonian",
	"sq": "Albanian", "kk": "Kazakh", "tt": "Tatar", "ms": "Malay", "tl": "Tagalog", "sw": "Swahili", "af": "Afrikaans", "ga": "Irish",
	"gd": "Scottish Gaelic", "is": "Icelandic", "la": "Latin", "eo": "Esperanto", "arz": "Egyptian Arabic", "sh": "Serbo-Croatian",
	"mn": "Mongolian", "ckb": "Central Kurdish",
}

// open keeps the stream running while frames are being asked for.
func (w *WikiLive) open() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seen = time.Now()
	if w.running {
		return
	}
	w.running = true
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		idle := func() bool {
			w.mu.Lock()
			defer w.mu.Unlock()
			return time.Since(w.seen) > wkIdle
		}
		go func() {
			for ctx.Err() == nil {
				if idle() {
					cancel()
				}
				time.Sleep(time.Second)
			}
		}()
		for ctx.Err() == nil {
			err := w.stream(ctx, func(e feeds.WikiEdit) {
				w.mu.Lock()
				defer w.mu.Unlock()
				w.err = nil
				if len(w.queue) < 200 {
					w.queue = append(w.queue, e)
				}
			})
			w.mu.Lock()
			w.err = err
			w.mu.Unlock()
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second): // Wikimedia drops long connections: join again
			}
		}
		w.mu.Lock()
		w.running, w.err = false, nil
		w.mu.Unlock()
	}()
}

// wikiDrawable reports whether the face has every character, so no title shows as boxes.
func wikiDrawable(s string) bool {
	f := face(20)
	if f == nil {
		return false
	}
	for _, g := range f.Shape(s) {
		if g.ID == 0 {
			return false
		}
	}
	return true
}

func wikiLang(code string) string {
	if n, ok := wikiLangs[code]; ok {
		return n
	}
	return code
}

func (w *WikiLive) add(e feeds.WikiEdit, t float64) {
	w.total++
	w.times = append(w.times, t)
	w.langs[e.Lang]++
	if math.Abs(float64(e.Delta)) > math.Abs(float64(w.big.Delta)) {
		w.big = e
	}
	d := wikiDrop{born: t, c: green, r: math.Max(8, math.Min(78, 4.2*math.Pow(math.Abs(float64(e.Delta))+1, 0.38)))}
	if e.New {
		d.c = amber
	} else if e.Delta < 0 {
		d.c = violet
	}
	name := ""
	if wikiDrawable(e.Title) {
		name = fit(e.Title, 20, 420)
	}
	lw := measure(name, 20)
	// somewhere its title won't sit on another's; without a title if there is no room
	for try := 0; ; try++ {
		d.x, d.y = 50+rand.Float64()*(wkX-140), 50+rand.Float64()*(H-100)
		if name == "" || try == 30 {
			break
		}
		if d.x+14+lw > wkX-50 {
			continue
		}
		clash := false
		for _, o := range w.drops {
			if o.label != "" && math.Abs(o.y-d.y) < 28 && d.x < o.x+20+measure(o.label, 20) && o.x < d.x+20+lw {
				clash = true
				break
			}
		}
		if !clash {
			d.label = name
			break
		}
	}
	w.drops = append(w.drops, d)
}

func (w *WikiLive) Frame(t, dt float64, now time.Time) *image.RGBA {
	w.open()
	w.mu.Lock()
	q, err := w.queue, w.err
	w.queue = nil
	w.mu.Unlock()
	if !w.began {
		if len(q) == 0 {
			return waitMessage(&w.cache, "WIKIPEDIA", err)
		}
		w.began, w.since = true, t
	}
	for _, e := range q {
		w.add(e, t)
	}
	keep := w.drops[:0]
	for _, d := range w.drops {
		if t-d.born < wkLife {
			keep = append(keep, d)
		}
	}
	w.drops = keep
	for len(w.times) > 0 && t-w.times[0] > 60 {
		w.times = w.times[1:]
	}
	img := w.cache.get("base", func(img *image.RGBA) {
		vrule(img, wkX-30)
		head(img, wkX, pad-4, "Wikipedia, live", W-pad-wkX)
	})
	for _, d := range w.drops {
		a := (t - d.born) / wkLife
		k := 1 - a
		r := d.r * (1 - math.Pow(1-math.Min(1, a*3.5), 3)) // out fast, then still
		for _, q := range []float64{1, 0.62} {
			if r*q > 3 && d.x+r*q < wkX-34 {
				ring(img, int(d.x), int(d.y), r*q, mix(bg, d.c, k*0.85*q))
			}
		}
		disc(img, d.x, d.y, 4, mix(bg, d.c, k))
	}
	for _, d := range w.drops {
		if d.label != "" {
			a := (t - d.born) / wkLife
			text(img, d.x+12, int(d.y)-12, d.label, 20, mix(bg, txt, clamp01(math.Min(a*12, (1-a)*2.2))))
		}
	}

	span := math.Min(60, math.Max(5, t-w.since))
	x := float64(wkX)
	n := text(img, x, 70, fmt.Sprintf("%.0f", float64(len(w.times))/span*60), 64, amber)
	text(img, x+n+14, 106, "a minute", 20, txt2)
	type lc struct {
		l string
		n int
	}
	var ls []lc
	for l, n := range w.langs {
		ls = append(ls, lc{l, n})
	}
	sort.Slice(ls, func(i, j int) bool { return ls[i].n > ls[j].n || ls[i].n == ls[j].n && ls[i].l < ls[j].l })
	y := 160
	for _, l := range ls[:min(len(ls), 5)] {
		text(img, x, y, fit(wikiLang(l.l), 18, 170), 18, txt2)
		f := float64(l.n) / float64(ls[0].n)
		rect(img, wkX+180, y+5, wkX+180+int(f*130), y+17, mix(bg, cyan, 0.8))
		text(img, W-pad-measure(commas(int64(l.n)), 18), y, commas(int64(l.n)), 18, txt3)
		y += 30
	}
	text(img, x, 326, "Biggest change", 18, txt3)
	if title := w.big.Title; title != "" {
		if !wikiDrawable(title) {
			title = "on the " + wikiLang(w.big.Lang) + " Wikipedia"
		}
		text(img, x, 348, fit(title, 20, W-pad-wkX), 20, txt)
		text(img, x, 374, fmt.Sprintf("%+d bytes", w.big.Delta), 18, txt2)
	}
	lx := x
	for _, l := range []struct {
		s string
		c color.RGBA
	}{{"added", green}, {"cut", violet}, {"new", amber}} {
		disc(img, lx+5, 420, 5, l.c)
		lx += 18 + text(img, lx+16, 410, l.s, 16, txt3) + 18
	}
	return img
}
