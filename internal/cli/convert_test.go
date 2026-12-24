package cli

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bencornia/pixie/internal/device/devicetest"
)

// fakeFFmpeg returns a video of the given length with a different pattern in each frame, or one second of a 440 Hz tone.
func fakeFFmpeg(frames int) func(context.Context, io.Writer, string, ...string) error {
	return func(_ context.Context, out io.Writer, name string, args ...string) error {
		if name != "ffmpeg" {
			return errors.New("unexpected program " + name)
		}
		if slices.Contains(args, "-vf") {
			raw := make([]byte, 32*8*64*3)
			for i := range frames {
				for at := range raw {
					raw[at] = byte((at/24 + 1) * (at/6144 + 1) * (i + 3) * 7919 >> 4)
				}
				if _, err := out.Write(raw); err != nil {
					return err
				}
			}
			return nil
		}
		tone := make([]float32, 20000)
		for i := range tone {
			tone[i] = float32(0.4 * math.Sin(2*math.Pi*440*float64(i)/20000))
		}
		return binary.Write(out, binary.LittleEndian, tone)
	}
}

// list returns the names of the files in a folder.
func list(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

// TestConvertThenDeploy converts a video, adds tunes, and installs the result on a clock.
func TestConvertThenDeploy(t *testing.T) {
	app, out, _ := testApp(t, "")
	app.Exec = fakeFFmpeg(120)
	dir := filepath.Join(t.TempDir(), "clip")
	if err := run(app, "convert", "video", "My cat.mp4", "--name", "cat", "--out", dir); err != nil {
		t.Fatal(err)
	}
	if got := list(t, dir); got != "cat-0.gif cat-1.gif cat-2.gif cat.ax" {
		t.Errorf("files %s", got)
	}
	script := filepath.Join(dir, "cat.ax")
	if !strings.Contains(out.String(), "5.0 s, 24.0 frames per second on average") || !strings.Contains(out.String(), "pixie app deploy "+script+" --icon "+dir) {
		t.Errorf("output:\n%s", out)
	}
	if err := run(app, "convert", "audio", "My cat.mp4", "--app", script, "--preview", filepath.Join(dir, "cat.wav")); err != nil {
		t.Fatal(err)
	}
	f := devicetest.NewNG()
	defer f.Close()
	if err := run(app, "app", "deploy", script, "--icon", dir, "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	if len(f.Files) != 3 || !strings.HasPrefix(string(f.Files["/ICONS/cat-2.gif"]), "GIF89a") {
		t.Errorf("%d files on the clock", len(f.Files))
	}
	if s := f.Scripts["cat"]; !strings.Contains(s, ",5000]") || !strings.Contains(s, "self.cues=[0]") || !strings.Contains(s, "x:d=32,o=5,b=150:") {
		t.Errorf("script:\n%s", s)
	}
}

// TestConvertVideoReplacesOnlyItsOwnFiles checks --force, and that other files stay.
func TestConvertVideoReplacesOnlyItsOwnFiles(t *testing.T) {
	app, _, _ := testApp(t, "")
	app.Exec = fakeFFmpeg(120)
	dir := t.TempDir()
	for _, name := range []string{"cat-big.gif", "cat-1.gif.txt", "notes.txt", "dog-7.gif"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(app, "convert", "video", "cat.mp4", "--out", dir); err != nil {
		t.Fatal(err)
	}
	app.Exec = fakeFFmpeg(24)
	if err := run(app, "convert", "video", "cat.mp4", "--out", dir); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("got %v", err)
	}
	if err := run(app, "convert", "video", "cat.mp4", "--out", dir, "--force"); err != nil {
		t.Fatal(err)
	}
	if got := list(t, dir); got != "cat-0.gif cat-1.gif.txt cat-big.gif cat.ax dog-7.gif notes.txt" {
		t.Errorf("files %s", got)
	}
	app.Exec = func(context.Context, io.Writer, string, ...string) error { return errors.New("bad video") }
	if err := run(app, "convert", "video", "cat.mp4", "--out", dir, "--force"); err == nil || !strings.Contains(list(t, dir), "cat-0.gif") {
		t.Errorf("a failed conversion removed the old clip: %v", err)
	}
}

// TestConvertAudioPrintsTunes checks the output without an app.
func TestConvertAudioPrintsTunes(t *testing.T) {
	app, out, _ := testApp(t, "")
	app.Exec = fakeFFmpeg(0)
	if err := run(app, "convert", "audio", "a.wav"); err != nil || !strings.HasPrefix(out.String(), "0 x:d=32,o=5,b=150:") || !strings.Contains(out.String(), "a\n") {
		t.Errorf("err=%v output:\n%s", err, out)
	}
}

// TestConvertErrors checks wrong input, and that no wrong input writes a file.
func TestConvertErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	shots := writeFile(t, "shots.txt", "0 10 2 0.5 0.5")
	script := writeFile(t, "other.ax", "return 1")
	for want, args := range map[string][]string{
		"not an app name":                {"video", "My cat.mp4"},
		"--fps must be from 1 to 40":     {"video", "a.mp4", "--fps", "60"},
		"--crop must be":                 {"video", "a.mp4", "--crop", "0"},
		"--size must be":                 {"video", "a.mp4", "--size", "3"},
		"line 1: height":                 {"video", "a.mp4", "--shots", shots},
		"none of the others can be":      {"video", "a.mp4", "--shots", shots, "--crop", "1"},
		"--fps must be more":             {"audio", "a.mp4", "--fps", "0"},
		"other.ax: the app must have":    {"audio", "a.mp4", "--app", script},
		"missing.ax: no such file":       {"audio", "a.mp4", "--app", "missing.ax"},
		"missing.txt: no such file or d": {"audio", "a.mp4", "--shots", "missing.txt"},
	} {
		app, _, _ := testApp(t, "")
		app.Exec = fakeFFmpeg(24)
		if err := run(app, append([]string{"convert"}, args...)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: got %v, want %q", args, err, want)
		}
	}
	if got := list(t, "."); got != "" {
		t.Errorf("wrote %s", got)
	}
	app, _, _ := testApp(t, "")
	app.LookPath = func(string) (string, error) { return "", errors.New("missing") }
	if err := run(app, "convert", "video", "a.mp4"); err == nil || !strings.Contains(err.Error(), "ffmpeg is not installed") {
		t.Errorf("got %v", err)
	}
}

// TestAppDeployRefusesFolderWithoutIcons checks the error before anything goes to the clock.
func TestAppDeployRefusesFolderWithoutIcons(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	app, _, _ := testApp(t, "")
	err := run(app, "app", "deploy", writeFile(t, "x.ax", "return 1"), "--icon", t.TempDir(), "--ip", f.Host())
	if err == nil || !strings.Contains(err.Error(), "no GIF or JPEG") || len(f.Scripts) != 0 {
		t.Errorf("err=%v scripts=%v", err, f.Scripts)
	}
}
