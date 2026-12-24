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

// drawFrame returns the area of a frame that is different from the frame before,
// or nil if nothing is different. The first frame has no frame before it.
func drawFrame(before, frame []uint8, palette color.Palette) *image.Paletted {
	area := image.Rect(0, 0, Width, Height)
	if before != nil {
		area = image.Rectangle{}
		for led, index := range frame {
			if index != before[led] {
				area = area.Union(image.Rect(led%Width, led/Width, led%Width+1, led/Width+1))
			}
		}
		if area.Empty() {
			return nil
		}
	}
	img := image.NewPaletted(area, palette)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			index := frame[y*Width+x]
			if before != nil && index == before[y*Width+x] {
				index = unchanged
			}
			img.SetColorIndex(x, y, index)
		}
	}
	return img
}

// encodeGIF writes frames as a GIF. Frames that are equal become one long frame.
func encodeGIF(frames [][]uint8, times []int, palette color.Palette) ([]byte, error) {
	g := gif.GIF{Config: image.Config{ColorModel: palette, Width: Width, Height: Height}}
	var before []uint8
	for i, frame := range frames {
		img := drawFrame(before, frame, palette)
		if img == nil {
			g.Delay[len(g.Delay)-1] += times[i]
			continue
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, times[i])
		g.Disposal = append(g.Disposal, gif.DisposalNone)
		before = frame
	}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, &g); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// encodeParts writes frames as a list of GIFs. Each GIF holds as many frames as
// the memory of the clock allows, so a fast scene gets many short GIFs. It also
// returns the end of each GIF, as a frame number.
func encodeParts(frames [][]uint8, times []int, palette color.Palette) (parts [][]byte, ends []int, err error) {
	const (
		maxBytes = 16300
		// overhead is the size of a GIF without its frames, and hold is the time that the
		// last frame waits, so a part does not start again before the next one loads.
		overhead = 13 + 3*(unchanged+1) + 1
		loop     = 19
		hold     = 50
	)
	frameSize := func(before, frame []uint8) (int, error) {
		img := drawFrame(before, frame, palette)
		if img == nil {
			return 0, nil
		}
		var out bytes.Buffer
		err := gif.EncodeAll(&out, &gif.GIF{
			Image: []*image.Paletted{img}, Delay: []int{1}, Disposal: []byte{gif.DisposalNone},
			Config: image.Config{ColorModel: palette, Width: Width, Height: Height},
		})
		return out.Len() - overhead, err
	}
	for start := 0; start < len(frames); {
		size, err := frameSize(nil, frames[start])
		if err != nil {
			return nil, nil, err
		}
		size += overhead + loop
		end := start + 1
		for ; end < len(frames); end++ {
			more, err := frameSize(frames[end-1], frames[end])
			if err != nil {
				return nil, nil, err
			}
			if size += more; size > maxBytes {
				break
			}
		}
		delays := slices.Clone(times[start:end])
		delays[len(delays)-1] += hold
		data, err := encodeGIF(frames[start:end], delays, palette)
		if err != nil {
			return nil, nil, err
		}
		parts, ends = append(parts, data), append(ends, end)
		start = end
	}
	return parts, ends, nil
}
