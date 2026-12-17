// Package preview shows a GIF in the browser as the 32x8 LED matrix of the clock.
package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/draw"
	"image/gif"
	"io"
	"net"
	"net/http"
	"strings"
)

// Page is the decoded GIF that the emulator page plays.
type Page struct {
	Title   string
	Width   int
	Height  int
	DelayMS []int
	Frames  []string
}

// Decode composites every GIF frame onto the screen and returns one RGB hex string per frame.
func Decode(data []byte, title string) (Page, error) {
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return Page{}, err
	}
	if len(g.Image) == 0 {
		return Page{}, errors.New("the GIF has no frames")
	}
	w, h := g.Config.Width, g.Config.Height
	screen := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(screen, screen.Bounds(), image.Black, image.Point{}, draw.Src)
	p := Page{Title: title, Width: w, Height: h}
	for i, frame := range g.Image {
		var before *image.RGBA
		if g.Disposal != nil && g.Disposal[i] == gif.DisposalPrevious {
			before = image.NewRGBA(screen.Bounds())
			copy(before.Pix, screen.Pix)
		}
		draw.Draw(screen, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		var sb strings.Builder
		for y := range h {
			for x := range w {
				o := screen.PixOffset(x, y)
				fmt.Fprintf(&sb, "%02x%02x%02x", screen.Pix[o], screen.Pix[o+1], screen.Pix[o+2])
			}
		}
		p.Frames = append(p.Frames, sb.String())
		p.DelayMS = append(p.DelayMS, max(10, g.Delay[i]*10))
		switch {
		case before != nil:
			screen = before
		case g.Disposal != nil && g.Disposal[i] == gif.DisposalBackground:
			draw.Draw(screen, frame.Bounds(), image.Black, image.Point{}, draw.Src)
		}
	}
	return p, nil
}

var pageTmpl = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>{{.Title}} - pixie preview</title>
<style>
  body { background: #1b1b1b; color: #ccc; font: 14px system-ui, sans-serif;
         display: flex; flex-direction: column; align-items: center; margin: 40px; }
  .clock { background: #0a0a0a; padding: 18px 22px; border-radius: 14px; box-shadow: 0 6px 30px #000; }
  canvas { display: block; }
  .controls { margin-top: 16px; display: flex; gap: 12px; align-items: center; }
  button { background: #333; color: #eee; border: 0; border-radius: 6px; padding: 6px 12px; cursor: pointer; }
</style>
</head>
<body>
<div class="clock"><canvas id="m"></canvas></div>
<div class="controls">
  <button id="play">Pause</button>
  <button id="step">Step</button>
  <label>Speed <input id="speed" type="range" min="0.25" max="3" step="0.25" value="1"></label>
  <span id="info"></span>
</div>
<script>
const W = {{.Width}}, H = {{.Height}};
const DELAYS = {{.DelayJSON}};
const FRAMES = {{.FramesJSON}};
const LED = 22, GAP = 3;
const cv = document.getElementById("m");
cv.width = W * LED; cv.height = H * LED;
const ctx = cv.getContext("2d");
let k = 0, playing = true, last = 0;
function draw() {
  const f = FRAMES[k];
  ctx.fillStyle = "#0a0a0a";
  ctx.fillRect(0, 0, cv.width, cv.height);
  for (let i = 0; i < W * H; i++) {
    const hex = f.substr(i * 6, 6);
    const x = (i % W) * LED + GAP / 2, y = Math.floor(i / W) * LED + GAP / 2;
    const lit = hex !== "000000";
    ctx.shadowBlur = lit ? 6 : 0;
    ctx.shadowColor = "#" + hex;
    ctx.fillStyle = lit ? "#" + hex : "#141414";
    ctx.fillRect(x, y, LED - GAP, LED - GAP);
  }
  ctx.shadowBlur = 0;
  document.getElementById("info").textContent = "frame " + (k + 1) + " / " + FRAMES.length;
}
function tick(t) {
  const speed = parseFloat(document.getElementById("speed").value);
  if (playing && t - last >= DELAYS[k] / speed) { k = (k + 1) % FRAMES.length; last = t; draw(); }
  requestAnimationFrame(tick);
}
document.getElementById("play").onclick = e => { playing = !playing; e.target.textContent = playing ? "Pause" : "Play"; };
document.getElementById("step").onclick = () => { playing = false; document.getElementById("play").textContent = "Play"; k = (k + 1) % FRAMES.length; draw(); };
draw();
requestAnimationFrame(tick);
</script>
</body>
</html>
`))

// Render writes the emulator HTML page for p.
func Render(w io.Writer, p Page) error {
	frames, err := json.Marshal(p.Frames)
	if err != nil {
		return err
	}
	delays, err := json.Marshal(p.DelayMS)
	if err != nil {
		return err
	}
	return pageTmpl.Execute(w, struct {
		Page
		FramesJSON template.JS
		DelayJSON  template.JS
	}{p, template.JS(frames), template.JS(delays)})
}

// Serve serves the emulator page on 127.0.0.1 until ctx ends. It calls ready
// with the page URL once the server listens.
func Serve(ctx context.Context, p Page, ready func(url string)) error {
	var page bytes.Buffer
	if err := Render(&page, p); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page.Bytes())
	})}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	ready("http://" + ln.Addr().String() + "/")
	select {
	case <-ctx.Done():
		srv.Close()
		<-errc
		return nil
	case err := <-errc:
		return err
	}
}
