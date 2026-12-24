package convert

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"math/bits"
	"math/cmplx"
	"slices"
)

const (
	// rate is the number of audio samples for each second.
	rate = 20000
	// stepMS is the length of the shortest note.
	stepMS = 50
	hop    = rate * stepMS / 1000
	// second is the number of steps in one second.
	second = 1000 / stepMS
	// lowNote and highNote are the MIDI notes that sound good on the buzzer.
	lowNote  = 60
	highNote = 90
	// pause is the note value for silence.
	pause = 0
	// fineWindow finds the rhythm, and wideWindow finds the pitch.
	fineWindow = 1024
	wideWindow = 4096
)

// note is a MIDI note, or a pause, and its length in steps.
type note struct {
	pitch, steps int
}

// Audio follows the strongest melody in the audio of a file. The buzzer plays
// one tone at a time, so the result has no voices and no chords. It is one octave
// higher than the original, because the buzzer is weak at low notes. With shots, it uses only the time of these shots.
func Audio(ctx context.Context, run Exec, path string, fps float64, shots []Shot) (Melody, error) {
	var raw bytes.Buffer
	err := run(ctx, &raw, "ffmpeg", "-nostdin", "-v", "error", "-i", path, "-vn", "-ac", "1",
		"-ar", "20000", "-f", "f32le", "-")
	if err != nil {
		return nil, err
	}
	all := make([]float64, raw.Len()/4)
	for i := range all {
		all[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw.Bytes()[i*4:])))
	}
	sound := all
	if shots != nil {
		sound = nil
		for _, s := range shots {
			start := min(int(float64(s.Start)*rate/fps), len(all))
			end := min(int(float64(s.End)*rate/fps), len(all))
			sound = append(sound, all[start:end]...)
		}
	}
	if len(sound) < hop {
		return nil, errors.New("the file has no audio in this time")
	}
	melody := toNotes(transcribe(sound))
	for i := range melody {
		if melody[i].pitch != pause {
			melody[i].pitch += 12
		}
	}
	return melody, nil
}

// transcribe returns the note of each step, and the steps where a note starts
// again. It follows the music and not the effects: a short, loud effect does not
// cut a note, and long noise becomes a pause.
func transcribe(sound []float64) (line []int, hits []bool) {
	const (
		silent = -100
		quiet  = 32
		weak   = 0.2
		noise  = 0.035
		again  = 2
		apart  = 8
	)
	level := loudness(spectrum(sound, fineWindow))
	strength, tone := tones(spectrum(sound, wideWindow))
	column := make([]float64, len(strength))
	for n := range strength[0] {
		for i := range strength {
			column[i] = strength[i][n]
		}
		for i, v := range medianFilter(column, 5) {
			strength[i][n] = v
		}
	}
	line = followMelody(strength)
	tone = medianFilter(tone, 9)
	top := slices.Max(level)
	present := make([]float64, len(line))
	for i, pitch := range line {
		present[i] = strength[i][pitch-lowNote]
	}
	near := maxFilter(present, second)

	hits = make([]bool, len(line))
	last := 0
	for i := range line {
		if i >= 3 && i-last >= apart && present[i] > again*present[i-3] && present[i] > near[i]/2 {
			hits[i], last = true, i
		}
	}
	for i := range line {
		if level[i] < silent || level[i] <= top-quiet || tone[i] < noise || present[i] < weak*near[i] {
			line[i] = pause
		}
	}
	return joinShort(line), hits
}

// joinShort gives short notes and short pauses to the note before them, because
// they sound like errors.
func joinShort(line []int) []int {
	const (
		shortNote  = 3
		shortPause = 15
	)
	out := slices.Clone(line)
	for start := 0; start < len(line); {
		end := start
		for end < len(line) && line[end] == line[start] {
			end++
		}
		shortest := shortNote
		if line[start] == pause {
			shortest = shortPause
		}
		if start > 0 && end-start < shortest {
			for i := start; i < end; i++ {
				out[i] = out[start-1]
			}
		}
		start = end
	}
	return out
}

// spectrum returns the strength of each frequency, one row for each step.
func spectrum(sound []float64, size int) [][]float64 {
	window := make([]float64, size)
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(size-1))
	}
	rows := make([][]float64, len(sound)/hop)
	buf := make([]complex128, size)
	for i := range rows {
		start := i*hop + hop/2 - size/2
		for j := range buf {
			buf[j] = 0
			if at := start + j; at >= 0 && at < len(sound) {
				buf[j] = complex(sound[at]*window[j], 0)
			}
		}
		fft(buf)
		rows[i] = make([]float64, size/2+1)
		for bin := range rows[i] {
			rows[i][bin] = cmplx.Abs(buf[bin]) / float64(size)
		}
	}
	return rows
}

// fft replaces x with its Fourier transform. The length must be a power of 2.
func fft(x []complex128) {
	n := len(x)
	shift := 64 - bits.Len(uint(n-1))
	for i := range x {
		if j := int(bits.Reverse64(uint64(i)) >> shift); j > i {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size *= 2 {
		turn := cmplx.Rect(1, -2*math.Pi/float64(size))
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := start; k < start+size/2; k++ {
				a, b := x[k], x[k+size/2]*w
				x[k], x[k+size/2] = a+b, a-b
				w *= turn
			}
		}
	}
}

// loudness returns the level between 250 and 4000 Hz in dB, the part of the sound that a buzzer can play.
func loudness(rows [][]float64) []float64 {
	level := make([]float64, len(rows))
	for i, row := range rows {
		sum := 1e-12
		for _, v := range row[250*fineWindow/rate : 4000*fineWindow/rate] {
			sum += v * v
		}
		level[i] = 10 * math.Log10(sum)
	}
	return level
}

// tones returns the strength of each note with its overtones, one row for each
// step. It also returns how much of each step is tone and not noise.
func tones(rows [][]float64) (strength [][]float64, tone []float64) {
	strength = make([][]float64, len(rows))
	tone = make([]float64, len(rows))
	for i, row := range rows {
		level := make([]float64, len(row))
		for bin, v := range row {
			level[bin] = math.Sqrt(v)
		}
		peaks := medianFilter(level, 61)
		for bin := range peaks {
			peaks[bin] = max(level[bin]-1.3*peaks[bin], 0)
		}
		strength[i] = make([]float64, highNote-lowNote+1)
		for n := range strength[i] {
			weight := 1.0
			for overtone := 1; overtone <= 4; overtone++ {
				bin := hertz(lowNote+n) * float64(overtone) * wideWindow / rate
				from, to := int(math.Floor(bin*0.98)), int(math.Ceil(bin*1.02))
				strength[i][n] += weight * slices.Max(peaks[from:to+1])
				weight *= 0.7
			}
		}
		var sum, all float64
		for bin := 250 * wideWindow / rate; bin < 4000*wideWindow/rate; bin++ {
			sum += peaks[bin]
			all += level[bin]
		}
		tone[i] = sum / (all + 1e-9)
	}
	return strength, tone
}

// hertz returns the frequency of a MIDI note.
func hertz(pitch int) float64 {
	return 440 * math.Pow(2, float64(pitch-69)/12)
}

// followMelody finds the strongest path through the notes. A jump to another
// note costs something, so the melody does not jump without a reason (Viterbi).
func followMelody(strength [][]float64) []int {
	const jump, far = 1.5, 0.01
	loudest := make([]float64, len(strength))
	for i, row := range strength {
		loudest[i] = slices.Max(row)
	}
	loudest = maxFilter(loudest, 10)
	notes := highNote - lowNote + 1
	best := make([]float64, notes)
	back := make([][]int, len(strength))
	for i, row := range strength {
		next := make([]float64, notes)
		back[i] = make([]int, notes)
		for n := range next {
			top := math.Inf(-1)
			for from, score := range best {
				if from != n {
					score -= jump + far*math.Abs(float64(from-n))
				}
				if score > top {
					top, back[i][n] = score, from
				}
			}
			next[n] = top + row[n]/(loudest[i]+1e-9)
		}
		best = next
	}
	line := make([]int, len(strength))
	at := slices.Index(best, slices.Max(best))
	for i := len(line) - 1; i >= 0; i-- {
		line[i] = lowNote + at
		at = back[i][at]
	}
	return line
}

// medianFilter returns the median of the size values around each value. At the ends, it mirrors the values.
func medianFilter(x []float64, size int) []float64 {
	at := func(i int) float64 {
		period := 2 * len(x)
		i = ((i % period) + period) % period
		if i >= len(x) {
			i = period - 1 - i
		}
		return x[i]
	}
	half := size / 2
	window := make([]float64, 0, size+1)
	for i := -half; i <= half; i++ {
		window = append(window, at(i))
	}
	slices.Sort(window)
	out := make([]float64, len(x))
	for i := range out {
		out[i] = window[half]
		old, _ := slices.BinarySearch(window, at(i-half))
		window = slices.Delete(window, old, old+1)
		value := at(i + half + 1)
		place, _ := slices.BinarySearch(window, value)
		window = slices.Insert(window, place, value)
	}
	return out
}

// maxFilter returns the largest value within the given distance of each value.
func maxFilter(x []float64, distance int) []float64 {
	out := make([]float64, len(x))
	for i := range out {
		out[i] = slices.Max(x[max(i-distance, 0):min(i+distance+1, len(x))])
	}
	return out
}

// toNotes joins equal steps to notes. A hit on the same note gets a short pause before it, so that you hear it.
func toNotes(line []int, hits []bool) Melody {
	line = slices.Clone(line)
	for i := 2; i < len(line); i++ {
		if hits[i] && line[i] != pause && line[i] == line[i-1] && line[i] == line[i-2] {
			line[i-1] = pause
		}
	}
	var m Melody
	for _, pitch := range line {
		if len(m) > 0 && m[len(m)-1].pitch == pitch {
			m[len(m)-1].steps++
		} else {
			m = append(m, note{pitch, 1})
		}
	}
	return m
}
