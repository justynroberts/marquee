package dashboard

import (
	"testing"
	"time"

	"github.com/justynroberts/marquee/internal/feeds"
)

func TestActionsFrame(t *testing.T) {
	now := time.Date(2026, 12, 19, 7, 0, 0, 0, time.UTC)
	days := make([]float64, 31)
	for i := 0; i < 19; i++ {
		days[i] = float64(40 + (i*37)%160)
	}
	for _, c := range []struct {
		name string
		used float64
		net  float64
	}{{"actions", 1180, 0}, {"actions-paused", 2201, 0}, {"actions-billed", 2600, 3.6}, {"actions-nearly", 1995, 0}} {
		u := &feeds.ActionsUsage{Login: "justynroberts", Plan: "free", Month: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			Included: 2000, Used: c.used, Gross: 41.75, Net: c.net, Days: days,
			Repos: []feeds.ActionsRepo{{Name: "klaxon", Private: true, Minutes: 1552, Gross: 9.32}, {Name: "gloop", Private: true, Minutes: 532, Gross: 1.96}, {Name: "pagerduty-automation", Private: true, Minutes: 111, Gross: 0.67}, {Name: "FinCut", Private: false, Minutes: 4875, Gross: 29.25}}}
		a := NewActionsMinutes()
		a.fetch = func() (*feeds.ActionsUsage, error) { return u, nil }
		var img = a.Frame(0, 0, now)
		for i := 0; i < 200; i++ {
			if _, _, ok, _ := a.poll.get("", func(string) (*feeds.ActionsUsage, error) { return u, nil }); ok {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		for i := 0; i < 30; i++ {
			img = a.Frame(float64(i)/10, 0.1, now)
		}
		if n := toolsLit(img); n < 20000 {
			t.Errorf("%s: %d lit", c.name, n)
		}
		if s, alarm := actionsState(u); (c.used >= 1900 || c.net > 0) != alarm || (alarm && s == "") {
			t.Errorf("%s: state %q %v", c.name, s, alarm)
		}
		toolsSave(t, c.name, img)
	}
}
