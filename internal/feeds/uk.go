package feeds

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- Octopus Agile prices

// OctopusURL is Octopus Energy's public API: prices need no key.
var OctopusURL = "https://api.octopus.energy/v1"

// AgileRegions are the electricity distribution regions by their letter.
var AgileRegions = map[string]string{
	"A": "Eastern England", "B": "East Midlands", "C": "London", "D": "Merseyside and North Wales",
	"E": "West Midlands", "F": "North East England", "G": "North West England", "H": "Southern England",
	"J": "South East England", "K": "South Wales", "L": "South West England", "M": "Yorkshire",
	"N": "South Scotland", "P": "North Scotland",
}

// AgileSlot is the price for one half hour, in pence per kWh with VAT.
type AgileSlot struct {
	From, To time.Time
	Pence    float64
}

// Agile is the half-hourly prices known now.
type Agile struct {
	Region string // the letter
	Slots  []AgileSlot
}

// FetchAgile returns prices for a region letter, or for the region a postcode district is in.
func FetchAgile(where string) (*Agile, error) {
	region := strings.ToUpper(strings.TrimSpace(where))
	if _, ok := AgileRegions[region]; !ok {
		var g struct {
			Results []struct {
				Group string `json:"group_id"`
			} `json:"results"`
		}
		if region != "" {
			if err := getJSON(OctopusURL+"/industry/grid-supply-points/?postcode="+url.QueryEscape(region), &g); err != nil {
				return nil, err
			}
		}
		region = "C"
		if len(g.Results) > 0 {
			region = strings.TrimPrefix(g.Results[0].Group, "_")
		}
	}
	var ps struct {
		Results []struct {
			Code      string `json:"code"`
			Direction string `json:"direction"`
		} `json:"results"`
	}
	if err := getJSON(OctopusURL+"/products/?is_variable=true&brand=OCTOPUS_ENERGY", &ps); err != nil {
		return nil, err
	}
	code := ""
	for _, p := range ps.Results {
		if strings.HasPrefix(p.Code, "AGILE-") && p.Direction != "EXPORT" && !strings.Contains(p.Code, "OUTGOING") {
			code = max(code, p.Code) // AGILE-24-10-01: the newest sorts last
		}
	}
	if code == "" {
		return nil, fmt.Errorf("octopus: no Agile tariff on sale")
	}
	from := time.Now().Add(-24 * time.Hour).UTC().Format("2006-01-02T15:04Z")
	var r struct {
		Results []struct {
			Inc  float64   `json:"value_inc_vat"`
			From time.Time `json:"valid_from"`
			To   time.Time `json:"valid_to"`
		} `json:"results"`
	}
	u := fmt.Sprintf("%s/products/%s/electricity-tariffs/E-1R-%s-%s/standard-unit-rates/?page_size=200&period_from=%s", OctopusURL, code, code, region, from)
	if err := getJSON(u, &r); err != nil {
		return nil, err
	}
	a := &Agile{Region: region}
	for _, x := range r.Results {
		a.Slots = append(a.Slots, AgileSlot{x.From, x.To, x.Inc})
	}
	if len(a.Slots) == 0 {
		return nil, fmt.Errorf("octopus: no prices for region %s", region)
	}
	sort.Slice(a.Slots, func(i, j int) bool { return a.Slots[i].From.Before(a.Slots[j].From) })
	return a, nil
}

// ---------------------------------------------------------------- rivers and floods

// FloodURL is the Environment Agency's real-time flood monitoring API (England, no key).
var FloodURL = "https://environment.data.gov.uk/flood-monitoring"

// River is one level gauge.
type River struct {
	Station, River string
	Km             float64
	At             time.Time
	Level          float64
	Low, High      float64 // the typical range
	Record         float64 // the highest on record, 0 when unknown
	History        []float64
}

// FloodAlert is a flood warning in force. Level 1 is severe, 2 a warning, 3 an alert.
type FloodAlert struct {
	Level int
	Area  string
}

// Rivers is the gauges nearest a place, and the warnings near it and across England.
type Rivers struct {
	Gauges  []River
	Near    []FloodAlert
	England [4]int // by level, 1 to 3
	Known   bool   // the warnings could be read: without it none listed doesn't mean none in force
}

// slowClient is for services that can take a while: the Environment Agency's queries and NASA's
// Sun pictures.
var slowClient = &http.Client{Timeout: 30 * time.Second}

func getSlow(u string, out any) error {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := slowClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// oneOrMany reads the API's habit of giving a lone object where there is only one of something.
func oneOrMany(b json.RawMessage, out any) error {
	b = json.RawMessage(strings.TrimSpace(string(b)))
	if len(b) > 0 && b[0] == '{' {
		b = append(append(json.RawMessage("["), b...), ']')
	}
	return json.Unmarshal(b, out)
}

type eaMeasure struct {
	Parameter string          `json:"parameter"`
	Qualifier string          `json:"qualifier"`
	Latest    json.RawMessage `json:"latestReading"`
}

func fetchFloods(query string) ([]FloodAlert, error) {
	var r struct {
		Items []struct {
			Area  string `json:"description"`
			Level int    `json:"severityLevel"`
		} `json:"items"`
	}
	if err := getSlow(FloodURL+"/id/floods"+query, &r); err != nil {
		return nil, err
	}
	var out []FloodAlert
	for _, f := range r.Items {
		if f.Level >= 1 && f.Level <= 3 { // 4 is no longer in force
			out = append(out, FloodAlert{f.Level, strings.TrimSpace(f.Area)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Level < out[j].Level })
	return out, nil
}

// FetchRivers returns up to n gauges near a place.
func FetchRivers(lat, lon float64, n int) (*Rivers, error) {
	type station struct {
		Ref    string  `json:"stationReference"`
		Label  string  `json:"label"`
		River  string  `json:"riverName"`
		Lat    float64 `json:"lat"`
		Lon    float64 `json:"long"`
		Status string  `json:"status"`
	}
	var near []station
	for _, dist := range []int{12, 30} {
		var r struct {
			Items []json.RawMessage `json:"items"`
		}
		if err := getSlow(fmt.Sprintf("%s/id/stations?parameter=level&lat=%.2f&long=%.2f&dist=%d", FloodURL, lat, lon, dist), &r); err != nil {
			return nil, err
		}
		near = near[:0]
		for _, b := range r.Items {
			var s station // a few stations have lists where the rest have values: skip those
			if json.Unmarshal(b, &s) == nil && s.River != "" && !strings.HasSuffix(s.Status, "Closed") {
				near = append(near, s)
			}
		}
		if len(near) >= n*2 {
			break
		}
	}
	if len(near) == 0 {
		return nil, fmt.Errorf("no river gauges near here (England only)")
	}
	km := func(s station) float64 { return kmBetween(lat, lon, s.Lat, s.Lon) }
	sort.Slice(near, func(i, j int) bool { return km(near[i]) < km(near[j]) })
	// the nearest of each river first, so one river doesn't fill the screen
	seen := map[string]int{}
	rank := map[string]int{}
	for _, s := range near {
		rank[s.Ref] = seen[s.River]
		seen[s.River]++
	}
	sort.SliceStable(near, func(i, j int) bool { return rank[near[i].Ref] < rank[near[j].Ref] })
	near = near[:min(len(near), n+3)] // spares for gauges that aren't reporting

	got := make([]*River, len(near))
	var wg sync.WaitGroup
	for i, s := range near {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = fetchGauge(s.Ref)
			if got[i] != nil {
				got[i].Station, got[i].River, got[i].Km = s.Label, s.River, km(s)
			}
		}()
	}
	wg.Wait()
	out := &Rivers{}
	for _, g := range got {
		if g != nil && len(out.Gauges) < n {
			out.Gauges = append(out.Gauges, *g)
		}
	}
	if len(out.Gauges) == 0 {
		return nil, fmt.Errorf("the river gauges near here are not reporting")
	}
	sort.SliceStable(out.Gauges, func(i, j int) bool { return out.Gauges[i].Km < out.Gauges[j].Km })
	all, err := fetchFloods("")
	if err == nil {
		out.Near, err = fetchFloods(fmt.Sprintf("?lat=%.2f&long=%.2f&dist=40", lat, lon))
	}
	if err == nil {
		out.Known = true
		for _, f := range all {
			out.England[f.Level]++
		}
	}
	return out, nil
}

// fetchGauge reads one station's level, range and last day; nil if it isn't usable.
func fetchGauge(ref string) *River {
	var r struct {
		Items struct {
			Measures json.RawMessage `json:"measures"`
			Scale    json.RawMessage `json:"stageScale"`
		} `json:"items"`
	}
	base := FloodURL + "/id/stations/" + url.PathEscape(ref)
	if getSlow(base, &r) != nil {
		return nil
	}
	var sc struct {
		High   *float64 `json:"typicalRangeHigh"`
		Low    *float64 `json:"typicalRangeLow"`
		Record struct {
			Value float64 `json:"value"`
		} `json:"maxOnRecord"`
		Recent struct {
			Value float64 `json:"value"`
		} `json:"highestRecent"`
	}
	if json.Unmarshal(r.Items.Scale, &sc) != nil || sc.High == nil || sc.Low == nil || *sc.High <= *sc.Low {
		return nil
	}
	var ms []eaMeasure
	if oneOrMany(r.Items.Measures, &ms) != nil {
		return nil
	}
	for _, m := range ms {
		var l struct {
			At      time.Time `json:"dateTime"`
			Value   float64   `json:"value"`
			Measure string    `json:"measure"`
		}
		if m.Parameter != "level" || m.Qualifier != "Stage" || json.Unmarshal(m.Latest, &l) != nil || time.Since(l.At) > 24*time.Hour {
			continue
		}
		g := &River{At: l.At, Level: l.Value, Low: *sc.Low, High: *sc.High, Record: max(sc.Record.Value, sc.Recent.Value)}
		// metres above sea level are no use against a range in metres on the gauge
		if g.Record > 0 && g.Level > g.Record*3 && g.Level > g.High*5 {
			continue
		}
		var h struct {
			Items []struct {
				At      time.Time `json:"dateTime"`
				Value   float64   `json:"value"`
				Measure string    `json:"measure"`
			} `json:"items"`
		}
		since := time.Now().Add(-24 * time.Hour).UTC().Format("2006-01-02T15:00:00Z")
		if getSlow(base+"/readings?parameter=level&since="+since, &h) == nil { // only the trend needs it
			sort.Slice(h.Items, func(i, j int) bool { return h.Items[i].At.Before(h.Items[j].At) })
			for _, x := range h.Items {
				if x.Measure == l.Measure {
					g.History = append(g.History, x.Value)
				}
			}
		}
		return g
	}
	return nil
}
