// Package pixie holds the firmware images that the pixie CLI writes to the clock.
package pixie

import (
	_ "embed"

	"github.com/bencornia/pixie/internal/flash"
)

var (
	//go:embed backup/tc001-stock-1.7.6.bin
	stockImage []byte
	//go:embed firmware/awtrixng/usb-awtrix-ng-4mb.bin
	ngImage []byte
)

// NGVersion is the AWTRIX NG release in firmware/awtrixng.
const NGVersion = "1.3.0"

// StockVersion is the stock Ulanzi firmware version in backup/.
const StockVersion = "1.7.6"

// NGParts returns the AWTRIX NG USB image for 4 MB boards, then blanks for the
// first two LittleFS blocks. The image starts at offset 0 and has a blank nvs
// partition (Wi-Fi settings), so AWTRIX NG starts in setup mode and formats
// its files.
func NGParts() []flash.Part {
	return []flash.Part{
		{Offset: 0, Name: "awtrix-ng.bin", Data: ngImage},
		flash.Blank("littlefs-blank.bin", 0x370000, 0x2000),
	}
}

// StockParts returns the full-flash image of the stock firmware, without Wi-Fi credentials.
func StockParts() []flash.Part {
	return []flash.Part{{Offset: 0, Name: "tc001-stock.bin", Data: stockImage}}
}
