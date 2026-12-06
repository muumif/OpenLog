// Command mkicon writes the application icon for packaging: a PNG, or a
// Windows .ico (16 to 256 pixels) when the file name ends in .ico.
//
//	go run ./scripts/mkicon -size 1024 icon.png
//	go run ./scripts/mkicon openlog.ico
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"log"
	"os"
	"strings"

	"github.com/muumif/openlog/internal/ui/icon"
)

func main() {
	size := flag.Int("size", 1024, "width and height in pixels (PNG only)")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: mkicon [-size n] out.png | out.ico")
	}
	out := flag.Arg(0)
	data := icon.PNG(*size)
	if strings.HasSuffix(strings.ToLower(out), ".ico") {
		data = ico(16, 24, 32, 48, 64, 128, 256)
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		log.Fatal(err)
	}
}

// ico is an icon file holding a PNG image of each size (Windows Vista
// and later read PNG entries).
func ico(sizes ...int) []byte {
	var head, body bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&head, le, [3]uint16{0, 1, uint16(len(sizes))}) // reserved, type icon, count
	offset := 6 + 16*len(sizes)
	for _, s := range sizes {
		img := icon.PNG(s)
		dim := uint8(s) // 256 is written as 0
		binary.Write(&head, le, struct {
			W, H, Colors, Reserved uint8
			Planes, BitCount       uint16
			Size, Offset           uint32
		}{dim, dim, 0, 0, 1, 32, uint32(len(img)), uint32(offset)})
		body.Write(img)
		offset += len(img)
	}
	return append(head.Bytes(), body.Bytes()...)
}
