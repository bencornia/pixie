package convert

import (
	"context"
	"fmt"
	"strings"
	"text/template"

	_ "embed"
)

// block is the unit of storage on the clock. Each file uses full blocks.
const block = 4096

// playerSource is the Berry app that plays the parts of a clip.
//
//go:embed player.ax.tmpl
var playerSource string

// player is the parsed playerSource.
var player = template.Must(template.New("player").Parse(playerSource))

// VideoOptions says how to convert a video.
type VideoOptions struct {
	FPS float64
	// Gamma makes the picture darker if it is higher. The clock adds its own gamma.
	Gamma float64
	// Size is the most space that the GIFs can use on the clock, in bytes. To fit, slow scenes get fewer frames.
	Size  int
	Shots []Shot
}

// Clip is a converted video.
type Clip struct {
	// Frames is the number of different frames in the GIFs.
	Frames int
	// Size is the space that the GIFs use on the clock, in bytes.
	Size int
	// GIFs are the parts of the clip. They play one after the other.
	GIFs [][]byte
	// Ends is the end time of each GIF in ms.
	Ends []int
}

// Video converts a video to GIFs with the size of the display. Each LED shows the color of its part of the frame.
func Video(ctx context.Context, run Exec, path string, o VideoOptions) (Clip, error) {
	var frames []Frame
	for _, s := range o.Shots {
		shot, err := readShot(ctx, run, path, o.FPS, s)
		if err != nil {
			return Clip{}, err
		}
		frames = append(frames, shot...)
	}
	grade(frames, o.Gamma)
	steady(frames, 12)
	palette := makePalette(frames)
	indexes := toIndexes(frames, palette)
	times := frameTimes(len(frames), o.FPS)
	encode := func(limit float64) (Clip, error) {
		kept := thin(frames, limit)
		shown, delays := make([][]uint8, len(kept)), make([]int, len(kept))
		at := -1
		for i, t := range times {
			if at+1 < len(kept) && kept[at+1] == i {
				at++
				shown[at] = indexes[i]
			}
			delays[at] += t
		}
		parts, ends, err := encodeParts(shown, delays, palette)
		clip := Clip{Frames: len(kept), GIFs: parts}
		now, frame := 0, 0
		for i, end := range ends {
			for ; frame < end; frame++ {
				now += delays[frame] * 10
			}
			clip.Ends = append(clip.Ends, now)
			clip.Size += (len(parts[i]) + block - 1) / block * block
		}
		return clip, err
	}
	clip, err := encode(0)
	if err != nil || clip.Size <= o.Size {
		return clip, err
	}
	steady(frames, 28)
	indexes = toIndexes(frames, palette)
	low, high := 0.0, 32.0
	if clip, err = encode(high); err != nil {
		return Clip{}, err
	}
	if clip.Size > o.Size {
		return Clip{}, fmt.Errorf("the video is too long: it needs %d KB, and the limit is %d KB", clip.Size/1024, o.Size/1024)
	}
	for range 8 {
		limit := (low + high) / 2
		next, err := encode(limit)
		if err != nil {
			return Clip{}, err
		}
		if next.Size <= o.Size {
			clip, high = next, limit
		} else {
			low = limit
		}
	}
	return clip, nil
}

// GIFName returns the file name of part i of a clip.
func GIFName(app string, i int) string {
	return fmt.Sprintf("%s-%d.gif", app, i)
}

// Script returns the Berry app that plays the clip.
func (c Clip) Script(app string) (string, error) {
	var out strings.Builder
	err := player.Execute(&out, map[string]any{
		"Name":    app,
		"Seconds": (c.Ends[len(c.Ends)-1] + 500) / 1000,
		"Last":    len(c.Ends) - 1,
		"Ends":    strings.ReplaceAll(strings.Trim(fmt.Sprint(c.Ends), "[]"), " ", ","),
	})
	return out.String(), err
}
