package feeds

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// GitHub Actions minutes for the account signed in to the GitHub CLI: what this month has cost,
// how much of the free allowance the private repositories have used, and which repositories
// used it. Read from GitHub's billing usage report, which needs the token's "user" scope.

// ActionsAPI is GitHub's REST API; tests point it at a fake server.
var ActionsAPI = "https://api.github.com"

// ErrActionsLogin means there is no usable GitHub CLI login.
var ErrActionsLogin = errors.New("sign in with the GitHub CLI: gh auth login")

// ErrActionsScope means the login can't read billing.
var ErrActionsScope = errors.New("GitHub billing needs the user scope: gh auth refresh -s user")

// ActionsRepo is one repository's Actions use this month.
type ActionsRepo struct {
	Name    string
	Private bool
	Minutes float64 // as billed against the free allowance: Linux x1, Windows x2, macOS x10
	Gross   float64 // list price of its minutes, in dollars
}

// ActionsUsage is the month so far.
type ActionsUsage struct {
	Login    string
	Plan     string    // "free", "pro", ...
	Month    time.Time // first of the month, UTC
	Included float64   // free minutes a month for private repositories
	Used     float64   // private minutes so far, weighted as Minutes
	Gross    float64   // list price of everything, public repositories included
	Net      float64   // what GitHub will actually bill
	Days     []float64 // private minutes per day of the month, index 0 = the 1st
	Repos    []ActionsRepo
}

// Left is the free minutes still unused (never below zero).
func (u *ActionsUsage) Left() float64 { return max(0, u.Included-u.Used) }

// Over is true once the private repositories have used the whole allowance.
func (u *ActionsUsage) Over() bool { return u.Included > 0 && u.Used >= u.Included }

// Resets is when the allowance starts again: the first of next month, UTC.
func (u *ActionsUsage) Resets() time.Time { return u.Month.AddDate(0, 1, 0) }

// IncludedMinutes is the plan's free Actions minutes a month for private repositories.
func IncludedMinutes(plan string) float64 {
	switch strings.ToLower(plan) {
	case "pro":
		return 3000
	case "team":
		return 3000
	case "enterprise":
		return 50000
	}
	return 2000
}

// skuWeight is how many allowance minutes one minute of a runner costs; 0 for anything that
// isn't a standard runner minute (storage, larger runners), which the allowance doesn't cover.
func skuWeight(sku, unit string) float64 {
	if !strings.EqualFold(unit, "minutes") {
		return 0
	}
	s := strings.ToLower(sku)
	switch {
	case strings.Contains(s, "macos"):
		return 10
	case strings.Contains(s, "windows"):
		return 2
	case strings.Contains(s, "linux"):
		return 1
	}
	return 0
}

type actionsItem struct {
	Date       string  `json:"date"`
	Product    string  `json:"product"`
	SKU        string  `json:"sku"`
	Quantity   float64 `json:"quantity"`
	UnitType   string  `json:"unitType"`
	Gross      float64 `json:"grossAmount"`
	Net        float64 `json:"netAmount"`
	Repository string  `json:"repositoryName"`
}

// ParseActionsUsage totals GitHub's usage report for one month. private names the account's
// private repositories; only they count against the free allowance.
func ParseActionsUsage(body []byte, month time.Time, private map[string]bool) (*ActionsUsage, error) {
	var r struct {
		UsageItems []actionsItem `json:"usageItems"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("billing report: %w", err)
	}
	month = time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	days := month.AddDate(0, 1, -1).Day()
	u := &ActionsUsage{Month: month, Days: make([]float64, days)}
	repos := map[string]*ActionsRepo{}
	for _, it := range r.UsageItems {
		if !strings.EqualFold(it.Product, "actions") {
			continue
		}
		u.Gross += it.Gross
		u.Net += it.Net
		w := skuWeight(it.SKU, it.UnitType) * it.Quantity
		if it.Repository == "" {
			continue
		}
		rp := repos[it.Repository]
		if rp == nil {
			rp = &ActionsRepo{Name: it.Repository, Private: private[it.Repository]}
			repos[it.Repository] = rp
		}
		rp.Gross += it.Gross
		rp.Minutes += w
		if rp.Private && w > 0 {
			u.Used += w
			if d, err := time.Parse(time.RFC3339, it.Date); err == nil && d.Year() == month.Year() && d.Month() == month.Month() {
				u.Days[d.Day()-1] += w
			}
		}
	}
	for _, rp := range repos {
		if rp.Minutes >= 0.5 {
			u.Repos = append(u.Repos, *rp)
		}
	}
	// private first (they cost), then by minutes
	sort.Slice(u.Repos, func(i, j int) bool {
		a, b := u.Repos[i], u.Repos[j]
		if a.Private != b.Private {
			return a.Private
		}
		if a.Minutes != b.Minutes {
			return a.Minutes > b.Minutes
		}
		return a.Name < b.Name
	})
	return u, nil
}

// ghPaths are where the GitHub CLI lives; the app doesn't get the shell's PATH.
var ghPaths = []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh", "/usr/bin/gh"}

// githubToken is the GitHub CLI's token for its active account.
var githubToken = func() (string, error) {
	for _, p := range ghPaths {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		out, err := exec.Command(p, "auth", "token").Output()
		if t := strings.TrimSpace(string(out)); err == nil && t != "" {
			return t, nil
		}
		return "", ErrActionsLogin
	}
	return "", errors.New("install the GitHub CLI (brew install gh) and sign in")
}

func ghGet(token, path string, out any) (http.Header, error) {
	req, err := http.NewRequest(http.MethodGet, ActionsAPI+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 401:
		return nil, ErrActionsLogin
	case resp.StatusCode == 403 || resp.StatusCode == 404:
		return nil, ErrActionsScope
	case resp.StatusCode != 200:
		return nil, fmt.Errorf("GitHub: HTTP %d", resp.StatusCode)
	}
	if b, ok := out.(*[]byte); ok {
		var raw json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
			return nil, err
		}
		*b = raw
		return resp.Header, nil
	}
	return resp.Header, json.NewDecoder(resp.Body).Decode(out)
}

// FetchActionsUsage reads this month's Actions use for the GitHub CLI's account.
func FetchActionsUsage() (*ActionsUsage, error) {
	token, err := githubToken()
	if err != nil {
		return nil, err
	}
	var user struct {
		Login string `json:"login"`
		Plan  struct {
			Name string `json:"name"`
		} `json:"plan"`
	}
	if _, err := ghGet(token, "/user", &user); err != nil {
		if errors.Is(err, ErrActionsScope) {
			return nil, ErrActionsLogin
		}
		return nil, err
	}
	private := map[string]bool{}
	for page := 1; page <= 20; page++ {
		var list []struct {
			Name string `json:"name"`
		}
		if _, err := ghGet(token, fmt.Sprintf("/user/repos?visibility=private&affiliation=owner&per_page=100&page=%d", page), &list); err != nil {
			return nil, err
		}
		for _, r := range list {
			private[r.Name] = true
		}
		if len(list) < 100 {
			break
		}
	}
	now := time.Now().UTC()
	var body []byte
	if _, err := ghGet(token, fmt.Sprintf("/users/%s/settings/billing/usage?year=%d&month=%d", user.Login, now.Year(), int(now.Month())), &body); err != nil {
		return nil, err
	}
	u, err := ParseActionsUsage(body, now, private)
	if err != nil {
		return nil, err
	}
	u.Login, u.Plan, u.Included = user.Login, user.Plan.Name, IncludedMinutes(user.Plan.Name)
	return u, nil
}
