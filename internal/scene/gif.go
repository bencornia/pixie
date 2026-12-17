package scene

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"strings"
)

// commentPrefix marks the GIF comment that holds a saved scene.
const commentPrefix = "pixie-scene:"

// Encode renders the scene and returns a looping GIF with the scene saved in a comment block.
func (s Scene) Encode() ([]byte, error) {
	frames, err := s.Frames()
	if err != nil {
		return nil, err
	}
	meta, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	data, err := EncodeFrames(frames, s.DelayMS)
	if err != nil {
		return nil, err
	}
	return insertComment(data, commentPrefix+string(meta)), nil
}

// EncodeFrames writes frames as a looping GIF with one global palette and the given frame delay.
func EncodeFrames(frames []*image.Paletted, delayMS int) ([]byte, error) {
	if len(frames) == 0 {
		return nil, errors.New("no frames to encode")
	}
	g := &gif.GIF{
		Config: image.Config{ColorModel: frames[0].Palette, Width: Width, Height: Height},
	}
	for _, f := range frames {
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, max(1, delayMS/10))
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// insertComment adds a GIF comment extension just before the trailer byte.
func insertComment(data []byte, comment string) []byte {
	ext := []byte{0x21, 0xFE}
	for rest := []byte(comment); len(rest) > 0; {
		n := min(255, len(rest))
		ext = append(ext, byte(n))
		ext = append(ext, rest[:n]...)
		rest = rest[n:]
	}
	ext = append(ext, 0)
	out := make([]byte, 0, len(data)+len(ext))
	out = append(out, data[:len(data)-1]...)
	out = append(out, ext...)
	return append(out, data[len(data)-1])
}

// Comments walks the GIF block structure and returns the text of every comment extension.
func Comments(data []byte) ([]string, error) {
	if len(data) < 13 || !bytes.HasPrefix(data, []byte("GIF8")) {
		return nil, errors.New("not a GIF file")
	}
	i := 13
	if data[10]&0x80 != 0 {
		i += 3 << ((data[10] & 7) + 1)
	}
	readBlocks := func() ([]byte, error) {
		var out []byte
		for {
			if i >= len(data) {
				return nil, errors.New("truncated GIF")
			}
			n := int(data[i])
			i++
			if n == 0 {
				return out, nil
			}
			if i+n > len(data) {
				return nil, errors.New("truncated GIF")
			}
			out = append(out, data[i:i+n]...)
			i += n
		}
	}
	var comments []string
	for i < len(data) {
		switch data[i] {
		case 0x3B:
			return comments, nil
		case 0x21:
			if i+1 >= len(data) {
				return nil, errors.New("truncated GIF")
			}
			label := data[i+1]
			i += 2
			body, err := readBlocks()
			if err != nil {
				return nil, err
			}
			if label == 0xFE {
				comments = append(comments, string(body))
			}
		case 0x2C:
			if i+10 > len(data) {
				return nil, errors.New("truncated GIF")
			}
			packed := data[i+9]
			i += 10
			if packed&0x80 != 0 {
				i += 3 << ((packed & 7) + 1)
			}
			i++
			if _, err := readBlocks(); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("bad GIF block 0x%02x at offset %d", data[i], i)
		}
	}
	return nil, errors.New("GIF has no trailer")
}

// Saved returns the scene saved in a GIF made by pixie, and false if the GIF has none.
func Saved(data []byte) (Scene, bool, error) {
	comments, err := Comments(data)
	if err != nil {
		return Scene{}, false, err
	}
	for _, c := range comments {
		if meta, ok := strings.CutPrefix(c, commentPrefix); ok {
			var s Scene
			if err := json.Unmarshal([]byte(meta), &s); err != nil {
				return Scene{}, false, fmt.Errorf("read saved scene: %w", err)
			}
			return s, true, nil
		}
	}
	return Scene{}, false, nil
}

// WithIntro returns a GIF that first scrolls text across the screen and then
// plays the frames of an existing GIF unchanged.
func WithIntro(data []byte, text string, delayMS int) ([]byte, error) {
	orig, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if orig.Config.Width != Width || orig.Config.Height != Height {
		return nil, fmt.Errorf("the GIF is %dx%d; the clock needs %dx%d", orig.Config.Width, orig.Config.Height, Width, Height)
	}
	intro, err := Scene{Template: text, DelayMS: delayMS}.Frames()
	if err != nil {
		return nil, err
	}
	g := &gif.GIF{
		Config:    image.Config{ColorModel: Palette(), Width: Width, Height: Height},
		LoopCount: orig.LoopCount,
	}
	for _, f := range intro {
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, max(1, delayMS/10))
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	g.Image = append(g.Image, orig.Image...)
	g.Delay = append(g.Delay, orig.Delay...)
	g.Disposal = append(g.Disposal, orig.Disposal...)
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
