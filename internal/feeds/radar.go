package feeds

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/png" // radar tiles
	"math"
	"sync"
	"time"
)

// RadarURL is RainViewer's index of radar pictures: two hours, ten minutes apart, no key.
var RadarURL = "https://api.rainviewer.com/public/weather-maps.json"

const (
	radarZoom  = 6
	radarTile  = 512
	radarWorld = radarTile << radarZoom // pixels round the world
)

// RadarXY is a place in world pixels (Web Mercator) at the radar's scale.
func RadarXY(lat, lon float64) (float64, float64) {
	s := math.Sin(lat * math.Pi / 180)
	return (lon + 180) / 360 * radarWorld, (0.5 - math.Log((1+s)/(1-s))/(4*math.Pi)) * radarWorld
}

// RadarKm is the size of a pixel at a latitude.
func RadarKm(lat float64) float64 {
	return 40075.017 * math.Cos(lat*math.Pi/180) / radarWorld
}

// RadarFrame is the rain over a view at one time; clear where it is dry.
type RadarFrame struct {
	At    time.Time
	Image *image.RGBA
}

// RadarFetcher keeps the tiles it has, since all but the newest frame are the same next time.
type RadarFetcher struct {
	mu   sync.Mutex
	have map[string]image.Image
}

// Fetch returns the last n frames, oldest first, for a w by h view centred on a place.
func (r *RadarFetcher) Fetch(lat, lon float64, w, h, n int) ([]RadarFrame, error) {
	var idx struct {
		Host  string `json:"host"`
		Radar struct {
			Past []struct {
				Time int64  `json:"time"`
				Path string `json:"path"`
			} `json:"past"`
		} `json:"radar"`
	}
	if err := getJSON(RadarURL, &idx); err != nil {
		return nil, err
	}
	past := idx.Radar.Past
	if len(past) == 0 {
		return nil, fmt.Errorf("rainviewer: no radar pictures")
	}
	past = past[max(0, len(past)-n):]
	cx, cy := RadarXY(lat, lon)
	x0, y0 := int(cx)-w/2, int(cy)-h/2
	r.mu.Lock()
	old := r.have
	r.mu.Unlock()
	fresh := map[string]image.Image{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error
	sem := make(chan struct{}, 6)
	tiles := 1 << radarZoom
	out := make([]RadarFrame, len(past))
	for i, p := range past {
		out[i] = RadarFrame{At: time.Unix(p.Time, 0), Image: image.NewRGBA(image.Rect(0, 0, w, h))}
		for ty := floorDiv(y0, radarTile); ty <= floorDiv(y0+h-1, radarTile); ty++ {
			if ty < 0 || ty >= tiles {
				continue
			}
			for tx := floorDiv(x0, radarTile); tx <= floorDiv(x0+w-1, radarTile); tx++ {
				// colour scheme 2, smoothed, with snow
				u := fmt.Sprintf("%s%s/%d/%d/%d/%d/2/1_1.png", idx.Host, p.Path, radarTile, radarZoom, ((tx%tiles)+tiles)%tiles, ty)
				at := image.Pt(tx*radarTile-x0, ty*radarTile-y0)
				dst := out[i].Image
				wg.Add(1)
				go func() {
					defer wg.Done()
					img := old[u]
					if img == nil {
						sem <- struct{}{}
						var err error
						img, err = fetchImage(u)
						<-sem
						if err != nil {
							mu.Lock()
							firstErr = err
							mu.Unlock()
							return
						}
					}
					mu.Lock()
					fresh[u] = img
					mu.Unlock()
					// tiles don't overlap, so they can be drawn at once
					draw.Draw(dst, image.Rectangle{Min: at, Max: at.Add(image.Pt(radarTile, radarTile))}, img, img.Bounds().Min, draw.Src)
				}()
			}
		}
	}
	wg.Wait()
	r.mu.Lock()
	r.have = fresh
	r.mu.Unlock()
	if firstErr != nil {
		return nil, firstErr // the tiles that came are kept for the retry
	}
	return out, nil
}

func floorDiv(a, b int) int { return int(math.Floor(float64(a) / float64(b))) }
