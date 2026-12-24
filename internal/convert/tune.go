package convert

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"regexp"
	"strconv"
	"strings"
)

// Melody is a list of notes that play one after the other.
type Melody []note

// Tune is a melody in RTTTL, the text format of the clock.
type Tune struct {
	// Start is the time of the first note in ms.
	Start int
	RTTTL string
}

// names are the RTTTL names of the 12 notes in an octave.
var names = [12]string{"c", "c#", "d", "d#", "e", "f", "f#", "g", "g#", "a", "a#", "b"}

// text returns a note in RTTTL. It uses a sum of simple lengths, with 32nd notes and octave 5 as the default.
func (n note) text() string {
	name := "p"
	if n.pitch != pause {
		name = names[n.pitch%12]
		if octave := n.pitch/12 - 1; octave != 5 {
			name += strconv.Itoa(octave)
		}
	}
	var out []string
	for steps := n.steps; steps > 0; {
		length := min(1<<(bits.Len(uint(steps))-1), 32)
		word := name
		if length > 1 {
			word = strconv.Itoa(32/length) + name
		}
		out = append(out, word)
		steps -= length
	}
	return strings.Join(out, ",")
}

// Tunes splits the melody into tunes that fit the limit of the clock, 512
// characters. The tunes are short, so the sound stays together with the picture.
func (m Melody) Tunes() []Tune {
	const (
		maxSteps = 80
		maxChars = 500
	)
	head := fmt.Sprintf("x:d=32,o=5,b=%d:", 240000/32/stepMS)
	var tunes []Tune
	text, start, steps := "", 0, 0
	for _, n := range m {
		for rest := n.steps; rest > 0; rest -= maxSteps {
			part := note{n.pitch, min(rest, maxSteps)}
			word := part.text()
			if text != "" && (steps+part.steps > maxSteps || len(head)+len(text)+1+len(word) > maxChars) {
				tunes = append(tunes, Tune{start * stepMS, head + text})
				text, start, steps = "", start+steps, 0
			}
			if text != "" {
				text += ","
			}
			text += word
			steps += part.steps
		}
	}
	if text != "" {
		tunes = append(tunes, Tune{start * stepMS, head + text})
	}
	return tunes
}

// WAV returns a sound file that simulates the buzzer.
func (m Melody) WAV() []byte {
	var samples []int16
	phase := 0.0
	for _, n := range m {
		for range n.steps * hop {
			if n.pitch == pause {
				samples = append(samples, 0)
				continue
			}
			phase += hertz(n.pitch) / rate
			samples = append(samples, int16(math.Tanh(4*math.Sin(2*math.Pi*phase))*8000))
		}
	}
	size := uint32(len(samples) * 2)
	var out bytes.Buffer
	for _, v := range []any{
		[]byte("RIFF"), 36 + size, []byte("WAVEfmt "), uint32(16), uint16(1), uint16(1),
		uint32(rate), uint32(rate * 2), uint16(2), uint16(16), []byte("data"), size, samples,
	} {
		binary.Write(&out, binary.LittleEndian, v)
	}
	return out.Bytes()
}

var (
	// cuesRe and tunesRe find the tables that SetTunes replaces.
	cuesRe  = regexp.MustCompile(`self\.cues=\[[^\]]*\]`)
	tunesRe = regexp.MustCompile(`self\.tunes=\[[^\]]*\]`)
)

// SetTunes replaces the tunes in an app that pixie convert video made.
func SetTunes(script string, tunes []Tune) (string, error) {
	if len(cuesRe.FindAllString(script, -1)) != 1 || len(tunesRe.FindAllString(script, -1)) != 1 {
		return "", fmt.Errorf("the app must have one self.cues=[...] and one self.tunes=[...]")
	}
	cues, rows := make([]string, len(tunes)), make([]string, len(tunes))
	for i, t := range tunes {
		cues[i] = strconv.Itoa(t.Start)
		rows[i] = "\n      " + strconv.Quote(t.RTTTL)
	}
	script = cuesRe.ReplaceAllLiteralString(script, "self.cues=["+strings.Join(cues, ",")+"]")
	return tunesRe.ReplaceAllLiteralString(script, "self.tunes=["+strings.Join(rows, ",")+"\n    ]"), nil
}
