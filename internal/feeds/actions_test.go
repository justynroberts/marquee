package feeds

import (
	"math"
	"testing"
	"time"
)

func TestParseActionsUsage(t *testing.T) {
	body := []byte(`{"usageItems":[
	 {"date":"2026-12-03T00:00:00Z","product":"actions","sku":"Actions Linux","quantity":100,"unitType":"Minutes","grossAmount":0.6,"netAmount":0,"repositoryName":"klaxon"},
	 {"date":"2026-12-04T00:00:00Z","product":"actions","sku":"Actions macOS 3-core","quantity":12,"unitType":"Minutes","grossAmount":0.74,"netAmount":0,"repositoryName":"gloop"},
	 {"date":"2026-12-04T00:00:00Z","product":"actions","sku":"Actions Windows","quantity":50,"unitType":"Minutes","grossAmount":0.5,"netAmount":0,"repositoryName":"FinCut"},
	 {"date":"2026-12-04T00:00:00Z","product":"actions","sku":"Actions storage","quantity":3,"unitType":"GigabyteHours","grossAmount":0.01,"netAmount":0.01,"repositoryName":"klaxon"},
	 {"date":"2026-12-05T00:00:00Z","product":"copilot","sku":"Premium requests","quantity":9,"unitType":"Requests","grossAmount":9,"netAmount":9,"repositoryName":""}
	]}`)
	u, err := ParseActionsUsage(body, time.Date(2026, 12, 19, 7, 0, 0, 0, time.UTC), map[string]bool{"klaxon": true, "gloop": true})
	if err != nil {
		t.Fatal(err)
	}
	u.Included = IncludedMinutes("free")
	// klaxon 100 linux + gloop 12 macOS x10; FinCut is public and free
	if u.Used != 220 {
		t.Errorf("used %v, want 220", u.Used)
	}
	if math.Abs(u.Gross-1.85) > 1e-9 || math.Abs(u.Net-0.01) > 1e-9 {
		t.Errorf("gross %v net %v: copilot must not count", u.Gross, u.Net)
	}
	if len(u.Days) != 31 || u.Days[2] != 100 || u.Days[3] != 120 {
		t.Errorf("days %v", u.Days[:6])
	}
	if len(u.Repos) != 3 || u.Repos[0].Name != "gloop" || u.Repos[1].Name != "klaxon" || u.Repos[2].Private {
		t.Errorf("repos %+v: private first, by minutes", u.Repos)
	}
	if u.Over() || u.Left() != 1780 {
		t.Errorf("left %v", u.Left())
	}
	if !u.Resets().Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("resets %v", u.Resets())
	}
	if IncludedMinutes("pro") != 3000 || IncludedMinutes("") != 2000 {
		t.Error("included minutes")
	}
}
