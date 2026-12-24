package convert

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/gif"
	"io"
	"math"
	"math/rand/v2"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fill returns a frame with one color.
func fill(r, g, b float64) (f Frame) {
	for led := range f {
		f[led] = [3]float64{r, g, b}
	}
	return f
}

// rawVideo returns one raw frame with a filled box, in samples.
func rawVideo(x0, y0, x1, y1 int, r, g, b byte) []byte {
	raw := make([]byte, rawFrame)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			copy(raw[(y*Width*cell+x)*3:], []byte{r, g, b})
		}
	}
	return raw
}

// play decodes a GIF as a display shows it, and returns the frames and their times.
func play(t *testing.T, data []byte) ([]*image.RGBA, []int) {
	t.Helper()
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	screen := image.NewRGBA(image.Rect(0, 0, Width, Height))
	var frames []*image.RGBA
	for _, img := range g.Image {
		draw.Draw(screen, img.Bounds(), img, img.Bounds().Min, draw.Over)
		frames = append(frames, &image.RGBA{Pix: slices.Clone(screen.Pix), Stride: screen.Stride, Rect: screen.Rect})
	}
	return frames, g.Delay
}

// sum adds up a list.
func sum(list []int) (total int) {
	for _, v := range list {
		total += v
	}
	return total
}

// TestParseShots checks a good shot list and the line numbers in the errors.
func TestParseShots(t *testing.T) {
	got, err := ParseShots("# start end height x y\n\n0 40 0.65 0.5 0.5 # one\n50 60 1 0 1\n")
	want := []Shot{{0, 40, 0.65, 0.5, 0.5}, {50, 60, 1, 0, 1}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	for text, message := range map[string]string{
		"# nothing":        "empty",
		"\n0 40 0.5 0.5":   "line 2: want start",
		"0 x 0.5 0.5 0.5":  `line 1: "x" is not a number`,
		"9 9 0.5 0.5 0.5":  "end must be after start",
		"-1 9 0.5 0.5 0.5": "frame numbers",
		"0 9.5 1 0.5 0.5":  "frame numbers",
		"0 9 0 0.5 0.5":    "from 0 to 1",
		"0 9 NaN 0.5 0.5":  "from 0 to 1",
		"0 9 1 1.5 0.5":    "from 0 to 1",
	} {
		if _, err := ParseShots(text); err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%q: got %v, want %q", text, err, message)
		}
	}
}

// TestFrameReaderShowsEachPartOnItsLED sends the video in small pieces, as a pipe does.
func TestFrameReaderShowsEachPartOnItsLED(t *testing.T) {
	raw := slices.Concat(rawVideo(40, 16, 48, 24, 255, 0, 0), rawVideo(0, 0, 3, 2, 255, 255, 255))
	var r frameReader
	for piece := range slices.Chunk(raw, 5000) {
		if n, err := r.Write(piece); n != len(piece) || err != nil {
			t.Fatal(n, err)
		}
	}
	if len(r.frames) != 2 {
		t.Fatalf("%d frames", len(r.frames))
	}
	for led, v := range r.frames[0] {
		want := 0.0
		if led == 2*Width+5 {
			want = 1
		}
		if math.Abs(v[0]-want) > 1e-9 || v[1] != 0 {
			t.Errorf("LED %d is %v", led, v)
		}
	}
	if small := r.frames[1][0][0]; small < 0.35 || small > 0.6 {
		t.Errorf("a small light has brightness %v", small)
	}
}

// TestGradeUsesFullRangeAndBlack checks the brightest and the darkest parts.
func TestGradeUsesFullRangeAndBlack(t *testing.T) {
	f := fill(0, 0, 0)
	for led := range 20 {
		f[led] = [3]float64{0.5, 0.5, 0.5}
	}
	f[20] = [3]float64{0.001, 0.001, 0.001}
	f[21] = [3]float64{0.3, 0.2, 0.2}
	frames := []Frame{f}
	grade(frames, 1.1)
	if frames[0][0][0] != 255 || frames[0][20] != [3]float64{} {
		t.Errorf("bright %v dark %v", frames[0][0], frames[0][20])
	}
	if v := frames[0][21]; v[0] < v[1]*1.3 {
		t.Errorf("weak color %v", v)
	}
	black := []Frame{{}}
	grade(black, 1.1)
	if black[0] != (Frame{}) {
		t.Error("black video is not black")
	}
}

// TestGradeKeepsTheHue checks that more color does not turn orange lava into red.
func TestGradeKeepsTheHue(t *testing.T) {
	f := fill(1, 0.13, 0)
	f[0] = [3]float64{0.8, 0.4, 0.2}
	frames := []Frame{f}
	grade(frames, 2.2)
	if v := frames[0][5]; math.Abs(v[1]/v[0]-0.13) > 0.01 {
		t.Errorf("orange is %v", v)
	}
	if v := frames[0][0]; v[2]/v[0] > 0.2 || math.Abs((v[0]-v[1])/(v[1]-v[2])-2) > 0.01 {
		t.Errorf("pale orange is %v", v)
	}
}

// TestSteadyIgnoresNoiseButNotSlowFades checks that a slow fade does not stop.
func TestSteadyIgnoresNoiseButNotSlowFades(t *testing.T) {
	frames := make([]Frame, 40)
	for i := range frames {
		frames[i][0][0] = float64(i % 2 * 5)
		frames[i][1][0] = float64(i)
	}
	steady(frames, 12)
	if frames[39][0][0] != 0 || frames[39][1][0] < 26 {
		t.Errorf("noise %v fade %v", frames[39][0], frames[39][1])
	}
}

// TestFrameTimesDoNotDrift checks a frame time that GIF cannot store exactly.
func TestFrameTimesDoNotDrift(t *testing.T) {
	times := frameTimes(1260, 24)
	if sum(times) != 5250 || slices.Min(times) != 4 || slices.Max(times) != 5 {
		t.Errorf("sum %d min %d max %d", sum(times), slices.Min(times), slices.Max(times))
	}
}

// TestThinKeepsFastFrames checks a still scene, a slow fade, and fast changes.
func TestThinKeepsFastFrames(t *testing.T) {
	frames := make([]Frame, 30)
	for i := range 10 {
		frames[10+i] = fill(float64(i), float64(i), float64(i))
		frames[20+i] = fill(float64(i*20+30), 0, 0)
	}
	if got, want := thin(frames, 3), []int{0, 14, 18, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := thin(frames[:10], 0); !slices.Equal(got, []int{0}) {
		t.Errorf("still scene: %v", got)
	}
}

// TestGIFShowsTheSameFrames decodes a GIF and compares each LED.
func TestGIFShowsTheSameFrames(t *testing.T) {
	frames := []Frame{fill(10, 20, 30), fill(10, 20, 30), fill(10, 20, 30), fill(200, 0, 0)}
	frames[2][5*Width+7] = [3]float64{255, 255, 255}
	palette := makePalette(frames)
	data, err := encodeGIF(toIndexes(frames, palette), []int{4, 4, 5, 6}, palette)
	if err != nil {
		t.Fatal(err)
	}
	got, times := play(t, data)
	if !slices.Equal(times, []int{8, 5, 6}) {
		t.Fatalf("times %v", times)
	}
	for i, want := range []Frame{frames[0], frames[2], frames[3]} {
		for led, v := range want {
			c := got[i].RGBAAt(led%Width, led/Width)
			if [3]uint8{c.R, c.G, c.B} != toRGB(v) || c.A != 255 {
				t.Fatalf("frame %d LED %d is %v, want %v", i, led, c, v)
			}
		}
	}
}

// TestPaletteFitsManyColors checks the largest and the mean error with more colors than the palette has.
func TestPaletteFitsManyColors(t *testing.T) {
	frames := make([]Frame, 20)
	for i := range frames {
		for led := range frames[i] {
			frames[i][led] = [3]float64{float64(led % 256), float64(i * 12), 128}
		}
	}
	palette := makePalette(frames)
	if len(palette) != 256 {
		t.Fatalf("%d colors", len(palette))
	}
	var worst, total float64
	for i, row := range toIndexes(frames, palette) {
		for led, index := range row {
			if index == unchanged {
				t.Fatal("a color uses the transparent index")
			}
			r, g, _, _ := palette[index].RGBA()
			d := math.Abs(float64(r>>8)-frames[i][led][0]) + math.Abs(float64(g>>8)-frames[i][led][1])
			worst, total = max(worst, d), total+d
		}
	}
	if mean := total / float64(len(frames)*Width*Height); mean > 10 || worst > 40 {
		t.Errorf("mean error %.1f, worst %.1f", mean, worst)
	}
}

// TestPaletteKeepsRareColorsNextToCommonOnes checks a red video with some lava. Most
// LEDs are shades of red with no green, and the orange ones still need many colors.
func TestPaletteKeepsRareColorsNextToCommonOnes(t *testing.T) {
	frames := make([]Frame, 40)
	for i := range frames {
		for led := range frames[i] {
			frames[i][led] = [3]float64{float64(200 + (i*7+led)%56), 0, float64(led / 8 % 8)}
			if led%4 == 0 {
				frames[i][led] = [3]float64{255, float64((i*5 + led) % 200), 0}
			}
		}
	}
	palette := makePalette(frames)
	worst := 0.0
	for i, row := range toIndexes(frames, palette) {
		for led, index := range row {
			r, g, _, _ := palette[index].RGBA()
			worst = max(worst, math.Abs(float64(r>>8)-frames[i][led][0])+math.Abs(float64(g>>8)-frames[i][led][1]))
		}
	}
	if worst > 12 {
		t.Errorf("a color is wrong by %.0f", worst)
	}
}

// noise returns frames that are different in every LED.
func noise(count int) []Frame {
	random := rand.New(rand.NewPCG(1, 2))
	frames := make([]Frame, count)
	for i := range frames {
		for led := range frames[i] {
			frames[i][led] = [3]float64{random.Float64() * 255, random.Float64() * 255, random.Float64() * 255}
		}
	}
	return frames
}

// TestPartsFitTheMemoryAndKeepAllFrames plays all parts, one after the other.
func TestPartsFitTheMemoryAndKeepAllFrames(t *testing.T) {
	frames := append(noise(150), make([]Frame, 100)...)
	palette := makePalette(frames)
	indexes, times := toIndexes(frames, palette), frameTimes(len(frames), 24)
	parts, ends, err := encodeParts(indexes, times, palette)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) < 3 || len(parts) > 5 || len(ends) != len(parts) || ends[len(ends)-1] != 250 {
		t.Fatalf("%d parts, ends %v", len(parts), ends)
	}
	start := 0
	for i, data := range parts {
		if len(data) > 16300 || i < len(parts)-1 && len(data) < 15500 {
			t.Errorf("part %d has %d bytes", i, len(data))
		}
		shown, delays := play(t, data)
		if sum(delays) != sum(times[start:ends[i]])+50 {
			t.Errorf("part %d takes %d, want %d", i, sum(delays), sum(times[start:ends[i]])+50)
		}
		for n := range min(len(shown), 150-start) {
			r, g, b, _ := palette[indexes[start+n][77]].RGBA()
			if c := shown[n].RGBAAt(77%Width, 77/Width); uint32(c.R) != r>>8 || uint32(c.G) != g>>8 || uint32(c.B) != b>>8 {
				t.Fatalf("part %d frame %d is %v", i, n, c)
			}
		}
		start = ends[i]
	}
}

// TestVideoFitsTheSize checks that a clip loses frames in fast scenes last, keeps its time, and has a limit.
func TestVideoFitsTheSize(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 8))
	run := func(_ context.Context, out io.Writer, _ string, _ ...string) error {
		raw := make([]byte, rawFrame)
		for i := range 480 {
			for at := range raw {
				if i >= 240 {
					raw[at] = byte(random.IntN(256))
				} else {
					raw[at] = byte(100 + at%50 + random.IntN(2+i/60))
				}
			}
			out.Write(raw)
		}
		return nil
	}
	o := VideoOptions{FPS: 24, Gamma: 1.1, Size: 1 << 20, Shots: WholeVideo(1)}
	full, err := Video(context.Background(), run, "x.mp4", o)
	if err != nil {
		t.Fatal(err)
	}
	o.Size = full.Size / 2
	small, err := Video(context.Background(), run, "x.mp4", o)
	if err != nil {
		t.Fatal(err)
	}
	if small.Size > o.Size || small.Size < o.Size*7/10 || small.Frames >= full.Frames {
		t.Errorf("size %d of %d, %d of %d frames", small.Size, o.Size, small.Frames, full.Frames)
	}
	for _, clip := range []Clip{full, small} {
		size := 0
		for _, data := range clip.GIFs {
			size += (len(data) + 4095) / 4096 * 4096
		}
		if clip.Ends[len(clip.Ends)-1] != 20000 || clip.Size != size {
			t.Errorf("ends %v size %d, want %d", clip.Ends, clip.Size, size)
		}
	}
	o.Size = 1
	if _, err := Video(context.Background(), run, "x.mp4", o); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("got %v", err)
	}
}

// TestVideoJoinsShots uses a fake ffmpeg and checks the clip and its app.
func TestVideoJoinsShots(t *testing.T) {
	var filters []string
	run := func(_ context.Context, out io.Writer, name string, args ...string) error {
		filters = append(filters, args[slices.Index(args, "-vf")+1])
		raw := rawVideo(0, 0, Width*cell, Height*cell, 255, 0, 0)
		if len(filters) == 2 {
			raw = rawVideo(0, 0, Width*cell, Height*cell, 0, 0, 255)
		}
		for range 24 {
			out.Write(raw)
		}
		return nil
	}
	o := VideoOptions{FPS: 24, Gamma: 1.1, Size: 1 << 20, Shots: []Shot{{0, 24, 0.5, 0.5, 0.5}, {48, 72, 1, 0.5, 0.5}}}
	clip, err := Video(context.Background(), run, "x.mp4", o)
	if err != nil {
		t.Fatal(err)
	}
	if clip.Frames != 2 || !slices.Equal(clip.Ends, []int{2000}) || clip.Size != 4096 {
		t.Fatalf("frames %d ends %v size %d", clip.Frames, clip.Ends, clip.Size)
	}
	if !strings.Contains(filters[1], "between(n,48,71)") {
		t.Errorf("filter %s", filters[1])
	}
	shown, delays := play(t, clip.GIFs[0])
	if len(shown) != 2 || !slices.Equal(delays, []int{100, 150}) {
		t.Fatalf("%d frames, times %v", len(shown), delays)
	}
	if shown[0].RGBAAt(9, 4).R != 255 || shown[1].RGBAAt(9, 4).B != 255 || shown[1].RGBAAt(9, 4).R != 0 {
		t.Error("wrong colors")
	}
	script, err := clip.Script("cat")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# @name    cat\n", "cat-0 to cat-0", "self.ends=[2000]", `"cat-"+str(i)`, "A clip of 2 seconds"} {
		if !strings.Contains(script, want) {
			t.Errorf("the script has no %q", want)
		}
	}
}

// TestVideoErrors checks a failed ffmpeg and a shot after the end of the video.
func TestVideoErrors(t *testing.T) {
	broken := errors.New("broken")
	for _, want := range []error{broken, nil} {
		run := func(context.Context, io.Writer, string, ...string) error { return want }
		_, err := Video(context.Background(), run, "x.mp4", VideoOptions{FPS: 24, Gamma: 1, Size: 1 << 20, Shots: WholeVideo(1)})
		if err == nil || want != nil && !errors.Is(err, want) || want == nil && !strings.Contains(err.Error(), "no frames") {
			t.Errorf("got %v", err)
		}
	}
}

// ffmpeg makes a test file with the real ffmpeg, or skips the test if it is not installed.
func ffmpeg(t *testing.T, name string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	path := filepath.Join(t.TempDir(), name)
	args = append([]string{"-nostdin", "-v", "error", "-f", "lavfi", "-i"}, append(args, path)...)
	if err := SystemExec(context.Background(), io.Discard, "ffmpeg", args...); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestReadShotWithRealFFmpeg checks the crop, the frame range, and the limits of the frame.
func TestReadShotWithRealFFmpeg(t *testing.T) {
	path := ffmpeg(t, "a.mp4", "color=black:s=640x320:r=24:d=1", "-vf",
		"drawbox=x=480:y=80:w=80:h=40:color=red:t=fill:enable='gte(n,10)'")
	frames, err := readShot(context.Background(), SystemExec, path, 24, Shot{8, 20, 0.125, 0.8125, 0.3125})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 12 || frames[1][4*Width+16][0] > 0.05 || frames[2][4*Width+16][0] < 0.6 || frames[2][4*Width+1][0] > 0.05 {
		t.Errorf("%d frames, before %v, after %v", len(frames), frames[1][4*Width+16], frames[2][4*Width+16])
	}
	for _, corner := range []float64{0, 1} {
		if got, err := readShot(context.Background(), SystemExec, path, 24, Shot{0, 24, 0.4, corner, corner}); err != nil || len(got) != 24 {
			t.Errorf("corner %v: %d frames, %v", corner, len(got), err)
		}
	}
	if _, err := readShot(context.Background(), SystemExec, path+"x", 24, Shot{0, 24, 1, 0.5, 0.5}); err == nil || !strings.Contains(err.Error(), "No such file") {
		t.Errorf("got %v", err)
	}
}
