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
	//go:embed firmware/awtrix3/bootloader.bin
	awtrixBootloader []byte
	//go:embed firmware/awtrix3/partitions.bin
	awtrixPartitions []byte
	//go:embed firmware/awtrix3/boot_app0.bin
	awtrixBootApp0 []byte
	//go:embed firmware/awtrix3/ulanzi_TC001_0.98.bin
	awtrixApp []byte
)

// NGVersion is the AWTRIX NG release in firmware/awtrixng.
const NGVersion = "1.3.0"

// AwtrixVersion is the AWTRIX 3 release in firmware/awtrix3.
const AwtrixVersion = "0.98"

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

// AwtrixParts returns the AWTRIX 3 images at the offsets of its flasher
// manifest, then blanks for the nvs partition (Wi-Fi settings) and the first
// two LittleFS blocks, so AWTRIX starts in setup mode and formats its files.
func AwtrixParts() []flash.Part {
	return []flash.Part{
		{Offset: 0x1000, Name: "bootloader.bin", Data: awtrixBootloader},
		{Offset: 0x8000, Name: "partitions.bin", Data: awtrixPartitions},
		{Offset: 0xe000, Name: "boot_app0.bin", Data: awtrixBootApp0},
		{Offset: 0x10000, Name: "awtrix3.bin", Data: awtrixApp},
		flash.Blank("nvs-blank.bin", 0x9000, 0x5000),
		flash.Blank("littlefs-blank.bin", 0x290000, 0x2000),
	}
}
