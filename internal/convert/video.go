package convert

import (
	"context"
	"fmt"
	"strings"
	"text/template"

	_ "embed"
)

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
	// Part is the longest GIF in seconds. The clock loads a full GIF into its small memory.
	Part  float64
	Shots []Shot
}

// Clip is a converted video.
type Clip struct {
	Frames int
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
	steady(frames)
	palette := makePalette(frames)
	indexes := toIndexes(frames, palette)
	times := frameTimes(len(frames), o.FPS)
	clip := Clip{Frames: len(frames)}
	start, now := 0, 0
	for _, end := range split(frames, max(int(o.Part*o.FPS), 1)) {
		data, err := encodePart(indexes[start:end], times[start:end], palette)
		if err != nil {
			return Clip{}, err
		}
		for _, t := range times[start:end] {
			now += t * 10
		}
		clip.GIFs = append(clip.GIFs, data)
		clip.Ends = append(clip.Ends, now)
		start = end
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
