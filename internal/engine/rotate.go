package engine

import (
	"fmt"
	"image"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Rotations play a set of screens in a shuffled order, so the panel keeps changing. Every screen
// in the set shows once before any comes round again, the order is new each time round, and two
// screens from the same menu section never follow each other while there is a choice. A set is
// programs and whole sections (@space), so a screen added to a section later joins in by itself.

// Rotation is one set.
type Rotation struct {
	Name        string   // as played, after "rotate:"
	Items       []string // programs, or @section
	Description string
}

// Rotations are the built-in sets.
var Rotations = []Rotation{
	{"everything", []string{"@clocks", "@time", "@weather", "@space", "@news", "@live", "@claude", "@diary", "@scene"},
		"A bit of everything: every section but the camera, sound and music, never two alike in a row"},
	{"home", []string{"weather", "rain", "radar", "rivers", "air", "sun", "agile", "grid", "trains", "flights", "calendar", "countdown", "bigclock", "wordclock", "naturediary"},
		"Round the house: weather, rain radar, electricity prices, trains, rivers, the calendar"},
	{"work", []string{"repos", "actions", "exploits", "status", "netwatch", "claude", "claudelimits", "claudelive", "dashboard", "widgets", "headlines", "worldclock", "progress"},
		"Working day: repositories, exploited vulnerabilities, service status, Claude, headlines"},
	{"space", []string{"@space", "moon", "aurora", "daynight"},
		"Out there: the Voyagers, deep space dishes, the Sun, asteroids, the whole Earth, launches"},
	{"news", []string{"@news", "wikilive", "newsdiary", "quakes", "markets", "fx"},
		"What is happening: headlines, on this day, live Wikipedia, quakes and markets"},
	{"clocks", []string{"@clocks"}, "Every clock in turn"},
	{"calm", []string{"earth", "orrery", "moon", "voyager", "naturediary", "commonplace", "dialclock", "swarmclock", "nixieclock", "aquarium", "interference", "plasma", "flock", "sunwatch"},
		"Slow and quiet: the Earth turning, the moon, diaries, gentle scenes"},
	{"claude", []string{"@claude", "claudediary"}, "Everything about Claude Code"},
}

const (
	rotatePrefix  = "rotate:"
	rotateSeconds = 45.0
	rotateFade    = 0.6
	rotateWarm    = 12.0 // seconds before its turn that the next screen starts fetching
	rotateKept    = 12   // screens kept alive between turns, so a small set doesn't refetch each time
)

// RotateFile is the user's own sets.
func (e *Engine) RotateFile() string { return filepath.Join(e.paths.Dir, "rotate.txt") }

var rotateSlug = regexp.MustCompile(`[^a-z0-9]+`)

// ParseRotations reads rotate.txt: "Name = item, item, @section" a line, and "seconds = 30" for
// how long each screen stays (0 when not given).
func ParseRotations(text string) (sets []Rotation, seconds float64, err error) {
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		name := strings.Trim(rotateSlug.ReplaceAllString(strings.ToLower(k), "-"), "-")
		if !ok || name == "" {
			return nil, 0, fmt.Errorf("not Name = screens: %s", l)
		}
		if name == "seconds" {
			if seconds, err = strconv.ParseFloat(strings.TrimSpace(v), 64); err != nil || seconds < 5 || seconds > 3600 {
				return nil, 0, fmt.Errorf("seconds is a number from 5 to 3600")
			}
			continue
		}
		var items []string
		for _, i := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' }) {
			if i = strings.TrimSpace(i); i != "" {
				items = append(items, i)
			}
		}
		if len(items) == 0 {
			return nil, 0, fmt.Errorf("%s has no screens", name)
		}
		sets = append(sets, Rotation{name, items, strings.Join(items, ", ")})
	}
	return sets, seconds, nil
}

// rotations is the user's sets and the built-in ones; a set of the user's replaces a built-in of
// the same name.
func (e *Engine) rotations() ([]Rotation, float64) {
	b, _ := os.ReadFile(e.RotateFile())
	own, secs, err := ParseRotations(string(b))
	if err != nil {
		own, secs = nil, 0
	}
	if secs == 0 {
		secs = rotateSeconds
	}
	have := map[string]bool{}
	var out []Rotation
	for _, r := range append(own, Rotations...) {
		if !have[r.Name] {
			have[r.Name] = true
			out = append(out, r)
		}
	}
	return out, secs
}

func (e *Engine) rotation(name string) (Rotation, float64, bool) {
	name = strings.TrimPrefix(name, rotatePrefix)
	if name == "rotate" {
		name = "everything"
	}
	rs, secs := e.rotations()
	for _, r := range rs {
		if r.Name == name {
			return r, secs, true
		}
	}
	return Rotation{}, 0, false
}

func isRotation(name string) bool { return name == "rotate" || strings.HasPrefix(name, rotatePrefix) }

type rotateItem struct{ name, group string }

// rotateItems turns a set into the programs to play. unknown lists what isn't a program or section.
func (e *Engine) rotateItems(r Rotation) (out []rotateItem, unknown []string) {
	group := map[string]string{}
	sections := map[string][]string{}
	for _, p := range e.Programs() {
		if p.Group == "playlist" || p.Group == "rotate" {
			continue // sets hold screens, not other sets
		}
		group[p.Name] = p.Group
		sections[p.Group] = append(sections[p.Group], p.Name)
	}
	seen := map[string]bool{}
	add := func(n string, asked bool) {
		if seen[n] || !asked && !e.rotateWorks(n) {
			return
		}
		seen[n] = true
		out = append(out, rotateItem{n, group[n]})
	}
	builtin := r.Description != strings.Join(r.Items, ", ")
	for _, i := range r.Items {
		if s, ok := strings.CutPrefix(i, "@"); ok {
			if len(sections[s]) == 0 {
				unknown = append(unknown, i)
			}
			for _, n := range sections[s] {
				add(n, false)
			}
		} else if _, ok := group[i]; ok {
			add(i, !builtin)
		} else {
			unknown = append(unknown, i)
		}
	}
	return out, unknown
}

// rotateWorks leaves out screens with nothing to show here, unless a set names them itself.
func (e *Engine) rotateWorks(name string) bool {
	switch name {
	case "trains":
		return e.trainToken() != ""
	case "widgets":
		return len(e.Widgets()) > 0
	case "pomodoro":
		return false // starting a focus session is yours to choose
	}
	return true
}

// rotateOrder shuffles items, keeping two of a section apart while it can. last is the screen
// showing now, which won't come first if there is another.
func rotateOrder(items []rotateItem, last rotateItem) []rotateItem {
	left := append([]rotateItem(nil), items...)
	rand.Shuffle(len(left), func(i, j int) { left[i], left[j] = left[j], left[i] })
	out := make([]rotateItem, 0, len(left))
	for len(left) > 0 {
		count := map[string]int{}
		for _, i := range left {
			count[i.group]++
		}
		// any section with more than half of what's left has to go now, or it will meet itself
		best, weight := -1, 0.0
		for i, it := range left {
			if it.name == last.name && len(left) > 1 {
				continue
			}
			w := rand.Float64()
			if it.group != last.group {
				w += 10
				if count[it.group]*2 > len(left) {
					w += 10
				}
			}
			if best < 0 || w > weight {
				best, weight = i, w
			}
		}
		last = left[best]
		out = append(out, last)
		left = append(left[:best], left[best+1:]...)
	}
	return out
}

// liveScreen is a full-resolution screen kept between its turns; its clock runs on from turn to
// turn, so it never sees time go backwards.
type liveScreen struct {
	p    *fullRes
	t    float64
	used int
}

type rotateProgram struct {
	e    *Engine
	name string
	set  Rotation
	per  float64

	queue []rotateItem
	cur   rotateItem
	prog  Program     // the screen showing, when it isn't a kept one
	live  *liveScreen // the screen showing, when it is
	t0    float64
	seen  float64
	warm  int // how many times the next screen has been warmed
	turns int
	kept  map[string]*liveScreen
	from  *image.RGBA // the last frame of the screen before, to fade from
	out   *image.RGBA
	prev  *image.RGBA
}

func (p *rotateProgram) Name() string            { return p.name }
func (p *rotateProgram) Interval() time.Duration { return 0 }

func (p *rotateProgram) refill() bool {
	if len(p.queue) == 0 {
		items, _ := p.e.rotateItems(p.set)
		p.queue = rotateOrder(items, p.cur)
	}
	return len(p.queue) > 0
}

// screen finds or makes a kept screen; nil if the program isn't one that can be kept.
func (p *rotateProgram) screen(name string) *liveScreen {
	if l := p.kept[name]; l != nil {
		return l
	}
	m, err := p.e.makeScene(name, 0)
	if err != nil {
		return nil
	}
	f, ok := m.(*fullRes)
	if !ok {
		return nil
	}
	l := &liveScreen{p: f, used: p.turns}
	p.kept[name] = l
	if len(p.kept) > rotateKept {
		old := ""
		for n, k := range p.kept {
			if k != l && k != p.live && (old == "" || k.used < p.kept[old].used) {
				old = n
			}
		}
		delete(p.kept, old)
	}
	return l
}

// next moves to the next screen that can be made.
func (p *rotateProgram) next(t float64) bool {
	for range 20 {
		if !p.refill() {
			return false
		}
		it := p.queue[0]
		p.queue = p.queue[1:]
		p.turns++
		l := p.screen(it.name)
		var m Program
		if l == nil {
			var err error
			if m, err = p.e.makeItem(it.name, p.per); err != nil {
				continue
			}
		} else {
			l.used = p.turns
		}
		p.cur, p.live, p.prog, p.t0, p.warm = it, l, m, t, 0
		p.e.showing.Store(it.name)
		return true
	}
	return false
}

func (p *rotateProgram) Frame(t, dt float64) *image.RGBA {
	if p.kept == nil {
		p.kept = map[string]*liveScreen{}
	}
	for range 5 {
		started := p.live != nil || p.prog != nil
		if !started || t-p.t0 >= p.per && p.live != nil {
			if p.prev != nil {
				p.from = copyFrame(p.from, p.prev) // screens reuse their frames
			}
			if !p.next(t) {
				return nil
			}
			dt = 0
		}
		var img *image.RGBA
		if p.live != nil {
			p.live.t += dt
			img = p.live.p.Frame(p.live.t, dt)
		} else {
			img = p.prog.Frame(t-p.t0, dt)
		}
		if img == nil { // it finished by itself
			if p.prev != nil {
				p.from = copyFrame(p.from, p.prev)
			}
			p.live, p.prog = nil, nil
			continue
		}
		p.warmNext(t)
		if k := (t - p.t0) / rotateFade; p.from != nil && k < 1 && p.from.Bounds() == img.Bounds() {
			p.out = mixFrames(p.out, p.from, img, k)
			p.prev = p.out
		} else {
			p.prev = img
		}
		return p.prev
	}
	return nil
}

// warmNext draws the next screen unseen, so it has its data by the time it shows: twice, as some
// screens have to find out where they are before they can ask about it.
func (p *rotateProgram) warmNext(t float64) {
	lead := min(rotateWarm, p.per/2)
	if p.warm == 2 || p.per-(t-p.t0) > lead*float64(2-p.warm)/2 {
		return
	}
	p.warm++
	if !p.refill() {
		return
	}
	n := p.queue[0].name
	if n == p.cur.name || p.kept[n] != nil && p.kept[n].t > 0 {
		return
	}
	if l := p.screen(n); l != nil {
		l.p.Frame(l.t, 0)
	}
}

func copyFrame(dst, src *image.RGBA) *image.RGBA {
	if dst == src {
		return dst
	}
	if dst == nil || dst.Bounds() != src.Bounds() {
		dst = image.NewRGBA(src.Bounds())
	}
	copy(dst.Pix, src.Pix)
	return dst
}

func mixFrames(dst, a, b *image.RGBA, k float64) *image.RGBA {
	if dst == nil || dst.Bounds() != a.Bounds() {
		dst = image.NewRGBA(a.Bounds())
	}
	kb := uint32(k * 256)
	ka := 256 - kb
	d, pa, pb := dst.Pix, a.Pix[:len(dst.Pix)], b.Pix[:len(dst.Pix)]
	for i := range d {
		d[i] = uint8((uint32(pa[i])*ka + uint32(pb[i])*kb) >> 8)
	}
	return dst
}
