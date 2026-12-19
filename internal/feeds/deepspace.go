package feeds

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // SDO and EPIC pictures
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- Deep Space Network

// DSNURL is NASA's Deep Space Network Now feed, refreshed every five seconds.
var DSNURL = "https://eyes.nasa.gov/dsn/data/dsn.xml"

// DSNLink is one spacecraft a dish is working.
type DSNLink struct {
	Craft    string // the network's code: VGR1, JWST
	Up, Down bool
	Band     string
	Rate     float64 // bits a second down, 0 when unknown
	RTLT     float64 // round-trip light time in seconds, 0 when unknown
}

// DSNDish is one antenna.
type DSNDish struct {
	Name      string // DSS43
	Elevation float64
	Activity  string
	Links     []DSNLink
}

// DSNSite is one of the three complexes.
type DSNSite struct {
	Name   string // Goldstone, Madrid, Canberra
	Offset time.Duration
	Dishes []DSNDish
}

type xmlNode struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Nodes   []xmlNode  `xml:",any"`
}

func (n xmlNode) attr(k string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == k {
			return a.Value
		}
	}
	return ""
}

func (n xmlNode) num(k string) float64 {
	v, _ := strconv.ParseFloat(n.attr(k), 64)
	return v
}

// FetchDSN returns what every dish is doing now.
func FetchDSN() ([]DSNSite, error) {
	b, err := getBody(context.Background(), fmt.Sprintf("%s?r=%d", DSNURL, time.Now().Unix()/5), 1<<20)
	if err != nil {
		return nil, err
	}
	return parseDSN(b)
}

func parseDSN(b []byte) ([]DSNSite, error) {
	var root xmlNode
	if err := xml.Unmarshal(b, &root); err != nil {
		return nil, fmt.Errorf("dsn: %v", err)
	}
	var out []DSNSite
	for _, n := range root.Nodes {
		switch n.XMLName.Local {
		case "station":
			out = append(out, DSNSite{Name: n.attr("friendlyName"), Offset: time.Duration(n.num("timeZoneOffset")) * time.Millisecond})
		case "dish":
			if len(out) == 0 {
				continue
			}
			d := DSNDish{Name: n.attr("name"), Elevation: n.num("elevationAngle"), Activity: n.attr("activity")}
			at := map[string]int{}
			link := func(code string) *DSNLink {
				i, ok := at[code]
				if !ok {
					i = len(d.Links)
					at[code] = i
					d.Links = append(d.Links, DSNLink{Craft: code})
				}
				return &d.Links[i]
			}
			for _, t := range n.Nodes {
				if t.XMLName.Local == "target" {
					if c := strings.ToUpper(t.attr("name")); c != "" && c != "DSN" && c != "DSS" {
						link(c).RTLT = math.Max(0, t.num("rtlt"))
					}
				}
			}
			for _, t := range n.Nodes {
				c := strings.ToUpper(t.attr("spacecraft"))
				if c == "" || c == "DSN" || c == "DSS" {
					continue
				}
				switch t.XMLName.Local {
				case "upSignal", "downSignal":
					l := link(c)
					if l.Band == "" {
						l.Band = t.attr("band")
					}
					if t.attr("active") != "true" {
						continue
					}
					l.Band = t.attr("band")
					if t.XMLName.Local == "upSignal" {
						l.Up = true
					} else {
						l.Down = true
						l.Rate = math.Max(l.Rate, t.num("dataRate"))
					}
				}
			}
			s := &out[len(out)-1]
			s.Dishes = append(s.Dishes, d)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("dsn: no stations in the feed")
	}
	return out, nil
}

// ---------------------------------------------------------------- asteroids

// AsteroidsURL is JPL's close-approach data: everything within 0.05 AU in the next 60 days.
var AsteroidsURL = "https://ssd-api.jpl.nasa.gov/cad.api?dist-max=0.05&date-min=now&date-max=%2B60&diameter=true&sort=date"

// Asteroid is one close approach to Earth.
type Asteroid struct {
	Name     string
	At       time.Time
	AU       float64
	KmS      float64
	Metres   float64 // diameter
	Measured bool    // the diameter was measured, not estimated from brightness
}

// LunarAU is the mean distance to the Moon.
const LunarAU = 0.002569

// FetchAsteroids returns coming close approaches, soonest first.
func FetchAsteroids() ([]Asteroid, error) {
	var r struct {
		Fields []string    `json:"fields"`
		Data   [][]*string `json:"data"`
	}
	if err := getJSON(AsteroidsURL, &r); err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, f := range r.Fields {
		col[f] = i
	}
	var out []Asteroid
	for _, row := range r.Data {
		get := func(k string) string {
			if i, ok := col[k]; ok && i < len(row) && row[i] != nil {
				return *row[i]
			}
			return ""
		}
		num := func(k string) float64 { v, _ := strconv.ParseFloat(get(k), 64); return v }
		at, err := time.Parse("2006-Jan-02 15:04", get("cd"))
		if err != nil || num("dist") <= 0 {
			continue
		}
		a := Asteroid{Name: get("des"), At: at, AU: num("dist"), KmS: num("v_rel"), Metres: num("diameter") * 1000, Measured: get("diameter") != ""}
		if !a.Measured && get("h") != "" {
			a.Metres = AsteroidSize(num("h"))
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

// AsteroidSize estimates a diameter in metres from absolute magnitude, for a typical albedo of 0.14.
func AsteroidSize(h float64) float64 {
	return 1329e3 / math.Sqrt(0.14) * math.Pow(10, -h/5)
}

// ---------------------------------------------------------------- the Sun now

// SWPC is NOAA's Space Weather Prediction Center; SDO is where NASA's latest Sun pictures are.
var (
	SWPC = "https://services.swpc.noaa.gov"
	SDO  = "https://sdo.gsfc.nasa.gov/assets/img/latest"
)

// Flux is one GOES X-ray reading (0.1-0.8 nm, W/m²).
type Flux struct {
	At  time.Time
	WM2 float64
}

// SolarFlare is one flare GOES saw.
type SolarFlare struct {
	At    time.Time
	Class string // M1.4
	WM2   float64
}

// SolarNow is the solar wind and X-rays now.
type SolarNow struct {
	Wind   float64 // km/s
	Bt, Bz float64 // nT
	HasMag bool
	XRay   []Flux // the last six hours, oldest first
	Flares []SolarFlare
	Spots  int // numbered active regions on the disc
}

// FetchSolar returns NOAA's readings. X-rays are required; the rest is left out if it fails.
func FetchSolar() (*SolarNow, error) {
	n := &SolarNow{}
	var xs []struct {
		At     time.Time `json:"time_tag"`
		Flux   float64   `json:"flux"`
		Energy string    `json:"energy"`
	}
	if err := getJSON(SWPC+"/json/goes/primary/xrays-6-hour.json", &xs); err != nil {
		return nil, err
	}
	for _, x := range xs {
		if x.Energy == "0.1-0.8nm" && x.Flux > 0 {
			n.XRay = append(n.XRay, Flux{x.At, x.Flux})
		}
	}
	if len(n.XRay) == 0 {
		return nil, fmt.Errorf("swpc: no X-ray readings")
	}
	var w []struct {
		V float64 `json:"proton_speed"`
	}
	if getJSON(SWPC+"/products/summary/solar-wind-speed.json", &w) == nil && len(w) > 0 {
		n.Wind = w[0].V
	}
	var m []struct {
		Bt float64 `json:"bt"`
		Bz float64 `json:"bz_gsm"`
	}
	if getJSON(SWPC+"/products/summary/solar-wind-mag-field.json", &m) == nil && len(m) > 0 {
		n.Bt, n.Bz, n.HasMag = m[0].Bt, m[0].Bz, true
	}
	var fs []struct {
		At    time.Time `json:"max_time"`
		Class string    `json:"max_class"`
		WM2   float64   `json:"max_xrlong"`
	}
	if getJSON(SWPC+"/json/goes/primary/xray-flares-7-day.json", &fs) == nil {
		for _, f := range fs {
			if f.Class != "" {
				n.Flares = append(n.Flares, SolarFlare{f.At, f.Class, f.WM2})
			}
		}
	}
	var rs []struct {
		Date   string `json:"observed_date"`
		Region int    `json:"region"`
		Spots  *int   `json:"number_spots"`
	}
	if getJSON(SWPC+"/json/solar_regions.json", &rs) == nil {
		last, seen := "", map[int]bool{}
		for _, r := range rs {
			last = max(last, r.Date)
		}
		for _, r := range rs {
			if r.Date == last && r.Spots != nil && *r.Spots > 0 {
				seen[r.Region] = true
			}
		}
		n.Spots = len(seen)
	}
	return n, nil
}

// SunView is one of the Solar Dynamics Observatory's cameras.
type SunView struct {
	Code, Label string
	Image       image.Image
}

// FetchSun returns the latest pictures of the Sun.
func FetchSun() ([]SunView, error) {
	vs := []SunView{
		{Code: "0171", Label: "Coronal loops, 171 Å, 600,000°"},
		{Code: "0304", Label: "Prominences, 304 Å, 50,000°"},
		{Code: "0193", Label: "Corona and holes, 193 Å, 1.2 million°"},
		{Code: "HMIIC", Label: "Visible surface and sunspots, 5,500°"},
	}
	errs := make([]error, len(vs))
	var wg sync.WaitGroup
	for i := range vs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			vs[i].Image, errs[i] = fetchImage(SDO + "/latest_512_" + vs[i].Code + ".jpg")
		}()
	}
	wg.Wait()
	var out []SunView
	for _, v := range vs {
		if v.Image != nil {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

func fetchImage(url string) (image.Image, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := slowClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

// ---------------------------------------------------------------- the whole Earth

// EPICURL is NASA's EPIC camera on DSCOVR, a million miles sunward.
var EPICURL = "https://epic.gsfc.nasa.gov"

// EarthView is one photograph of the sunlit Earth.
type EarthView struct {
	At       time.Time
	Lat, Lon float64 // the point facing the camera
	Km       float64 // camera to the centre of Earth
	Image    image.Image
}

// FetchEarth returns the latest day's photographs in order.
func FetchEarth() ([]EarthView, error) {
	var r []struct {
		Image    string `json:"image"`
		Date     string `json:"date"`
		Centroid struct {
			Lat float64 `json:"lat"`
			Lon float64 `json:"lon"`
		} `json:"centroid_coordinates"`
		Pos struct {
			X, Y, Z float64
		} `json:"dscovr_j2000_position"`
	}
	if err := getJSON(EPICURL+"/api/natural", &r); err != nil {
		return nil, err
	}
	out := make([]EarthView, len(r))
	errs := make([]error, len(r))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, x := range r {
		at, err := time.Parse("2006-01-02 15:04:05", x.Date)
		if err != nil {
			errs[i] = err
			continue
		}
		out[i] = EarthView{At: at, Lat: x.Centroid.Lat, Lon: x.Centroid.Lon, Km: math.Sqrt(x.Pos.X*x.Pos.X + x.Pos.Y*x.Pos.Y + x.Pos.Z*x.Pos.Z)}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i].Image, errs[i] = fetchImage(EPICURL + "/archive/natural/" + at.Format("2006/01/02") + "/jpg/" + x.Image + ".jpg")
		}()
	}
	wg.Wait()
	var good []EarthView
	var last error
	for i, v := range out {
		if errs[i] != nil {
			last = errs[i]
		} else if v.Image != nil {
			good = append(good, v)
		}
	}
	if len(good) == 0 {
		if last == nil {
			last = fmt.Errorf("epic: no pictures")
		}
		return nil, last
	}
	sort.Slice(good, func(a, b int) bool { return good[a].At.Before(good[b].At) })
	return good, nil
}
