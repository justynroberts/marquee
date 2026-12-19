package feeds

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

func kmBetween(lat1, lon1, lat2, lon2 float64) float64 {
	r := math.Pi / 180
	a := math.Pow(math.Sin((lat2-lat1)*r/2), 2) + math.Cos(lat1*r)*math.Cos(lat2*r)*math.Pow(math.Sin((lon2-lon1)*r/2), 2)
	return 2 * 6371 * math.Asin(math.Sqrt(a))
}

// ---------------------------------------------------------------- exploited vulnerabilities

// KEVURL is CISA's catalogue of vulnerabilities known to be exploited.
var KEVURL = "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json"

// Exploit is one catalogue entry.
type Exploit struct {
	CVE, Vendor, Product, Name string
	Added, Due                 time.Time
	Ransomware                 bool
}

// FetchExploits returns the whole catalogue, newest first.
func FetchExploits() ([]Exploit, error) {
	b, err := getBody(context.Background(), KEVURL, 32<<20)
	if err != nil {
		return nil, err
	}
	var r struct {
		V []struct {
			CVE     string `json:"cveID"`
			Vendor  string `json:"vendorProject"`
			Product string `json:"product"`
			Name    string `json:"vulnerabilityName"`
			Added   string `json:"dateAdded"`
			Due     string `json:"dueDate"`
			Ransom  string `json:"knownRansomwareCampaignUse"`
		} `json:"vulnerabilities"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("cisa: %v", err)
	}
	var out []Exploit
	for _, v := range r.V {
		at, err := time.Parse("2006-01-02", v.Added)
		if err != nil {
			continue
		}
		due, _ := time.Parse("2006-01-02", v.Due)
		out = append(out, Exploit{v.CVE, v.Vendor, v.Product, v.Name, at, due, v.Ransom == "Known"})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("cisa: the catalogue is empty")
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Added.After(out[j].Added) })
	return out, nil
}

// ---------------------------------------------------------------- GitHub repositories

// GitHubURL is the public API: 60 requests an hour without a key.
var GitHubURL = "https://api.github.com"

// Repo is one public repository.
type Repo struct {
	Name, Language string
	Stars, Open    int // open issues and pull requests together
	Pushed         time.Time
	CI             string // success, failure, running, or "" for none
}

// Repos is the repositories and the first owner's public events by day.
type Repos struct {
	List  []Repo
	Owner string
	Days  [14]int // today last; -1 where GitHub no longer says
}

// FetchRepos returns up to n repositories, latest push first. Each name is owner/repo, or an
// owner for all of their public repositories.
func FetchRepos(names []string, n int) (*Repos, error) {
	type repo struct {
		Name     string    `json:"full_name"`
		Language string    `json:"language"`
		Stars    int       `json:"stargazers_count"`
		Open     int       `json:"open_issues_count"`
		Pushed   time.Time `json:"pushed_at"`
		Fork     bool      `json:"fork"`
		Archived bool      `json:"archived"`
	}
	out := &Repos{}
	seen := map[string]bool{}
	add := func(r repo) {
		if !seen[r.Name] {
			seen[r.Name] = true
			out.List = append(out.List, Repo{Name: r.Name, Language: r.Language, Stars: r.Stars, Open: r.Open, Pushed: r.Pushed})
		}
	}
	for _, name := range names {
		owner, one, isRepo := strings.Cut(name, "/")
		if out.Owner == "" {
			out.Owner = owner
		}
		if isRepo {
			var r repo
			if err := getGitHub("/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(one), &r); err != nil {
				return nil, err
			}
			add(r)
			continue
		}
		var rs []repo
		if err := getGitHub("/users/"+url.PathEscape(owner)+"/repos?sort=pushed&per_page=30", &rs); err != nil {
			return nil, err
		}
		for _, r := range rs {
			if !r.Fork && !r.Archived {
				add(r)
			}
		}
	}
	sort.SliceStable(out.List, func(i, j int) bool { return out.List[i].Pushed.After(out.List[j].Pushed) })
	out.List = out.List[:min(len(out.List), n)]
	if len(out.List) == 0 {
		return nil, fmt.Errorf("github: no public repositories for %s", strings.Join(names, ", "))
	}
	var wg sync.WaitGroup
	for i := range out.List {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := &out.List[i]
			var a struct {
				Runs []struct {
					Status     string `json:"status"`
					Conclusion string `json:"conclusion"`
				} `json:"workflow_runs"`
			}
			if getGitHub("/repos/"+r.Name+"/actions/runs?per_page=1", &a) == nil && len(a.Runs) > 0 {
				if r.CI = a.Runs[0].Conclusion; a.Runs[0].Status != "completed" {
					r.CI = "running"
				}
			}
		}()
	}
	wg.Wait()
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())
	const per = 100
	oldest, complete := -1, false
	for page := 1; page <= 3; page++ { // as far back as the API goes
		var ev []struct {
			At time.Time `json:"created_at"`
		}
		if getGitHub(fmt.Sprintf("/users/%s/events/public?per_page=%d&page=%d", url.PathEscape(out.Owner), per, page), &ev) != nil {
			break
		}
		for _, e := range ev {
			l := e.At.In(now.Location())
			d := int(math.Round(today.Sub(time.Date(l.Year(), l.Month(), l.Day(), 12, 0, 0, 0, l.Location())).Hours() / 24))
			oldest = max(oldest, d)
			if d >= 0 && d < len(out.Days) {
				out.Days[len(out.Days)-1-d]++
			}
		}
		if len(ev) < per || oldest >= len(out.Days) {
			complete = true
			break
		}
	}
	if !complete { // days before the oldest event seen aren't quiet, they're unknown
		for i := range out.Days {
			if len(out.Days)-1-i > oldest {
				out.Days[i] = -1
			}
		}
	}
	return out, nil
}

func getGitHub(path string, out any) error {
	err := getJSON(GitHubURL+path, out)
	if err != nil && (strings.HasSuffix(err.Error(), "HTTP 403") || strings.HasSuffix(err.Error(), "HTTP 429")) {
		return fmt.Errorf("github: over the hourly limit, trying again shortly")
	}
	if err != nil && strings.HasSuffix(err.Error(), "HTTP 404") {
		return fmt.Errorf("github: nothing public at %s", strings.TrimPrefix(strings.TrimPrefix(path, "/repos/"), "/users/"))
	}
	return err
}

// ---------------------------------------------------------------- Wikipedia, live

// WikiURL is Wikimedia's stream of every edit as it is made.
var WikiURL = "https://stream.wikimedia.org/v2/stream/recentchange"

// WikiEdit is one person's edit to a Wikipedia article.
type WikiEdit struct {
	Title string
	Lang  string // en, de, ja
	Delta int    // bytes added or taken away
	New   bool   // a new article
}

// StreamWiki calls f for each article edit by a person (not a bot) until ctx ends or the
// connection drops.
func StreamWiki(ctx context.Context, f func(WikiEdit)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, WikiURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Marquee (+https://github.com/justynroberts/marquee)")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req) // no timeout: it never ends
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("wikimedia: HTTP %d", resp.StatusCode)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			if e, ok := parseWiki([]byte(d)); ok {
				f(e)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return fmt.Errorf("wikimedia: the stream ended")
}

func parseWiki(b []byte) (WikiEdit, bool) {
	var e struct {
		Type   string `json:"type"`
		NS     int    `json:"namespace"`
		Title  string `json:"title"`
		Bot    bool   `json:"bot"`
		Server string `json:"server_name"`
		Length struct {
			Old int `json:"old"`
			New int `json:"new"`
		} `json:"length"`
	}
	if json.Unmarshal(b, &e) != nil || e.Bot || e.NS != 0 || (e.Type != "edit" && e.Type != "new") {
		return WikiEdit{}, false
	}
	lang, ok := strings.CutSuffix(e.Server, ".wikipedia.org")
	if !ok || lang == "test" {
		return WikiEdit{}, false
	}
	return WikiEdit{Title: e.Title, Lang: lang, Delta: e.Length.New - e.Length.Old, New: e.Type == "new"}, true
}
