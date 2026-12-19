package engine

import (
	"image"
	"log/slog"
	"strings"
	"testing"
)

func rotateEngine(t *testing.T) *Engine {
	t.Helper()
	p, err := NewPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(Options{Paths: p, NoPanel: true, SceneSeconds: 20, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRotateOrder(t *testing.T) {
	var items []rotateItem
	for g, n := range map[string]int{"a": 6, "b": 4, "c": 2} {
		for i := range n {
			items = append(items, rotateItem{g + string(rune('0'+i)), g})
		}
	}
	for range 300 {
		last := items[0]
		got := rotateOrder(items, last)
		if len(got) != len(items) {
			t.Fatalf("%d of %d", len(got), len(items))
		}
		seen := map[string]bool{}
		prev := last
		for i, it := range got {
			if seen[it.name] {
				t.Fatalf("%s twice in a round", it.name)
			}
			seen[it.name] = true
			if i > 0 && it.group == prev.group {
				t.Fatalf("two from %s together: %v", it.group, got)
			}
			prev = it
		}
		if got[0].name == last.name {
			t.Fatal("the same screen straight away")
		}
	}
	if got := rotateOrder(items[:1], items[0]); len(got) != 1 {
		t.Fatal("a set of one has to repeat")
	}
}

func TestRotationsResolve(t *testing.T) {
	e := rotateEngine(t)
	for _, r := range Rotations {
		items, unknown := e.rotateItems(r)
		if len(unknown) > 0 || len(items) < 3 {
			t.Errorf("%s: %d screens, unknown %v", r.Name, len(items), unknown)
		}
		for _, i := range items {
			if i.group == "camera" || i.group == "audio" || i.name == "trains" || i.name == "pomodoro" {
				t.Errorf("%s would play %s", r.Name, i.name)
			}
		}
	}
	for _, n := range []string{"rotate", "rotate:space"} {
		if _, err := e.Make(n); err != nil {
			t.Error(err)
		}
	}
	if _, err := e.Make("rotate:nope"); err == nil {
		t.Error("made an unknown set")
	}
	if err := e.SetPlaylist("x", Playlist{Items: []string{"rotate:space"}}); err == nil {
		t.Error("a playlist took a rotation")
	}
}

func TestParseRotations(t *testing.T) {
	sets, secs, err := ParseRotations("# mine\nseconds = 30\nMy Morning = weather, @news ,bigclock\n")
	if err != nil || secs != 30 || len(sets) != 1 || sets[0].Name != "my-morning" || strings.Join(sets[0].Items, "|") != "weather|@news|bigclock" {
		t.Fatalf("%v %v %v", sets, secs, err)
	}
	for _, bad := range []string{"weather", "x =", "seconds = 1"} {
		if _, _, err := ParseRotations(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	e := rotateEngine(t)
	if s, err := e.SetSetting("rotate", "Quiet = bigclock, nosuch"); err == nil {
		t.Errorf("saved an unknown screen: %v", s)
	}
	if _, err := e.SetSetting("rotate", "seconds = 5\nQuiet = bigclock, plasma"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range e.Programs() {
		found = found || p.Name == "rotate:quiet" && p.Group == "rotate"
	}
	if !found {
		t.Error("the new set isn't listed")
	}
}

func TestRotatePlays(t *testing.T) {
	e := rotateEngine(t)
	p := &rotateProgram{e: e, name: "rotate:t", set: Rotation{Name: "t", Items: []string{"bigclock", "plasma", "flipclock", "interference"}, Description: "bigclock, plasma, flipclock, interference"}, per: 5}
	seen := map[string]int{}
	last := ""
	for s := 0.0; s < 41; s += 0.25 {
		img := p.Frame(s, 0.25)
		if img == nil || img.Bounds() != image.Rect(0, 0, 1920, 462) {
			t.Fatalf("no frame at %.2f (%s)", s, p.cur.name)
		}
		if now := e.showing.Load().(string); now != last {
			last = now
			seen[now]++
		}
	}
	if len(seen) != 4 {
		t.Fatalf("showed %v", seen)
	}
	for n, c := range seen {
		if c < 1 || c > 3 {
			t.Errorf("%s showed %d times", n, c)
		}
	}
}
