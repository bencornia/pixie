package scene

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestGlyphsHaveTheirFontHeightAndEqualWidths(t *testing.T) {
	for _, font := range []struct {
		small  bool
		height int
	}{{false, Height}, {true, 6}} {
		for r := range glyphArt {
			rows, ok := glyphRows(r, font.small)
			if !ok {
				t.Fatalf("glyph %q missing (small %v)", r, font.small)
			}
			if len(rows) != font.height {
				t.Errorf("glyph %q (small %v) has %d rows", r, font.small, len(rows))
			}
			for _, row := range rows {
				if len(row) != len(rows[0]) {
					t.Errorf("glyph %q (small %v) has rows of different widths", r, font.small)
				}
			}
		}
	}
	if len(smallGlyphArt) != len(glyphArt) {
		t.Errorf("small font has %d glyphs, large font %d", len(smallGlyphArt), len(glyphArt))
	}
}

func TestGlyphRowsUpperCasesLetters(t *testing.T) {
	lower, _ := glyphRows('k', false)
	upper, _ := glyphRows('K', false)
	if strings.Join(lower, "") != strings.Join(upper, "") {
		t.Error("lower-case k does not use the K glyph")
	}
}

func TestFiguresAreEightRowsOfEqualWidthWithKnownColors(t *testing.T) {
	for name, art := range figures {
		if len(art) != Height {
			t.Errorf("figure %s has %d rows", name, len(art))
		}
		for _, row := range art {
			if len(row) != len(art[0]) {
				t.Errorf("figure %s has rows of different widths", name)
			}
			for i := 0; i < len(row); i++ {
				if row[i] != '.' && !strings.ContainsRune(artKeys, rune(row[i])) {
					t.Errorf("figure %s uses unknown color key %q", name, row[i])
				}
			}
		}
	}
}

func TestTextReplacesName(t *testing.T) {
	s := Scene{Template: "Merry Christmas {name}!", Name: "Katie"}
	if got := s.Text(); got != "Merry Christmas Katie!" {
		t.Errorf("Text() = %q", got)
	}
}

func TestLayoutWidthsAndFigureOrder(t *testing.T) {
	s := Scene{Template: "HI", Figures: []string{"cat", "robot"}}
	strip, length, err := s.layout()
	if err != nil {
		t.Fatal(err)
	}
	catX := 6 + 4 + textGap
	robotX := catX + len(figures["cat"][0]) + figureGap
	if want := robotX + len(figures["robot"][0]); length != want {
		t.Errorf("length = %d, want %d", length, want)
	}
	if c := strip[image.Pt(catX+6, 0)]; c.text || c.art != uint8(2+strings.IndexByte(artKeys, 'K')) {
		t.Errorf("cat ear cell = %+v", c)
	}
	if c := strip[image.Pt(robotX+3, 2)]; c.art != uint8(2+strings.IndexByte(artKeys, 'P')) {
		t.Errorf("robot face cell = %+v", c)
	}
	if c := strip[image.Pt(0, 0)]; !c.text || c.char != 0 {
		t.Errorf("H top-left cell = %+v", c)
	}
}

func TestLayoutRejectsUnknownCharactersAndFigures(t *testing.T) {
	if _, _, err := (Scene{Template: "José"}).layout(); err == nil || !strings.Contains(err.Error(), "'é'") {
		t.Errorf("err = %v", err)
	}
	if _, _, err := (Scene{Template: "A", Figures: []string{"reindeer"}}).layout(); err == nil {
		t.Error("unknown figure accepted")
	}
}

func TestSnowLoopsSeamlesslyAndStaysOnScreen(t *testing.T) {
	for _, n := range []int{160, 249} {
		if !maps.Equal(Snowflakes(0, n, 12, 7), Snowflakes(n, n, 12, 7)) {
			t.Errorf("n=%d: frame n differs from frame 0", n)
		}
		for k := range n {
			flakes := Snowflakes(k, n, 12, 7)
			if len(flakes) > 12 {
				t.Fatalf("%d flakes", len(flakes))
			}
			for p := range flakes {
				if p.X < 0 || p.X >= Width || p.Y < 0 || p.Y >= Height {
					t.Fatalf("flake off screen at %v", p)
				}
			}
		}
	}
}

func TestSnowFallsDown(t *testing.T) {
	var ys []int
	for k := range 40 {
		for p := range Snowflakes(k, 249, 1, 3) {
			ys = append(ys, p.Y)
		}
	}
	rises := 0
	for i := 1; i < len(ys); i++ {
		if ys[i] < ys[i-1] {
			rises++
		}
	}
	if len(ys) < 10 || rises > 1 {
		t.Errorf("flake rows over time = %v", ys)
	}
}

func TestFramesScrollInFromRightAndLeaveBlank(t *testing.T) {
	s := Scene{Template: "HI", DelayMS: 60}
	frames, err := s.Frames()
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 10+textGap+Width {
		t.Fatalf("%d frames", len(frames))
	}
	if frames[0].Bounds() != image.Rect(0, 0, Width, Height) {
		t.Fatal("wrong frame size")
	}
	lit := func(f *image.Paletted) []image.Point {
		var pts []image.Point
		for y := range Height {
			for x := range Width {
				if f.ColorIndexAt(x, y) != 0 {
					pts = append(pts, image.Pt(x, y))
				}
			}
		}
		return pts
	}
	if pts := lit(frames[0]); len(pts) != 0 {
		t.Errorf("frame 0 lit at %v", pts)
	}
	if pts := lit(frames[1]); len(pts) != 8 || pts[0].X != 31 {
		t.Errorf("frame 1 lit at %v, want the H left column at x=31", pts)
	}
}

func TestSnowIsBehindText(t *testing.T) {
	plain, _ := Scene{Template: "HI"}.Frames()
	snowy, _ := Scene{Template: "HI", Snow: 30, Seed: 1}.Frames()
	sawSnow := false
	for i := range plain {
		for y := range Height {
			for x := range Width {
				p, s := plain[i].ColorIndexAt(x, y), snowy[i].ColorIndexAt(x, y)
				if p != 0 && s != p {
					t.Fatalf("frame %d (%d,%d): snow covers text", i, x, y)
				}
				if s == 1 {
					sawSnow = true
				}
			}
		}
	}
	if !sawSnow {
		t.Error("no snow drawn")
	}
}

func TestEncodeSavesSceneAndDecodes(t *testing.T) {
	s := RobotCoke()
	data, err := s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := Saved(data)
	if err != nil || !ok {
		t.Fatalf("Saved: ok=%v err=%v", ok, err)
	}
	if got.Text() != "Merry Christmas!" || len(got.Figures) != len(s.Figures) {
		t.Errorf("saved scene = %+v", got)
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	frames, _ := s.Frames()
	if len(g.Image) != len(frames) || g.Delay[0] != 6 || g.LoopCount != 0 {
		t.Errorf("frames=%d delay=%d loop=%d", len(g.Image), g.Delay[0], g.LoopCount)
	}
}

func TestSavedReportsMissingScene(t *testing.T) {
	data, _ := EncodeFrames([]*image.Paletted{image.NewPaletted(image.Rect(0, 0, Width, Height), Palette())}, 60)
	if _, ok, err := Saved(data); ok || err != nil {
		t.Errorf("ok=%v err=%v", ok, err)
	}
	if _, _, err := Saved([]byte("PNG")); err == nil {
		t.Error("non-GIF accepted")
	}
}

func TestCommentsSplitsLongCommentIntoSubBlocks(t *testing.T) {
	data, _ := EncodeFrames([]*image.Paletted{image.NewPaletted(image.Rect(0, 0, Width, Height), Palette())}, 60)
	long := strings.Repeat("x", 600)
	got, err := Comments(insertComment(data, long))
	if err != nil || len(got) != 1 || got[0] != long {
		t.Errorf("comments=%d err=%v", len(got), err)
	}
}

func TestWithIntroPrependsTextToForeignGIF(t *testing.T) {
	pal := color.Palette{color.Black, color.RGBA{0, 255, 0, 255}}
	f := image.NewPaletted(image.Rect(0, 0, Width, Height), pal)
	f.SetColorIndex(5, 5, 1)
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{f, f}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	out, err := WithIntro(buf.Bytes(), "HI", 60)
	if err != nil {
		t.Fatal(err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	intro := 10 + textGap + Width
	if len(g.Image) != intro+2 {
		t.Fatalf("%d frames, want %d", len(g.Image), intro+2)
	}
	if r, gr, _, _ := g.Image[intro].At(5, 5).RGBA(); r != 0 || gr == 0 {
		t.Error("original frame changed")
	}
	if g.Delay[intro] != 10 || g.Delay[0] != 6 {
		t.Errorf("delays %d, %d", g.Delay[0], g.Delay[intro])
	}
}

func TestWithIntroRejectsWrongSize(t *testing.T) {
	var buf bytes.Buffer
	_ = gif.Encode(&buf, image.NewPaletted(image.Rect(0, 0, 16, 16), color.Palette{color.Black}), nil)
	if _, err := WithIntro(buf.Bytes(), "HI", 60); err == nil {
		t.Error("16x16 GIF accepted")
	}
}

func TestTextWithAndWithoutName(t *testing.T) {
	s := RobotCoke()
	if s.Name != "" || s.Text() != "Merry Christmas!" {
		t.Errorf("default text = %q (name %q)", s.Text(), s.Name)
	}
	s.Name = "Katie"
	if s.Text() != "Merry Christmas Katie!" {
		t.Errorf("text = %q", s.Text())
	}
	s.Template = "{name}"
	s.Name = ""
	if s.Text() != "" {
		t.Errorf("text = %q", s.Text())
	}
}

func TestBannerLayoutPutsLeadRopeAndBannerBeforeText(t *testing.T) {
	s := Scene{Template: "I", Lead: []string{"plane"}, Banner: true, Small: true}
	strip, length, err := s.layout()
	if err != nil {
		t.Fatal(err)
	}
	planeW := len(figures["plane"][0])
	for i := 0; i < ropeLen; i++ {
		if c := strip[image.Pt(planeW+i, ropeRow)]; c.art != artIndex(ropeKey) {
			t.Errorf("rope pixel %d = %+v", i, c)
		}
	}
	bannerStart := planeW + ropeLen
	glyphW := len(strings.Fields(smallGlyphArt['I'])[0])
	bannerEnd := bannerStart + bannerPad + glyphW + 1 + bannerPad - 1
	for y := 0; y < Height; y++ {
		for x := bannerStart; x < bannerEnd; x++ {
			c, ok := strip[image.Pt(x, y)]
			if !ok || (!c.text && c.art != artIndex(bannerKey)) {
				t.Fatalf("banner hole at %d,%d: %+v", x, y, c)
			}
		}
		if _, ok := strip[image.Pt(bannerEnd, y)]; ok {
			t.Errorf("banner runs past %d", bannerEnd)
		}
	}
	for y, want := range []bool{false, true, true, true, true, true, true, false} {
		if c := strip[image.Pt(bannerStart+bannerPad+1, y)]; c.text != want {
			t.Errorf("row %d: text=%v, want %v (6-pixel text centered on the banner)", y, c.text, want)
		}
	}
	if length != bannerEnd+textGap {
		t.Errorf("length = %d, want %d", length, bannerEnd+textGap)
	}
}

func TestBuiltinScenesRenderAndKeepTheirScene(t *testing.T) {
	for file, s := range Scenes() {
		data, err := s.Encode()
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		got, saved, err := Saved(data)
		if err != nil || !saved || got.Banner != s.Banner || len(got.Lead) != len(s.Lead) || got.Text() != "Merry Christmas!" {
			t.Errorf("%s: saved=%v err=%v scene=%+v", file, saved, err, got)
		}
	}
}

func TestEveryArtKeyHasAColor(t *testing.T) {
	for name, art := range figures {
		for _, row := range art {
			if len(row) != len(art[0]) {
				t.Errorf("%s: rows of different width", name)
			}
			for i := 0; i < len(row); i++ {
				if row[i] != '.' && strings.IndexByte(artKeys, row[i]) < 0 {
					t.Errorf("%s: key %c has no color", name, row[i])
				}
			}
		}
		if len(art) != Height {
			t.Errorf("%s: %d rows", name, len(art))
		}
	}
}

func TestHotCocoaSceneShowsCocoa(t *testing.T) {
	s, ok := Scenes()["hot-cocoa.gif"]
	if !ok || !slices.Contains(s.Figures, "cocoa") || slices.Contains(s.Figures, "lemonade") {
		t.Errorf("hot-cocoa.gif scene = %+v, ok=%v", s, ok)
	}
}
