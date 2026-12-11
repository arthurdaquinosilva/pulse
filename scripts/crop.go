//go:build ignore

// crop keeps the top-left w×h pixels of a PNG, in place:
//
//	go run scripts/crop.go docs/hero.png 2720 2000
//
// (macOS's sips ignores --cropOffset and always crops around the centre.)
package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: crop file.png width height")
		os.Exit(2)
	}
	path := os.Args[1]
	w, _ := strconv.Atoi(os.Args[2])
	h, _ := strconv.Atoi(os.Args[3])
	f, err := os.Open(path)
	check(err)
	img, err := png.Decode(f)
	check(err)
	f.Close()
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		check(fmt.Errorf("%s: image type %T cannot be cropped", path, img))
	}
	b := img.Bounds()
	out := sub.SubImage(image.Rect(b.Min.X, b.Min.Y, b.Min.X+min(w, b.Dx()), b.Min.Y+min(h, b.Dy())))
	f, err = os.Create(path)
	check(err)
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	check(enc.Encode(f, out))
	check(f.Close())
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "crop:", err)
		os.Exit(1)
	}
}
