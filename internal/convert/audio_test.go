package convert

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// tone returns one second of a note with overtones, like an instrument.
func tone(pitch int) []float64 {
	out := make([]float64, rate)
	for i := range out {
		for overtone := 1.0; overtone <= 3; overtone++ {
			out[i] += 0.3 / overtone * math.Sin(2*math.Pi*hertz(pitch)*overtone*float64(i)/rate)
		}
	}
	return out
}

// share returns the part of a list that has a value.
func share(list []int, value int) float64 {
	count := 0
	for _, v := range list {
		if v == value {
			count++
		}
	}
	return float64(count) / float64(len(list))
}

// TestTranscribeFollowsNotesAndPauses checks three notes with a pause between them.
func TestTranscribeFollowsNotesAndPauses(t *testing.T) {
	line, _ := transcribe(slices.Concat(tone(67), tone(72), make([]float64, rate), tone(64)))
	for i, want := range []int{67, 72, pause, 64} {
		if part := line[i*second+3 : (i+1)*second-3]; share(part, want) < 0.9 {
			t.Errorf("second %d is %v, want %d", i, part, want)
		}
	}
}

// TestTranscribeSilence checks that a silent file gives no notes.
func TestTranscribeSilence(t *testing.T) {
	if line, _ := transcribe(make([]float64, 2*rate)); share(line, pause) != 1 {
		t.Errorf("got %v", line)
	}
}

// addNoise adds loud noise to a part of a sound.
func addNoise(sound []float64, from, to int) {
	random := rand.New(rand.NewPCG(1, 2))
	for i := from; i < to; i++ {
		sound[i] += random.NormFloat64() * 0.5
	}
}

// TestNoiseIsSilent checks loud noise without music.
func TestNoiseIsSilent(t *testing.T) {
	sound := make([]float64, 3*rate)
	addNoise(sound, 0, len(sound))
	if line, _ := transcribe(sound); share(line, pause) < 0.9 {
		t.Errorf("got %v", line)
	}
}

// TestEffectsDoNotCutANote adds four short, loud effects to a long note.
func TestEffectsDoNotCutANote(t *testing.T) {
	sound := slices.Concat(tone(67), tone(67), tone(67), tone(67))
	for i := range 4 {
		addNoise(sound, i*rate+rate/3, i*rate+rate/3+rate/8)
	}
	line, hits := transcribe(sound)
	if share(line[2:len(line)-2], 67) != 1 {
		t.Errorf("got %v", line)
	}
	if longest := slices.MaxFunc(toNotes(line, hits), func(a, b note) int { return a.steps - b.steps }); longest.steps < second {
		t.Errorf("the longest note has %d steps", longest.steps)
	}
}

// TestJoinShort checks short notes and pauses, and the start of the list.
func TestJoinShort(t *testing.T) {
	long := func(pitch int) []int { return slices.Repeat([]int{pitch}, 20) }
	got := joinShort(slices.Concat([]int{60}, long(67), []int{70, 70}, long(67), make([]int, 14), long(72), make([]int, 15), long(72)))
	want := slices.Concat([]int{60}, slices.Repeat([]int{67}, 56), long(72), make([]int, 15), long(72))
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// TestHitOnTheSameNoteIsHeard checks the short pause before a new hit.
func TestHitOnTheSameNoteIsHeard(t *testing.T) {
	line, hits := slices.Repeat([]int{67}, 8), make([]bool, 8)
	hits[4] = true
	if got := toNotes(line, hits); !slices.Equal(got, Melody{{67, 3}, {pause, 1}, {67, 4}}) {
		t.Errorf("got %v", got)
	}
}

// TestFFT compares the fast transform with the definition.
func TestFFT(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	x := make([]complex128, 64)
	for i := range x {
		x[i] = complex(random.Float64(), random.Float64())
	}
	got := slices.Clone(x)
	fft(got)
	for k := range got {
		var want complex128
		for i, v := range x {
			want += v * cmplx.Rect(1, -2*math.Pi*float64(k*i)/64)
		}
		if cmplx.Abs(got[k]-want) > 1e-9 {
			t.Fatalf("bin %d is %v, want %v", k, got[k], want)
		}
	}
}

// TestMedianFilter compares the filter with a sort of each window, also when the window is larger than the list.
func TestMedianFilter(t *testing.T) {
	x := []float64{5, 1, 4, 4, 9, 2, 6}
	for _, size := range []int{1, 3, 5, 9, 31} {
		mirrored := slices.Clone(x)
		slices.Reverse(mirrored)
		wide := slices.Repeat(slices.Concat(x, mirrored), 5)
		got := medianFilter(x, size)
		for i := range x {
			at := 28 + i
			window := slices.Clone(wide[at-size/2 : at+size/2+1])
			slices.Sort(window)
			if got[i] != window[size/2] {
				t.Errorf("size %d at %d: got %v, want %v", size, i, got[i], window[size/2])
			}
		}
	}
}

// TestNoteText checks octaves, sharps, pauses and lengths.
func TestNoteText(t *testing.T) {
	for want, n := range map[string]note{"c4": {60, 1}, "8c#,16c#": {73, 6}, "1f#6": {90, 32}, "16p": {pause, 2}, "1a,1a,a": {81, 65}} {
		if n.text() != want {
			t.Errorf("%v: got %s, want %s", n, n.text(), want)
		}
	}
}

// TestTunesFitTheClock checks the text of each tune against the RTTTL rules, and that no time gets lost.
func TestTunesFitTheClock(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6))
	var m Melody
	total := 0
	for range 600 {
		n := note{lowNote + random.IntN(highNote-lowNote+1), 1 + random.IntN(1+random.IntN(200))}
		m, total = append(m, n), total+n.steps
	}
	word := regexp.MustCompile(`^(1|2|4|8|16)?([a-g]#?[4-7]?|p)$`)
	now := 0
	for _, tune := range m.Tunes() {
		if tune.Start != now*stepMS || len(tune.RTTTL) > 512 {
			t.Fatalf("start %d, want %d; %d characters", tune.Start, now*stepMS, len(tune.RTTTL))
		}
		notes, ok := strings.CutPrefix(tune.RTTTL, "x:d=32,o=5,b=150:")
		if !ok {
			t.Fatalf("tune %s", tune.RTTTL)
		}
		for text := range strings.SplitSeq(notes, ",") {
			part := word.FindStringSubmatch(text)
			if part == nil {
				t.Fatalf("note %q", text)
			}
			length := 32
			if part[1] != "" {
				length, _ = strconv.Atoi(part[1])
			}
			now += 32 / length
		}
	}
	if now != total {
		t.Errorf("%d steps, want %d", now, total)
	}
}

// TestSetTunes replaces tunes two times, and refuses another script.
func TestSetTunes(t *testing.T) {
	script, err := Clip{Ends: []int{1000}}.Script("cat")
	if err != nil {
		t.Fatal(err)
	}
	for _, tunes := range [][]Tune{{{0, "x:b=9:c#"}}, {{0, "x:b=9:d"}, {4000, "x:b=9:e"}}} {
		if script, err = SetTunes(script, tunes); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(script, "self.cues=[0,4000]\n") || !strings.Contains(script, "[\n      \"x:b=9:d\",\n      \"x:b=9:e\"\n    ]\n") || strings.Contains(script, "c#") {
		t.Errorf("script:\n%s", script)
	}
	if _, err := SetTunes("return 1", nil); err == nil {
		t.Error("no error for a script without tables")
	}
}

// TestWAV checks the header and the length of the preview.
func TestWAV(t *testing.T) {
	data := Melody{{69, 20}, {pause, 20}}.WAV()
	if len(data) != 44+2*2*rate || string(data[:4]) != "RIFF" || string(data[36:40]) != "data" ||
		binary.LittleEndian.Uint32(data[4:]) != uint32(len(data)-8) || binary.LittleEndian.Uint32(data[24:]) != rate {
		t.Errorf("%d bytes, header %q", len(data), data[:44])
	}
	loud := func(part []byte) bool { return slices.Max(part) > 0 }
	if !loud(data[44:44+2*rate]) || loud(data[44+2*rate:]) {
		t.Error("the note or the pause is wrong")
	}
}

// TestAudioWithRealFFmpeg reads a tone from a file, and only the time of one shot. The result is one octave higher.
func TestAudioWithRealFFmpeg(t *testing.T) {
	path := ffmpeg(t, "a.wav", "aevalsrc='0.4*sin(2*PI*if(lt(t,1),392,523.25)*t)':d=2:s=44100")
	all, err := Audio(context.Background(), SystemExec, path, 24, nil)
	if err != nil {
		t.Fatal(err)
	}
	late, err := Audio(context.Background(), SystemExec, path, 24, []Shot{{30, 48, 1, 0.5, 0.5}})
	if err != nil {
		t.Fatal(err)
	}
	if longest := slices.MaxFunc(late, func(a, b note) int { return a.steps - b.steps }); longest.pitch != 84 || longest.steps < 12 {
		t.Errorf("shot: %v", late)
	}
	pitches := map[int]int{}
	for _, n := range all {
		pitches[n.pitch] += n.steps
	}
	if pitches[79] < 16 || pitches[84] < 16 {
		t.Errorf("full file: %v", all)
	}
	if _, err := Audio(context.Background(), SystemExec, path, 24, []Shot{{100, 200, 1, 0.5, 0.5}}); err == nil || !strings.Contains(err.Error(), "no audio") {
		t.Errorf("got %v", err)
	}
	if err := SystemExec(context.Background(), io.Discard, "ffmpeg", "-i", path+"x"); err == nil {
		t.Error("no error for a missing file")
	}
}
