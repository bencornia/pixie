package scene

import "image/color"

// figures holds the pixel art that can follow the text. Each row is one
// pixel row; "." is an unlit pixel and every other key maps to artColors.
var figures = map[string][]string{
	"robot": {
		"W...........W",
		".W.WWWWWWW.W.",
		"..WPPPPPPPW..",
		"..WPWPPPWPW..",
		"..WPPPPPPPW..",
		"..WPPWWWPPW..",
		"..WPPPPPPPW..",
		"...WWWWWWW...",
	},
	"man-red": {
		".NNN.",
		"NKSKN",
		".SSS.",
		".NNN.",
		"GGGGG",
		"SGGGS",
		".HHH.",
		".H.H.",
	},
	"man-long-brown": {
		".TTT.",
		"TKSKT",
		"TSSST",
		"TTTTT",
		"GTTTG",
		"SGGGS",
		".HHH.",
		".H.H.",
	},
	"man-goatee": {
		".TTT.",
		"SKSKS",
		".SSS.",
		".STS.",
		"BBBBB",
		"SBBBS",
		".HHH.",
		".H.H.",
	},
	"cola": {
		"...R.",
		"..R..",
		"CWRWC",
		"CLRLC",
		"CLWLC",
		"CLLLC",
		"CLLLC",
		".CCC.",
	},
	"tea": {
		".A..A..",
		"..A..A.",
		".A..A..",
		"WWWWW..",
		"WTTTWW.",
		"WTTTW.W",
		"WTTTWW.",
		".WWW...",
	},
	"cocoa": {
		".A..A..",
		"..A..A.",
		".A..A..",
		"RWTWR..",
		"RRRRRR.",
		"RRRRR.R",
		"RRRRRR.",
		".RRR...",
	},
	"cat": {
		"O.....K",
		"OO...KK",
		"OOOWKKK",
		"OGOWKGK",
		"WWWPWWW",
		"AWWWOOA",
		".WWOOW.",
		"..W.W..",
	},
	"dog": {
		"..FFFF..",
		"KFFFFFFK",
		"KFKFFKFK",
		"KFFFFFFK",
		".FFKKFF.",
		"..FFFF..",
		"...PP...",
		"........",
	},
	"crab": {
		"..K.....K..",
		"..O.....O..",
		"O.OOOOOOO.O",
		"OOOOOOOOOOO",
		".OOOOOOOOO.",
		"..OOOOOOO..",
		".O.O...O.O.",
		"O...O.O...O",
	},
	"n-logo": {
		"UU....MM",
		"UUU...MM",
		"UUUU..MM",
		"UU.UU.MM",
		"UU..UUMM",
		"UU...UMM",
		"UU....MM",
		"UU....MM",
	},
	"plane": {
		"...........R..",
		"...........RR.",
		"A.WWWWWWWWWWRR",
		"AWWBWWWWWWWWWR",
		"A.WWWWWWWWWW..",
		"...RRRRRRR....",
		"..............",
		"..............",
	},
}

// artKeys lists the art color keys in palette order.
const artKeys = "YGRBTHWOPNSKCAFQUML"

// artColors maps each art key to its RGB color.
var artColors = map[byte]color.RGBA{
	'Y': {255, 210, 0, 255},
	'G': {0, 150, 30, 255},
	'R': {230, 0, 0, 255},
	'B': {40, 90, 255, 255},
	'T': {110, 60, 20, 255},
	'H': {70, 70, 160, 255},
	'W': {220, 220, 220, 255},
	'O': {255, 120, 0, 255},
	'P': {200, 30, 125, 255},
	'N': {210, 70, 10, 255},
	'S': {240, 170, 120, 255},
	'K': {60, 25, 10, 255},
	'C': {140, 210, 255, 255},
	'A': {140, 140, 140, 255},
	'F': {200, 140, 70, 255},
	'Q': {25, 25, 70, 255},
	'L': {140, 40, 15, 255},
	'U': {43, 124, 255, 255},
	'M': {92, 179, 255, 255},
}

// bannerKey is the art key of the banner background, and ropeKey the art key
// of the rope that pulls it.
const (
	bannerKey = 'Q'
	ropeKey   = 'A'
)

// snowColor is the color of a snowflake pixel.
var snowColor = color.RGBA{170, 190, 255, 255}

// FigureNames returns the names of the figures that a scene can use.
func FigureNames() []string {
	names := make([]string, 0, len(figures))
	for n := range figures {
		names = append(names, n)
	}
	return names
}
