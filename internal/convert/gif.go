package convert

import (
	"bytes"
	"cmp"
	"image"
	"image/color"
	"image/gif"
	"math"
	"slices"
)

// unchanged is the palette index for an LED that does not change.
const unchanged = 255

// frameTimes returns the time of each frame in GIF units of 10 ms. The rounding
// error moves on to the next frame, so the clip keeps its length.
func frameTimes(count int, fps float64) []int {
	times := make([]int, count)
	for i := range times {
		times[i] = int(math.Round(float64(i+1)*100/fps)) - int(math.Round(float64(i)*100/fps))
	}
	return times
}

// makePalette returns the 255 colors that fit the frames best, and a
// transparent color as the last one. It uses median cut, and then moves each color to the
// average of its LEDs.
func makePalette(frames []Frame) color.Palette {
	type entry struct {
		rgb   [3]float64
		count float64
	}
	counts := map[[3]uint8]int{}
	for i := range frames {
		for _, v := range frames[i] {
			counts[toRGB(v)]++
		}
	}
	all := make([]entry, 0, len(counts))
	for c, n := range counts {
		all = append(all, entry{[3]float64{float64(c[0]), float64(c[1]), float64(c[2])}, float64(n)})
	}
	slices.SortFunc(all, func(a, b entry) int { return slices.Compare(a.rgb[:], b.rgb[:]) })

	boxes := [][]entry{all}
	for len(boxes) < unchanged {
		best, axis, most := -1, 0, 0.0
		for i, box := range boxes {
			var count float64
			for _, e := range box {
				count += e.count
			}
			for c := range 3 {
				low, high := math.Inf(1), math.Inf(-1)
				for _, e := range box {
					low, high = min(low, e.rgb[c]), max(high, e.rgb[c])
				}
				if score := (high - low) * math.Sqrt(count); score > most {
					best, axis, most = i, c, score
				}
			}
		}
		if best < 0 {
			break
		}
		box := boxes[best]
		slices.SortStableFunc(box, func(a, b entry) int { return cmp.Compare(a.rgb[axis], b.rgb[axis]) })
		var total, half float64
		for _, e := range box {
			total += e.count
		}
		cut := 0
		for half < total/2 && cut < len(box)-1 {
			half += box[cut].count
			cut++
		}
		if first := box[0].rgb[axis]; box[cut].rgb[axis] == first {
			for box[cut].rgb[axis] == first {
				cut++
			}
		} else {
			for box[cut].rgb[axis] == box[cut-1].rgb[axis] {
				cut--
			}
		}
		boxes[best] = box[:cut]
		boxes = append(boxes, box[cut:])
	}

	centers := make([][3]float64, len(boxes))
	for round := range 3 {
		if round > 0 {
			for i := range boxes {
				boxes[i] = nil
			}
			for _, e := range all {
				i := nearest(centers, e.rgb)
				boxes[i] = append(boxes[i], e)
			}
		}
		for i, box := range boxes {
			var sum [3]float64
			var count float64
			for _, e := range box {
				for c := range 3 {
					sum[c] += e.rgb[c] * e.count
				}
				count += e.count
			}
			if count > 0 {
				centers[i] = [3]float64{sum[0] / count, sum[1] / count, sum[2] / count}
			}
		}
	}

	palette := make(color.Palette, unchanged+1)
	for i := range palette {
		palette[i] = color.RGBA{A: 255}
	}
	for i, c := range centers {
		rgb := toRGB(c)
		palette[i] = color.RGBA{rgb[0], rgb[1], rgb[2], 255}
	}
	palette[unchanged] = color.RGBA{}
	return palette
}

// toRGB rounds a color to bytes.
func toRGB(v [3]float64) [3]uint8 {
	return [3]uint8{uint8(math.Round(v[0])), uint8(math.Round(v[1])), uint8(math.Round(v[2]))}
}

// nearest returns the index of the center that is closest to a color.
func nearest(centers [][3]float64, v [3]float64) int {
	best, least := 0, math.Inf(1)
	for i, c := range centers {
		r, g, b := c[0]-v[0], c[1]-v[1], c[2]-v[2]
		if d := r*r + g*g + b*b; d < least {
			best, least = i, d
		}
	}
	return best
}

// toIndexes returns the palette index of each LED in each frame.
func toIndexes(frames []Frame, palette color.Palette) [][]uint8 {
	centers := make([][3]float64, unchanged)
	for i := range centers {
		c := palette[i].(color.RGBA)
		centers[i] = [3]float64{float64(c.R), float64(c.G), float64(c.B)}
	}
	known := map[[3]uint8]uint8{}
	out := make([][]uint8, len(frames))
	for i := range frames {
		out[i] = make([]uint8, len(frames[i]))
		for led, v := range frames[i] {
			key := toRGB(v)
			index, ok := known[key]
			if !ok {
				index = uint8(nearest(centers, [3]float64{float64(key[0]), float64(key[1]), float64(key[2])}))
				known[key] = index
			}
			out[i][led] = index
		}
	}
	return out
}

// encodeGIF writes frames as a GIF. Each frame holds only the area that changes, and equal frames become one long frame.
func encodeGIF(frames [][]uint8, times []int, palette color.Palette) ([]byte, error) {
	g := gif.GIF{Config: image.Config{ColorModel: palette, Width: Width, Height: Height}}
	for i, frame := range frames {
		area := image.Rect(0, 0, Width, Height)
		if i > 0 {
			area = image.Rectangle{}
			for led, index := range frame {
				if index != frames[i-1][led] {
					area = area.Union(image.Rect(led%Width, led/Width, led%Width+1, led/Width+1))
				}
			}
			if area.Empty() {
				g.Delay[len(g.Delay)-1] += times[i]
				continue
			}
		}
		img := image.NewPaletted(area, palette)
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				index := frame[y*Width+x]
				if i > 0 && index == frames[i-1][y*Width+x] {
					index = unchanged
				}
				img.SetColorIndex(x, y, index)
			}
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, times[i])
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, &g); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// encodePart writes one part of the clip. If the GIF is too large for the memory
// of the clock, it keeps only every second frame. The last frame waits, so the
// part does not start again before the next one loads.
func encodePart(frames [][]uint8, times []int, palette color.Palette) ([]byte, error) {
	const (
		maxBytes = 16000
		hold     = 50
	)
	times = slices.Clone(times)
	times[len(times)-1] += hold
	data, err := encodeGIF(frames, times, palette)
	if err != nil || len(data) <= maxBytes {
		return data, err
	}
	var half [][]uint8
	var pairs []int
	for i, frame := range frames {
		if i%2 == 0 {
			half, pairs = append(half, frame), append(pairs, times[i])
		} else {
			pairs[len(pairs)-1] += times[i]
		}
	}
	return encodeGIF(half, pairs, palette)
}
