package feeds

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, target *string, f func(r *http.Request) string) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := f(r)
		if b == "" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, b)
	}))
	old := *target
	*target = s.URL
	t.Cleanup(func() { s.Close(); *target = old })
}

func TestParseDSN(t *testing.T) {
	got, err := parseDSN([]byte(`<dsn><station name="cdscc" friendlyName="Canberra" timeZoneOffset="39600000.0"/>
<dish name="DSS43" elevationAngle="17" activity="Telemetry">
<upSignal active="true" signalType="data" dataRate="16" band="S" spacecraft="VGR2"/>
<downSignal active="true" dataRate="160" band="X" spacecraft="VGR2"/>
<downSignal active="false" dataRate="" band="X" spacecraft="JNO"/>
<target name="VGR2" rtlt="144000"/></dish>
<dish name="DSS34" elevationAngle="90" activity="Maintenance"><target name="DSS" rtlt="-1"/></dish>
<timestamp>1</timestamp></dsn>`))
	if err != nil || len(got) != 1 || len(got[0].Dishes) != 2 || got[0].Offset != 11*time.Hour {
		t.Fatalf("%+v %v", got, err)
	}
	l := got[0].Dishes[0].Links
	if len(l) != 2 || l[0] != (DSNLink{"VGR2", true, true, "X", 160, 144000}) || l[1].Down {
		t.Fatalf("%+v", l)
	}
	if len(got[0].Dishes[1].Links) != 0 {
		t.Fatal("maintenance counted as a spacecraft")
	}
}

func TestAsteroids(t *testing.T) {
	serve(t, &AsteroidsURL, func(*http.Request) string {
		return `{"fields":["des","cd","dist","v_rel","h","diameter"],"data":[["B","2026-Dec-17 05:00","0.02","16.1","24.6",null],["A","2026-Dec-16 05:17","0.01","9","20","0.34"]]}`
	})
	as, err := FetchAsteroids()
	if err != nil || len(as) != 2 || as[0].Name != "A" || as[0].Metres != 340 || !as[0].Measured || as[1].Measured {
		t.Fatalf("%+v %v", as, err)
	}
	if math.Abs(AsteroidSize(22)-141) > 3 { // the usual yardstick: H 22 is about 140 m
		t.Fatal(AsteroidSize(22))
	}
}

func TestAgile(t *testing.T) {
	serve(t, &OctopusURL, func(r *http.Request) string {
		switch {
		case strings.Contains(r.URL.Path, "grid-supply"):
			return `{"results":[{"group_id":"_B"}]}`
		case strings.HasSuffix(r.URL.Path, "/products/"):
			return `{"results":[{"code":"AGILE-23-12-06"},{"code":"AGILE-OUTGOING-19-05-13"},{"code":"AGILE-24-10-01"}]}`
		case strings.Contains(r.URL.Path, "E-1R-AGILE-24-10-01-B/"):
			return `{"results":[{"value_inc_vat":20,"valid_from":"2026-12-15T10:30:00Z","valid_to":"2026-12-15T11:00:00Z"},{"value_inc_vat":-1.5,"valid_from":"2026-12-15T10:00:00Z","valid_to":"2026-12-15T10:30:00Z"}]}`
		}
		return ""
	})
	a, err := FetchAgile("NG1")
	if err != nil || a.Region != "B" || len(a.Slots) != 2 || a.Slots[0].Pence != -1.5 {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestRivers(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	floods := `{"items":[{"description":"Lower Trent","severityLevel":2},{"description":"Old","severityLevel":4}]}`
	serve(t, &FloodURL, func(r *http.Request) string {
		switch p := r.URL.Path; {
		case p == "/id/stations":
			return `{"items":[{"stationReference":"1","label":"Near","riverName":"Trent","lat":52.9,"long":-1.2},
				{"stationReference":"2","label":"Odd","riverName":"Trent","lat":[52.9,53],"long":-1.2},
				{"stationReference":"3","label":"Shut","riverName":"Erewash","lat":52.9,"long":-1.2,"status":"x/statusClosed"}]}`
		case strings.HasSuffix(p, "/readings"):
			return `{"items":[{"dateTime":"` + now + `","value":1.4,"measure":"m"},{"dateTime":"` + now + `","value":9,"measure":"other"}]}`
		case p == "/id/stations/1": // one measure comes as an object, not a list
			return `{"items":{"measures":{"parameter":"level","qualifier":"Stage","latestReading":{"dateTime":"` + now + `","value":1.4,"measure":"m"}},
				"stageScale":{"typicalRangeHigh":1.2,"typicalRangeLow":0.3,"maxOnRecord":{"value":3}}}}`
		case p == "/id/floods":
			return floods
		}
		return ""
	})
	r, err := FetchRivers(52.9, -1.2, 5)
	if err != nil || len(r.Gauges) != 1 || r.Gauges[0].Level != 1.4 || len(r.Gauges[0].History) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if !r.Known || len(r.Near) != 1 || r.England != [4]int{0, 0, 1, 0} {
		t.Fatalf("%+v", r)
	}
	floods = "" // the warnings can't be read: that must not look like none in force
	if r, err = FetchRivers(52.9, -1.2, 5); err != nil || r.Known {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestRepos(t *testing.T) {
	at := func(d int) string { return time.Now().AddDate(0, 0, -d).UTC().Format(time.RFC3339) }
	full := false
	serve(t, &GitHubURL, func(r *http.Request) string {
		switch {
		case strings.HasSuffix(r.URL.Path, "/runs"):
			return `{"workflow_runs":[{"status":"completed","conclusion":"failure"}]}`
		case strings.HasSuffix(r.URL.Path, "/events/public"):
			n := 2
			if full {
				n = 100
			}
			return "[" + strings.TrimSuffix(strings.Repeat(`{"created_at":"`+at(1)+`"},`, n), ",") + "]"
		case r.URL.Path == "/users/me/repos":
			return `[{"full_name":"me/old","pushed_at":"` + at(9) + `"},{"full_name":"me/fork","fork":true,"pushed_at":"` + at(0) + `"},{"full_name":"me/new","pushed_at":"` + at(1) + `"}]`
		}
		return ""
	})
	r, err := FetchRepos([]string{"me"}, 5)
	if err != nil || len(r.List) != 2 || r.List[0].Name != "me/new" || r.List[0].CI != "failure" || r.Days[12] != 2 || r.Days[0] != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	full = true
	if r, _ = FetchRepos([]string{"me"}, 5); r.Days[12] != 300 || r.Days[0] != -1 {
		t.Fatalf("days past the end of the list should be unknown: %v", r.Days)
	}
}

func TestParseWiki(t *testing.T) {
	e, ok := parseWiki([]byte(`{"type":"edit","namespace":0,"title":"Otter","bot":false,"server_name":"cy.wikipedia.org","length":{"old":10,"new":4}}`))
	if !ok || e != (WikiEdit{"Otter", "cy", -6, false}) {
		t.Fatalf("%+v", e)
	}
	for _, s := range []string{
		`{"type":"edit","namespace":0,"title":"Q1","server_name":"www.wikidata.org"}`,
		`{"type":"edit","namespace":0,"title":"B","bot":true,"server_name":"en.wikipedia.org"}`,
		`{"type":"edit","namespace":3,"title":"User talk:X","server_name":"en.wikipedia.org"}`,
	} {
		if _, ok := parseWiki([]byte(s)); ok {
			t.Errorf("kept %s", s)
		}
	}
}

func TestRadarScale(t *testing.T) {
	x0, y0 := RadarXY(52, -1)
	x1, y1 := RadarXY(53, -1)
	if x0 != x1 || y1 >= y0 {
		t.Fatal("north is not up")
	}
	if km := (y0 - y1) * RadarKm(52.5); math.Abs(km-111.2) > 1 {
		t.Fatalf("a degree of latitude is %.1f km", km)
	}
}
