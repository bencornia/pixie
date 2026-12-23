package pixie

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestNGPartsStartInSetupModeOnTC001(t *testing.T) {
	parts := NGParts()
	image, files := parts[0], parts[1]
	if image.Offset != 0 || len(image.Data) > 4<<20 || image.Data[0x1000] != 0xE9 || image.Data[0x10000] != 0xE9 {
		t.Fatalf("offset=0x%x len=%d: not a USB image with a bootloader and an app", image.Offset, len(image.Data))
	}
	if !bytes.Contains(image.Data, []byte(NGVersion)) {
		t.Errorf("the image does not contain version %s", NGVersion)
	}
	partitions := map[string][2]uint32{}
	for e := image.Data[0x8000:]; e[0] == 0xAA && e[1] == 0x50; e = e[32:] {
		name := string(bytes.TrimRight(e[12:28], "\x00"))
		partitions[name] = [2]uint32{binary.LittleEndian.Uint32(e[4:]), binary.LittleEndian.Uint32(e[8:])}
	}
	nvs, spiffs := partitions["nvs"], partitions["spiffs"]
	if nvs[1] == 0 || spiffs[1] == 0 {
		t.Fatalf("partitions = %v", partitions)
	}
	if got := image.Data[nvs[0] : nvs[0]+nvs[1]]; bytes.Count(got, []byte{0xFF}) != len(got) {
		t.Error("the image has data in the nvs partition")
	}
	if files.Offset != spiffs[0] || uint32(len(image.Data)) > spiffs[0] {
		t.Errorf("blank at 0x%x, file area at 0x%x, image ends at 0x%x", files.Offset, spiffs[0], len(image.Data))
	}
}
