// Package scene renders scrolling 32x8 GIF scenes for the TC001 clock.
package scene

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"strings"
)

const (
	Width     = 32
	Height    = 8
	hueSteps  = 64
	snowCycle = 11
	textGap   = 8
	figureGap = 4
	ropeLen   = 4
	ropeRow   = 3
	bannerPad = 2
)

// Scene describes a scrolling scene. It is saved inside the GIF so that the
// GIF can be rendered again with a different name.
type Scene struct {
	Template string   `json:"template"`
	Name     string   `json:"name"`
	Lead     []string `json:"lead,omitempty"`
	Banner   bool     `json:"banner,omitempty"`
	Small    bool     `json:"small,omitempty"`
	Figures  []string `json:"figures"`
	Snow     int      `json:"snow"`
	DelayMS  int      `json:"delay_ms"`
	Seed     uint64   `json:"seed"`
}

// RobotCoke returns the scene of gifs/robot-coke.gif.
func RobotCoke() Scene {
	return Scene{
		Template: "Merry Christmas {name}!",
		Figures:  []string{"man-red", "cola", "robot", "cat"},
		Snow:     12,
		DelayMS:  60,
		Seed:     11,
	}
}

// DogTea returns the scene of gifs/dog-tea.gif.
func DogTea() Scene {
	return Scene{
		Template: "Merry Christmas {name}!",
		Figures:  []string{"man-long-brown", "tea", "dog", "crab"},
		Snow:     12,
		DelayMS:  60,
		Seed:     13,
	}
}

// HotCocoa returns the scene of gifs/hot-cocoa.gif: a plane pulls
// the text on a banner.
func HotCocoa() Scene {
	return Scene{
		Template: "Merry Christmas {name}!",
		Lead:     []string{"plane"},
		Banner:   true,
		Small:    true,
		Figures:  []string{"man-goatee", "cocoa", "n-logo"},
		Snow:     12,
		DelayMS:  60,
		Seed:     17,
	}
}

// Scenes returns the built-in scenes by GIF file name.
func Scenes() map[string]Scene {
	return map[string]Scene{
		"robot-coke.gif": RobotCoke(),
		"dog-tea.gif":    DogTea(),
		"hot-cocoa.gif":  HotCocoa(),
	}
}

// Text returns the scene text with {name} replaced by the scene name. Without
// a name, the placeholder and the space before it are removed.
func (s Scene) Text() string {
	if s.Name == "" {
		return strings.ReplaceAll(strings.ReplaceAll(s.Template, " {name}", ""), "{name}", "")
	}
	return strings.ReplaceAll(s.Template, "{name}", s.Name)
}

// Palette returns the fixed palette of every rendered frame: black, snow,
// the art colors, then hueSteps rainbow colors for the text.
func Palette() color.Palette {
	p := color.Palette{color.RGBA{0, 0, 0, 255}, snowColor}
	for i := 0; i < len(artKeys); i++ {
		p = append(p, artColors[artKeys[i]])
	}
	for i := 0; i < hueSteps; i++ {
		p = append(p, hueColor(i))
	}
	return p
}

// hueColor returns the fully saturated rainbow color for hue step i of hueSteps.
func hueColor(i int) color.RGBA {
	h := float64(i) / hueSteps * 6
	sector := int(h)
	f := h - float64(sector)
	q, t := 1-f, f
	var r, g, b float64
	switch sector % 6 {
	case 0:
		r, g, b = 1, t, 0
	case 1:
		r, g, b = q, 1, 0
	case 2:
		r, g, b = 0, 1, t
	case 3:
		r, g, b = 0, q, 1
	case 4:
		r, g, b = t, 0, 1
	default:
		r, g, b = 1, 0, q
	}
	return color.RGBA{uint8(r * 255), uint8(g * 255), uint8(b * 255), 255}
}

// cell is one pixel of the scrolling strip: either a text pixel of
// character char, or an art pixel with palette index art.
type cell struct {
	text bool
	char int
	art  uint8
}

// placeFigures draws the named figures into strip from x with figureGap
// between them and returns the x after the last figure.
func placeFigures(strip map[image.Point]cell, x int, names []string) (int, error) {
	for i, name := range names {
		art, ok := figures[name]
		if !ok {
			return 0, fmt.Errorf("unknown figure %q", name)
		}
		if i > 0 {
			x += figureGap
		}
		for y, row := range art {
			for c := 0; c < len(row); c++ {
				if row[c] != '.' {
					strip[image.Pt(x+c, y)] = cell{art: artIndex(row[c])}
				}
			}
		}
		x += len(art[0])
	}
	return x, nil
}

// artIndex returns the palette index of an art key.
func artIndex(key byte) uint8 {
	return uint8(2 + strings.IndexByte(artKeys, key))
}

// layout returns the strip pixels for the lead figures, the text (on a banner
// if s.Banner), and the figures, and the strip length.
func (s Scene) layout() (map[image.Point]cell, int, error) {
	strip := map[image.Point]cell{}
	x, err := placeFigures(strip, 0, s.Lead)
	if err != nil {
		return nil, 0, err
	}
	bannerStart := x
	if s.Banner {
		for i := 0; i < ropeLen; i++ {
			strip[image.Pt(x+i, ropeRow)] = cell{art: artIndex(ropeKey)}
		}
		x += ropeLen
		bannerStart = x
		x += bannerPad
	} else if len(s.Lead) > 0 {
		x += figureGap
	}
	var missing []string
	for i, r := range []rune(s.Text()) {
		rows, ok := glyphRows(r, s.Small)
		if !ok {
			missing = append(missing, fmt.Sprintf("%q", r))
			continue
		}
		for y, row := range rows {
			for c := 0; c < len(row); c++ {
				if row[c] == '#' {
					strip[image.Pt(x+c, y+(Height-len(rows))/2)] = cell{text: true, char: i}
				}
			}
		}
		x += len(rows[0]) + 1
	}
	if len(missing) > 0 {
		return nil, 0, fmt.Errorf("the font has no glyph for %s", strings.Join(missing, ", "))
	}
	if s.Banner {
		x += bannerPad - 1
		for bx := bannerStart; bx < x; bx++ {
			for y := 0; y < Height; y++ {
				if _, ok := strip[image.Pt(bx, y)]; !ok {
					strip[image.Pt(bx, y)] = cell{art: artIndex(bannerKey)}
				}
			}
		}
	}
	if x > 0 {
		x += textGap
	}
	x, err = placeFigures(strip, x, s.Figures)
	if err != nil {
		return nil, 0, err
	}
	return strip, x, nil
}

// Snowflakes returns the snowflake pixels on screen at frame k of an n-frame
// loop. Each flake falls a whole number of times per loop, so frame n
// equals frame 0 and the GIF loops without a jump.
func Snowflakes(k, n, count int, seed uint64) map[image.Point]bool {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	flakes := map[image.Point]bool{}
	for i := 0; i < count; i++ {
		x0 := rng.IntN(Width)
		phase := rng.Float64() * snowCycle
		lo, hi := max(1, n/40), max(1, n/22)
		falls := lo + rng.IntN(hi-lo+1)
		swayPeriod := 1 + rng.IntN(3)
		swayPhase := rng.Float64() * 2 * math.Pi
		y := int(phase+float64(k*falls*snowCycle)/float64(n))%snowCycle - (snowCycle - Height)
		sway := 0
		if math.Sin(2*math.Pi*float64(swayPeriod*k)/float64(n)+swayPhase) > 0.3 {
			sway = 1
		}
		if y >= 0 {
			flakes[image.Pt((x0+sway)%Width, y)] = true
		}
	}
	return flakes
}

// Frames renders the scene: the strip scrolls in from the right edge and out
// at the left edge, with snow behind it.
func (s Scene) Frames() ([]*image.Paletted, error) {
	strip, length, err := s.layout()
	if err != nil {
		return nil, err
	}
	nChars := max(1, len([]rune(s.Text())))
	pal := Palette()
	total := length + Width
	frames := make([]*image.Paletted, 0, total)
	for k := 0; k < total; k++ {
		img := image.NewPaletted(image.Rect(0, 0, Width, Height), pal)
		for p := range Snowflakes(k, total, s.Snow, s.Seed) {
			img.SetColorIndex(p.X, p.Y, 1)
		}
		hueShift := k * hueSteps / total
		for p, c := range strip {
			vx := p.X - (k - Width)
			if vx < 0 || vx >= Width {
				continue
			}
			idx := c.art
			if c.text {
				step := (c.char*hueSteps/nChars + hueShift) % hueSteps
				idx = uint8(2 + len(artKeys) + step)
			}
			img.SetColorIndex(vx, p.Y, idx)
		}
		frames = append(frames, img)
	}
	return frames, nil
}
