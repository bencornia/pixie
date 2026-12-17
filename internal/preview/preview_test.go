package preview

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func twoFrameGIF(t *testing.T, disposal byte) []byte {
	t.Helper()
	pal := color.Palette{color.Black, color.RGBA{255, 0, 16, 255}}
	a := image.NewPaletted(image.Rect(0, 0, 32, 8), pal)
	a.SetColorIndex(0, 0, 1)
	b := image.NewPaletted(image.Rect(1, 0, 2, 1), pal)
	b.SetColorIndex(1, 0, 1)
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{a, b}, Delay: []int{6, 8},
		Disposal: []byte{disposal, gif.DisposalNone},
		Config:   image.Config{ColorModel: pal, Width: 32, Height: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDecodeCompositesPartialFrames(t *testing.T) {
	p, err := Decode(twoFrameGIF(t, gif.DisposalNone), "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Frames) != 2 || len(p.Frames[0]) != 32*8*6 {
		t.Fatalf("frames %d, len %d", len(p.Frames), len(p.Frames[0]))
	}
	if !strings.HasPrefix(p.Frames[1], "ff0010ff0010000000") {
		t.Errorf("frame 2 starts %s, want both pixels lit", p.Frames[1][:18])
	}
	if p.DelayMS[0] != 60 || p.DelayMS[1] != 80 {
		t.Errorf("delays %v", p.DelayMS)
	}
}

func TestDecodeHonorsBackgroundDisposal(t *testing.T) {
	p, err := Decode(twoFrameGIF(t, gif.DisposalBackground), "t")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.Frames[1], "000000ff0010") {
		t.Errorf("frame 2 starts %s, want first pixel cleared", p.Frames[1][:12])
	}
}

func TestDecodeRejectsNonGIF(t *testing.T) {
	if _, err := Decode([]byte("nope"), "t"); err == nil {
		t.Error("non-GIF accepted")
	}
}

func TestRenderEmbedsFramesAndEscapesTitle(t *testing.T) {
	var out bytes.Buffer
	err := Render(&out, Page{Title: "<b>x</b>", Width: 32, Height: 8, DelayMS: []int{60}, Frames: []string{"abc123"}})
	if err != nil {
		t.Fatal(err)
	}
	html := out.String()
	if !strings.Contains(html, `const FRAMES = ["abc123"];`) || !strings.Contains(html, "const DELAYS = [60];") {
		t.Error("frames or delays missing")
	}
	if strings.Contains(html, "<b>x</b>") {
		t.Error("title not escaped")
	}
}

func TestServeAnswersInsideReadyCallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var status int
	err := Serve(ctx, Page{Title: "x", Width: 32, Height: 8, DelayMS: []int{60}, Frames: []string{"00"}}, func(u string) {
		defer cancel()
		c := http.Client{Timeout: 2 * time.Second}
		resp, err := c.Get(u)
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
		status = resp.StatusCode
	})
	if err != nil || status != http.StatusOK {
		t.Errorf("err=%v status=%d", err, status)
	}
}

func TestServeServesPageUntilCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	urls := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, Page{Title: "robot", Width: 32, Height: 8, DelayMS: []int{60}, Frames: []string{"00"}}, func(u string) { urls <- u })
	}()
	u := <-urls
	if !strings.HasPrefix(u, "http://127.0.0.1:") {
		t.Errorf("url %s", u)
	}
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "robot - pixie preview") {
		t.Error("wrong page")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(2 * time.Second):
		t.Error("Serve did not stop")
	}
}
