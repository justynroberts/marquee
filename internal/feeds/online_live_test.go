package feeds

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveFeeds asks the real services; run with LIVE_FEEDS=1 to check nothing has moved.
func TestLiveFeeds(t *testing.T) {
	if os.Getenv("LIVE_FEEDS") == "" {
		t.Skip("set LIVE_FEEDS=1 to ask the real services")
	}
	try := func(name string, f func() (any, error)) {
		t.Run(name, func(t *testing.T) {
			at := time.Now()
			v, err := f()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%.1fs %v", time.Since(at).Seconds(), v)
		})
	}
	try("dsn", func() (any, error) { v, err := FetchDSN(); return v, err })
	try("asteroids", func() (any, error) { v, err := FetchAsteroids(); return v[:min(3, len(v))], err })
	try("solar", func() (any, error) {
		v, err := FetchSolar()
		if err != nil {
			return nil, err
		}
		return []any{v.Wind, v.Bt, v.Bz, v.Spots, len(v.XRay), len(v.Flares)}, nil
	})
	try("sun", func() (any, error) { v, err := FetchSun(); return len(v), err })
	try("earth", func() (any, error) { v, err := FetchEarth(); return len(v), err })
	try("radar", func() (any, error) { v, err := (&RadarFetcher{}).Fetch(51.5, -0.13, 1400, 462, 7); return len(v), err })
	try("agile", func() (any, error) { v, err := FetchAgile("SW1A"); return v, err })
	try("rivers", func() (any, error) { v, err := FetchRivers(51.5, -0.4, 5); return v, err })
	try("exploits", func() (any, error) { v, err := FetchExploits(); return v[:min(2, len(v))], err })
	try("repos", func() (any, error) { v, err := FetchRepos([]string{"justynroberts"}, 7); return v, err })
	try("wiki", func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var es []WikiEdit
		_ = StreamWiki(ctx, func(e WikiEdit) { es = append(es, e) })
		return []any{len(es), es[:min(3, len(es))]}, nil
	})
}
