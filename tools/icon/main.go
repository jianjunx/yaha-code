// Command icon draws the app's icon: the white ground and the mark on it.
//
// The icon is generated rather than kept as a binary blob, so the mark
// stays a piece of code that can be adjusted and re-rendered.
//
//	go run ./tools/icon              writes resources/icon.png
//	go run ./tools/icon -candidates  also writes the alternative marks
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"my-codex/internal/brand"

	"github.com/egoist/mygo/ui"
)

// render draws one icon and writes it as a PNG.
func render(path string, glyph *ui.SVG) error {
	img := ui.Render(brand.IconView(glyph), brand.Canvas, brand.Canvas, 1)
	if img == nil {
		return fmt.Errorf("%s: nothing was drawn", path)
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	return png.Encode(out, img)
}

// sheet draws the alternatives side by side, so they can be compared at a
// glance before one of them is chosen.
func sheet(path string) error {
	const cell = 320
	img := image.NewRGBA(image.Rect(0, 0, cell*len(brand.Alternatives), cell))
	for i, alt := range brand.Alternatives {
		one := ui.Render(brand.IconView(alt.Glyph), cell, cell, 1)
		for y := 0; y < cell; y++ {
			for x := 0; x < cell; x++ {
				img.SetRGBA(i*cell+x, y, one.RGBAAt(x, y))
			}
		}
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	return png.Encode(out, img)
}

func main() {
	out := flag.String("out", "resources", "where to write the icon")
	candidates := flag.Bool("candidates", false, "also write the alternative marks")
	flag.Parse()

	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	path := filepath.Join(*out, "icon.png")
	if err := render(path, brand.Mark); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("wrote", path)

	if *candidates {
		for _, alt := range brand.Alternatives {
			p := filepath.Join(*out, "icon-"+alt.Name+".png")
			if err := render(p, alt.Glyph); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println("wrote", p)
		}
		sheetPath := filepath.Join(*out, "icon-candidates.png")
		if err := sheet(sheetPath); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote", sheetPath)
	}
}
