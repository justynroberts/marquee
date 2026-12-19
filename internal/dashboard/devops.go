package dashboard

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/justynroberts/marquee/internal/feeds"
)

// ---------------------------------------------------------------- exploits

// Exploits is the software holes known to be under attack, from CISA's catalogue: the newest,
// how many a week, and which ransomware crews use.
type Exploits struct {
	fetch func() ([]feeds.Exploit, error)
	poll  poller[[]feeds.Exploit]
	cache frameCache
}

func NewExploits() *Exploits {
	return &Exploits{fetch: feeds.FetchExploits, poll: poller[[]feeds.Exploit]{every: 3 * time.Hour}}
}

// exWeeks counts entries added in each of the last n weeks, this week last.
func exWeeks(es []feeds.Exploit, n int, now time.Time) []int {
	out := make([]int, n)
	for _, e := range es {
		w := int(now.Sub(e.Added).Hours() / 24 / 7)
		if w >= 0 && w < n {
			out[n-1-w]++
		}
	}
	return out
}

func exAgo(at, now time.Time) string {
	switch d := int(now.Sub(at).Hours() / 24); {
	case d <= 0:
		return "today"
	case d == 1:
		return "yesterday"
	default:
		return fmt.Sprintf("%d days ago", d)
	}
}

// exTitle is the hole without the vendor and product the line already gives.
func exTitle(e feeds.Exploit) string {
	s := strings.TrimSpace(strings.TrimSuffix(e.Name, "Vulnerability"))
	for _, p := range []string{e.Vendor + " ", e.Product + " ", e.Product + " "} {
		s = strings.TrimPrefix(s, p)
	}
	return s
}

const exX = 470

func (x *Exploits) Frame(t, dt float64, now time.Time) *image.RGBA {
	es, got, ok, err := x.poll.get("", func(string) ([]feeds.Exploit, error) { return x.fetch() })
	if !ok {
		return waitMessage(&x.cache, "EXPLOITED VULNERABILITIES", err)
	}
	return x.cache.get(fmt.Sprint(got.UnixNano(), now.Format("2006-01-02")), func(img *image.RGBA) { exRender(img, es, now) })
}

func exRender(img *image.RGBA, es []feeds.Exploit, now time.Time) {
	head(img, pad, pad-4, "under attack", exX-pad-50)
	weeks := exWeeks(es, 26, now)
	month, ransom := 0, 0
	for _, e := range es {
		if now.Sub(e.Added) < 30*24*time.Hour {
			month++
			if e.Ransomware {
				ransom++
			}
		}
	}
	text(img, pad, 72, commas(int64(month)), 84, amber)
	text(img, pad, 166, "exploited holes added", 20, txt2)
	text(img, pad, 192, "in the last 30 days", 20, txt2)
	if ransom > 0 {
		text(img, pad, 224, fmt.Sprintf("%d used by ransomware", ransom), 20, hot)
	}
	top := 1
	for _, n := range weeks {
		top = max(top, n)
	}
	for i, n := range weeks {
		bx := pad + i*15
		c := mix(bg, cyan, 0.7)
		if i == len(weeks)-1 {
			c = amber
		}
		rect(img, bx, 396-max(n*110/top, 1), bx+10, 396, c)
	}
	text(img, pad, 406, "a week, over six months", 16, txt3)
	vrule(img, exX-30)

	y := pad - 6
	for _, e := range es[:min(len(es), 7)] {
		c := txt
		name := e.Vendor
		if !strings.EqualFold(e.Vendor, e.Product) {
			name += " " + e.Product
		}
		w := text(img, exX, y, fit(name, 26, 900), 26, c)
		if e.Ransomware {
			text(img, exX+w+16, y+5, "ransomware", 18, hot)
		}
		text(img, exX, y+31, fit(exTitle(e), 18, 1000), 18, txt2)
		ago := exAgo(e.Added, now)
		text(img, W-pad-measure(ago, 20), y+3, ago, 20, amber)
		text(img, W-pad-measure(e.CVE, 16), y+32, e.CVE, 16, txt3)
		y += 59
	}
}

// ---------------------------------------------------------------- repos

// RepoWatch is GitHub repositories: the last push, whether the build passed, open issues and
// stars, and a fortnight of activity.
type RepoWatch struct {
	names func() []string
	fetch func([]string, int) (*feeds.Repos, error)
	poll  poller[*feeds.Repos]
	cache frameCache
}

func NewRepoWatch(names func() []string) *RepoWatch {
	// 20 minutes keeps well inside GitHub's 60 keyless requests an hour
	return &RepoWatch{names: names, fetch: feeds.FetchRepos, poll: poller[*feeds.Repos]{every: 20 * time.Minute}}
}

// DefaultRepos is what the screen shows until github.txt names others.
var DefaultRepos = []string{"justynroberts/marquee"}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}(/[A-Za-z0-9._-]{1,100})?$`)

// ParseRepos reads github.txt: an owner or owner/repo a line. bad lists lines it can't use.
func ParseRepos(s string) (names, bad []string) {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		l = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(l, "https://"), "github.com/"), "/")
		if !repoRe.MatchString(l) {
			bad = append(bad, l)
		} else if len(names) < 8 {
			names = append(names, l)
		}
	}
	return
}

// LoadRepos is github.txt, or the default without one.
func LoadRepos(path string) []string {
	b, _ := os.ReadFile(path)
	if n, _ := ParseRepos(string(b)); len(n) > 0 {
		return n
	}
	return DefaultRepos
}

func repoCI(s string) (string, color.RGBA) {
	switch s {
	case "":
		return "no builds", mix(bg, txt3, 0.7)
	case "success":
		return "passing", green
	case "running":
		return "building", cyan
	case "failure", "timed_out", "startup_failure":
		return "failing", hot
	}
	return strings.ReplaceAll(s, "_", " "), amber
}

func repoAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

const rpX = 1440

func (r *RepoWatch) Frame(t, dt float64, now time.Time) *image.RGBA {
	d, got, ok, err := r.poll.get(strings.Join(r.names(), "\n"), func(k string) (*feeds.Repos, error) { return r.fetch(strings.Split(k, "\n"), 7) })
	if !ok {
		return waitMessage(&r.cache, "REPOSITORIES", err)
	}
	return r.cache.get(fmt.Sprint(got.UnixNano(), now.Format("15:04")), func(img *image.RGBA) { repoRender(img, d, now) })
}

func repoRender(img *image.RGBA, d *feeds.Repos, now time.Time) {
	head(img, pad, pad-4, "repositories", 400)
	for _, c := range []struct {
		x float64
		s string
	}{{720, "pushed"}, {930, "build"}, {1150, "open"}, {1270, "stars"}} {
		text(img, c.x, pad, c.s, 18, txt3)
	}
	y := 82
	for _, r := range d.List {
		_, name, _ := strings.Cut(r.Name, "/")
		w := text(img, pad, y, fit(name, 26, 500), 26, txt)
		if r.Language != "" && w < 520 {
			text(img, pad+w+14, y+6, fit(r.Language, 16, 640-w), 16, txt3)
		}
		c := txt2
		if now.Sub(r.Pushed) < 24*time.Hour {
			c = amber
		}
		text(img, 720, y+2, repoAgo(now.Sub(r.Pushed)), 22, c)
		s, cc := repoCI(r.CI)
		disc(img, 938, float64(y+15), 6, cc)
		text(img, 956, y+2, fit(s, 22, 180), 22, cc)
		oc := mix(bg, txt3, 0.7)
		if r.Open > 0 {
			oc = txt
		}
		text(img, 1150, y+2, commas(int64(r.Open)), 22, oc)
		text(img, 1270, y+2, commas(int64(r.Stars)), 22, txt2)
		y += 51
	}
	vrule(img, rpX-30)
	head(img, rpX, pad-4, d.Owner, W-pad-rpX)
	total, top, cut := 0, 1, false
	for _, n := range d.Days {
		if n < 0 {
			cut = true
			continue
		}
		total += n
		top = max(top, n)
	}
	n := commas(int64(total))
	if cut {
		n += "+" // GitHub only lists the latest few hundred
	}
	text(img, rpX, 74, n, 64, amber)
	text(img, rpX, 148, "public actions in two weeks", 20, txt2)
	for i, v := range d.Days {
		bx := rpX + i*31
		c := mix(bg, cyan, 0.75)
		if i == len(d.Days)-1 {
			c = amber
		}
		if v >= 0 {
			rect(img, bx, 392-max(v*190/top, 2), bx+23, 392, c)
		}
		l := now.AddDate(0, 0, i-len(d.Days)+1).Format("Mon")[:1]
		text(img, float64(bx+11)-measure(l, 16)/2, 400, l, 16, txt3)
	}
}
