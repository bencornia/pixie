package convert

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
)

const (
	// cell is the number of video samples for each LED, in both directions.
	cell = 8
	// rawFrame is the size of one RGB frame from ffmpeg in bytes.
	rawFrame = Width * cell * Height * cell * 3
)

// Frame holds the red, green and blue of each LED, row by row.
type Frame [Width * Height][3]float64

// linear is the brightness of each video value in linear light.
var linear = func() (t [256]float64) {
	for i := range t {
		t[i] = math.Pow(float64(i)/255, 2.2)
	}
	return t
}()

// frameReader turns the raw video from ffmpeg into frames while it arrives, so a long video needs little memory.
type frameReader struct {
	rest   []byte
	frames []Frame
}

// Write takes the next bytes of the raw video.
func (r *frameReader) Write(p []byte) (int, error) {
	r.rest = append(r.rest, p...)
	n := 0
	for ; len(r.rest)-n >= rawFrame; n += rawFrame {
		r.frames = append(r.frames, toLEDs(r.rest[n:n+rawFrame]))
	}
	r.rest = append(r.rest[:0], r.rest[n:]...)
	return len(p), nil
}

// toLEDs averages the part of the frame of each LED in linear light. It mixes in
// the brightest samples, so small lights stay visible.
func toLEDs(raw []byte) Frame {
	const (
		peak      = 0.35
		brightest = 6
	)
	var f Frame
	var samples [cell * cell][3]float64
	for led := range f {
		var mean, bright [3]float64
		for i := range samples {
			x, y := led%Width*cell+i%cell, led/Width*cell+i/cell
			at := (y*Width*cell + x) * 3
			for c := range 3 {
				samples[i][c] = linear[raw[at+c]]
				mean[c] += samples[i][c] / float64(len(samples))
			}
		}
		slices.SortFunc(samples[:], func(a, b [3]float64) int {
			return cmp.Compare(b[0]+b[1]+b[2], a[0]+a[1]+a[2])
		})
		for _, s := range samples[:brightest] {
			for c := range 3 {
				bright[c] += s[c] / brightest
			}
		}
		for c := range 3 {
			f[led][c] = mean[c]*(1-peak) + bright[c]*peak
		}
	}
	return f
}

// readShot reads the frames of one shot in linear light. The width of the crop
// follows the 4:1 shape of the display. If the video is too narrow for that, it
// uses the full width, and the picture gets flatter.
func readShot(ctx context.Context, run Exec, path string, fps float64, s Shot) ([]Frame, error) {
	filter := fmt.Sprintf("fps=%g,select='between(n,%d,%d)',"+
		"crop=w='min(iw,ih*%g)':h='ih*%g':x='clip(iw*%g-ow/2,0,iw-ow)':y='clip(ih*%g-oh/2,0,ih-oh)',"+
		"scale=%d:%d:flags=area",
		fps, s.Start, s.End-1, s.Height*Width/Height, s.Height, s.X, s.Y, Width*cell, Height*cell)
	var r frameReader
	err := run(ctx, &r, "ffmpeg", "-nostdin", "-v", "error", "-i", path, "-an", "-vf", filter,
		"-fps_mode", "passthrough", "-frames:v", strconv.Itoa(s.End-s.Start), "-f", "rawvideo", "-pix_fmt", "rgb24", "-")
	if err != nil {
		return nil, err
	}
	if len(r.frames) == 0 {
		return nil, fmt.Errorf("%s has no frames from frame %d on", path, s.Start)
	}
	return r.frames, nil
}

// grade changes linear light to LED values from 0 to 255: more color, but the
// same hue, full brightness for the brightest parts, and true black for the dark parts.
func grade(frames []Frame, gamma float64) {
	const (
		saturation = 1.5
		floor      = 24
	)
	peaks := make([]float64, 0, len(frames)*Width*Height)
	for i := range frames {
		for led, v := range frames[i] {
			grey := (v[0] + v[1] + v[2]) / 3
			boost := saturation
			if low := min(v[0], v[1], v[2]); low < grey {
				boost = min(saturation, grey/(grey-low))
			}
			for c := range 3 {
				v[c] = max(grey+(v[c]-grey)*boost, 0)
			}
			frames[i][led] = v
			peaks = append(peaks, max(v[0], v[1], v[2]))
		}
	}
	slices.Sort(peaks)
	level := max(peaks[(len(peaks)-1)*99/100], 1e-3)
	for i := range frames {
		for led, v := range frames[i] {
			for c := range 3 {
				v[c] = math.Pow(min(v[c]/level, 1), gamma/2.2) * 255
			}
			if max(v[0], v[1], v[2]) < floor {
				v = [3]float64{}
			}
			frames[i][led] = v
		}
	}
}

// steady keeps an LED as it is until its color changes clearly. This stops flicker and makes the GIFs smaller.
func steady(frames []Frame) {
	const threshold = 12
	for i := 1; i < len(frames); i++ {
		for led, v := range frames[i] {
			old := frames[i-1][led]
			if max(math.Abs(v[0]-old[0]), math.Abs(v[1]-old[1]), math.Abs(v[2]-old[2])) <= threshold {
				frames[i][led] = old
			}
		}
	}
}

// split returns the end frame of each part. A part ends at the last hard cut
// that it can reach, or after the longest length.
func split(frames []Frame, longest int) []int {
	const hardCut = 25
	var ends []int
	for start := 0; start < len(frames); {
		stop := min(start+longest, len(frames))
		if stop < len(frames) {
			for i := stop; i >= start+max(longest/3, 1); i-- {
				var change float64
				for led, v := range frames[i] {
					for c := range 3 {
						change += math.Abs(v[c] - frames[i-1][led][c])
					}
				}
				if change/(Width*Height*3) > hardCut {
					stop = i
					break
				}
			}
		}
		ends = append(ends, stop)
		start = stop
	}
	return ends
}
