// Package convert turns videos into GIFs and tunes that the clock can play.
package convert

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

const (
	// Width and Height are the size of the display in LEDs.
	Width  = 32
	Height = 8
)

// Exec runs a program and writes its output to out, so tests can replace it.
type Exec func(ctx context.Context, out io.Writer, name string, args ...string) error

// SystemExec runs a program on this computer. The error contains what the program printed to stderr.
func SystemExec(ctx context.Context, out io.Writer, name string, args ...string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = out, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Shot is a part of the video with its own crop.
type Shot struct {
	// Start is the first frame, and End is the frame after the last one.
	Start, End int
	// Height is the part of the frame height to keep, from 0 to 1.
	Height float64
	// X and Y are the center of the crop, from 0 to 1.
	X, Y float64
}

// WholeVideo returns one shot for the full video, which keeps the given part of the frame height.
func WholeVideo(height float64) []Shot {
	return []Shot{{End: math.MaxInt32, Height: height, X: 0.5, Y: 0.5}}
}

// ParseShots reads a shot list. Each line has "start end height x y", and text after a # is a comment.
func ParseShots(text string) ([]Shot, error) {
	var shots []Shot
	for i, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 5 {
			return nil, fmt.Errorf("shot list line %d: want start, end, height, x and y, got %d values", i+1, len(fields))
		}
		var v [5]float64
		for j, field := range fields {
			n, err := strconv.ParseFloat(field, 64)
			if err != nil {
				return nil, fmt.Errorf("shot list line %d: %q is not a number", i+1, field)
			}
			v[j] = n
		}
		s := Shot{Start: int(v[0]), End: int(v[1]), Height: v[2], X: v[3], Y: v[4]}
		if float64(s.Start) != v[0] || float64(s.End) != v[1] || s.Start < 0 || s.End <= s.Start {
			return nil, fmt.Errorf("shot list line %d: start and end must be frame numbers, and end must be after start", i+1)
		}
		if !(s.Height > 0 && s.Height <= 1 && s.X >= 0 && s.X <= 1 && s.Y >= 0 && s.Y <= 1) {
			return nil, fmt.Errorf("shot list line %d: height, x and y must be from 0 to 1", i+1)
		}
		shots = append(shots, s)
	}
	if len(shots) == 0 {
		return nil, fmt.Errorf("the shot list is empty")
	}
	return shots, nil
}
