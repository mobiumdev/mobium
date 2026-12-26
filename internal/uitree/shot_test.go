package uitree

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// claims is a PNG whose header names a size nothing behind it has.
func claims(w, h uint32) []byte {
	head := binary.BigEndian.AppendUint32([]byte("IHDR"), w)
	head = binary.BigEndian.AppendUint32(head, h)
	head = append(head, 8, 6, 0, 0, 0)
	b := []byte("\x89PNG\r\n\x1a\n")
	// The start of the pixels has to be there for the decoder to ask for memory.
	for _, chunk := range [][]byte{head, []byte("IDAT\x78\x9c\x00\x00")} {
		b = binary.BigEndian.AppendUint32(b, uint32(len(chunk)-4))
		b = append(b, chunk...)
		b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(chunk))
	}
	return b
}

func TestAScreenshotsSizeIsCheckedBeforeItIsRead(t *testing.T) {
	for _, s := range [][2]uint32{{1 << 30, 1 << 28}, {1<<31 - 1, 1}, {65536, 65536}} {
		_, err := DecodeShot(claims(s[0], s[1]))
		if mobiumerr.CodeOf(err) != mobiumerr.DeviceServer {
			t.Errorf("%v: %v, want refused", s, err)
		}
		if _, err := MaskPNG(claims(s[0], s[1]), []Rect{{X2: 1, Y2: 1}}); err == nil {
			t.Errorf("%v: masked", s)
		}
	}
	var eightK bytes.Buffer
	if err := png.Encode(&eightK, image.NewGray(image.Rect(0, 0, 7680, 4320))); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeShot(eightK.Bytes()); err != nil {
		t.Errorf("an 8K screen: %v", err)
	}
}
