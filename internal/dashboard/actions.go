package dashboard

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"github.com/justynroberts/marquee/internal/feeds"
)

// ActionsMinutes is GitHub Actions spend for the GitHub CLI's account: on the left what this
// month will be billed; in the middle the private repositories' free minutes as a fuel bar with
// a pace mark for how far through the month we are, and the minutes a day under it; on the right
// the repositories that used them. Once the free minutes run out without a payment method,
// GitHub stops private builds rather than billing, and the screen says so.

type ActionsMinutes struct {
	poll  poller[*feeds.ActionsUsage]
	fetch func() (*feeds.ActionsUsage, error)
	cache frameCache
	shown float64 // eased fill, 0..1
	want  float64
	alarm bool
}

func NewActionsMinutes() *ActionsMinutes {
	// the billing report updates a few times an hour at most
	return &ActionsMinutes{poll: poller[*feeds.ActionsUsage]{every: 15 * time.Minute}, fetch: feeds.FetchActionsUsage}
}

const (
	amX0   = 340
	amX1   = 1430
	amBar  = 150
	amBarH = 40
)

func (a *ActionsMinutes) Frame(t, dt float64, now time.Time) *image.RGBA {
	u, got, ok, err := a.poll.get("", func(string) (*feeds.ActionsUsage, error) { return a.fetch() })
	if !ok {
		return waitMessage(&a.cache, "GITHUB ACTIONS MINUTES", err)
	}
	img := a.cache.get(fmt.Sprint(got.UnixNano(), now.Format("15:04")), func(img *image.RGBA) { a.base(img, u, got, now) })
	a.shown += (a.want - a.shown) * math.Min(1, dt*2)
	y := 30 + amBar
	w := float64(amX1 - amX0)
	used := int(w * math.Min(1, a.shown))
	col := ramp(a.shown*1.25 - 0.25)
	if a.alarm {
		col = mix(col, txt, 0.25*(0.5+0.5*math.Sin(t*4)))
	}
	rect(img, amX0, y, amX0+used, y+amBarH, mix(bg, col, 0.9))
	if used < int(w) {
		rect(img, amX0+used, y, amX0+used+4, y+amBarH, txt)
	}
	return img
}

// actionsState is the one-line verdict and its colour.
func actionsState(u *feeds.ActionsUsage) (string, bool) {
	switch {
	case u.Net >= 0.005:
		return "BEING BILLED", true
	case u.Over():
		return "FREE MINUTES USED · BUILDS PAUSED", true
	case u.Included > 0 && u.Left() <= u.Included*0.05:
		// GitHub's report lags the runners, so builds can stop before this reaches zero
		return commas(int64(math.Ceil(u.Left()))) + " LEFT · BUILDS MAY PAUSE", true
	}
	return "", false
}

func dollars(v float64) string {
	if v >= 1000 {
		return "$" + commas(int64(math.Round(v)))
	}
	return fmt.Sprintf("$%.2f", v)
}

func (a *ActionsMinutes) base(img *image.RGBA, u *feeds.ActionsUsage, got, now time.Time) {
	frac := 0.0
	if u.Included > 0 {
		frac = u.Used / u.Included
	}
	a.want = frac
	state, alarm := actionsState(u)
	a.alarm = alarm

	// left: the bill
	cx := 160.0
	bill := dollars(u.Net)
	bc := green
	if u.Net >= 0.005 {
		bc = hot
	}
	text(img, cx-measure(bill, 76)/2, 70, bill, 76, bc)
	s := "BILLED IN " + strings.ToUpper(u.Month.Format("January"))
	text(img, cx-measure(s, 20)/2, 170, fit(s, 20, 300), 20, cyan)
	s = "LIST PRICE " + dollars(u.Gross)
	text(img, cx-measure(s, 20)/2, 204, s, 20, txt2)
	if u.Gross-u.Net >= 0.005 {
		s = "ALL BUT " + dollars(u.Net) + " FREE"
		if u.Net < 0.005 {
			s = "ALL OF IT FREE"
		}
		text(img, cx-measure(s, 20)/2, 236, s, 20, txt3)
	}
	s = strings.ToUpper(u.Login)
	text(img, cx-measure(fit(s, 20, 300), 20)/2, 360, fit(s, 20, 300), 20, txt2)
	s = strings.ToUpper(u.Plan) + " PLAN · AS OF " + got.Format("15:04")
	if u.Plan == "" {
		s = "AS OF " + got.Format("15:04")
	}
	text(img, cx-measure(fit(s, 18, 300), 18)/2, 392, fit(s, 18, 300), 18, txt3)
	wideLine(img, amX0-34, pad, amX0-34, H-pad, line, 2)

	// middle: the free minutes
	y := 30
	text(img, amX0, y, "FREE ACTIONS MINUTES  PRIVATE REPOS", 22, cyan)
	col := green
	switch {
	case frac >= 0.9:
		col = hot
	case frac >= 0.7:
		col = amber
	}
	n := commas(int64(math.Round(u.Used)))
	x := text(img, amX0, y+30, n, 100, col)
	text(img, amX0+x+16, y+78, "OF "+commas(int64(u.Included)), 40, txt2)

	reset := u.Resets()
	r1 := "RESETS IN " + untilShort(reset.Sub(now))
	r2 := strings.ToUpper(reset.Local().Format("Mon 2 Jan"))
	text(img, amX1-measure(r1, 34), y+44, r1, 34, txt)
	text(img, amX1-measure(r2, 24), y+92, r2, 24, txt3)

	by := y + amBar
	rect(img, amX0, by, amX1, by+amBarH, mix(bg, line, 0.8))
	for q := 1; q < 4; q++ {
		qx := amX0 + (amX1-amX0)*q/4
		rect(img, qx-1, by+amBarH-8, qx+1, by+amBarH, txt3)
	}
	// pace: how far through the month we are
	span := reset.Sub(u.Month).Seconds()
	p := math.Max(0, math.Min(1, now.Sub(u.Month).Seconds()/span))
	px := amX0 + int(float64(amX1-amX0)*p)
	rect(img, px-2, by-10, px+2, by+amBarH+10, txt)
	msg, mc := "ON PACE", green
	switch d := frac - p; {
	case state != "":
		msg, mc = state, hot
	case d > 0.08:
		msg, mc = "AHEAD OF PACE", amber
	case d < -0.08:
		msg, mc = "UNDER PACE", green
	}
	mx := float64(px) - measure(msg, 20)/2
	mx = math.Max(amX0, math.Min(float64(amX1)-measure(msg, 20), mx))
	if state != "" {
		mx = float64(amX1) - measure(msg, 20) // a long warning sits under the reset time, clear of the figure
	}
	text(img, mx, by-34, msg, 20, mc)

	// minutes a day, under the bar
	dy0, dy1 := by+amBarH+44, H-pad-22
	text(img, amX0, dy0-30, "PRIVATE MINUTES A DAY", 18, txt3)
	top := 1.0
	for _, v := range u.Days {
		top = math.Max(top, v)
	}
	today := now.UTC().Day() - 1
	slot := float64(amX1-amX0) / float64(len(u.Days))
	for i, v := range u.Days {
		bx := amX0 + int(float64(i)*slot)
		bw := max(int(slot)-6, 4)
		c := mix(bg, cyan, 0.75)
		switch {
		case i == today:
			c = amber
		case i > today:
			c = mix(bg, line, 0.8)
		}
		h := int(float64(dy1-dy0) * v / top)
		if i <= today {
			h = max(h, 2)
		} else {
			h = 2
		}
		rect(img, bx, dy1-h, bx+bw, dy1, c)
		if i == 0 || (i+1)%5 == 0 {
			l := fmt.Sprint(i + 1)
			text(img, float64(bx)+float64(bw)/2-measure(l, 16)/2, dy1+4, l, 16, txt3)
		}
	}
	m := commas(int64(math.Round(top)))
	text(img, amX1-measure(m+" MAX", 18), dy0-30, m+" MAX", 18, txt3)

	// right: where the minutes went
	x0, x1 := 1500, W-pad
	wideLine(img, x0-34, pad, x0-34, H-pad, line, 2)
	text(img, float64(x0), 30, "MINUTES BY REPO", 22, cyan)
	ry := 74
	for _, r := range u.Repos {
		if ry > H-60 {
			break
		}
		v := commas(int64(math.Round(r.Minutes)))
		vc := amber
		if !r.Private {
			v, vc = v+" FREE", txt3
		}
		name := fit(strings.ToUpper(r.Name), 24, float64(x1-x0)-measure(v, 24)-20)
		nc := txt2
		if !r.Private {
			nc = txt3
		}
		text(img, float64(x0), ry, name, 24, nc)
		text(img, float64(x1)-measure(v, 24), ry, v, 24, vc)
		if r.Private && u.Included > 0 {
			rect(img, x0, ry+34, x1, ry+39, mix(bg, line, 0.8))
			rect(img, x0, ry+34, x0+int(float64(x1-x0)*math.Min(1, r.Minutes/u.Included)), ry+39, amber)
		}
		ry += 54
	}
	if len(u.Repos) == 0 {
		text(img, float64(x0), ry, "NO BUILDS THIS MONTH", 24, txt3)
	}
}
