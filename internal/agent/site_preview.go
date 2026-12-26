package agent

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/draw"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	bmpcodec "golang.org/x/image/bmp"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type sitePreview struct {
	title string
	icon  ui.ImageSource
}

var previewClient = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || !webAddress(req.URL) {
		return http.ErrUseLastResponse
	}
	return nil
}}

// A completion only refreshes the decorations. Typing, undo history and
// clipboard contents stay independent of the network.
func (a *App) sitePreview(address string) *sitePreview {
	if site := a.linkPreviews[address]; site != nil {
		return site
	}
	if a.win == nil || a.previewRequests >= 4 {
		return nil
	}
	if a.linkPreviews == nil {
		a.linkPreviews = make(map[string]*sitePreview)
	}
	site := new(sitePreview)
	a.linkPreviews[address] = site
	a.previewRequests++
	go func() {
		result := readSitePreview(previewClient, address)
		a.update(func() {
			*site = result
			a.previewRequests--
			a.composition.needsLayout = true
		})
	}()
	return site
}

func previewGet(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if !webAddress(req.URL) {
		return nil, http.ErrNotSupported
	}
	res, err := client.Do(req)
	if err == nil && res.StatusCode/100 != 2 {
		res.Body.Close()
		return nil, http.ErrNotSupported
	}
	return res, err
}

func readSitePreview(client *http.Client, address string) sitePreview {
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	var site sitePreview
	res, err := previewGet(ctx, client, address)
	if err != nil {
		return site
	}
	base := res.Request.URL
	reader, err := charset.NewReader(io.LimitReader(res.Body, 256<<10), res.Header.Get("Content-Type"))
	var icons []string
	if err == nil {
		site.title, icons = siteHead(reader)
	}
	res.Body.Close()
	for _, path := range append(icons, "/favicon.ico") {
		u, err := base.Parse(path)
		if err != nil || !webAddress(u) {
			continue
		}
		res, err := previewGet(ctx, client, u.String())
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, (512<<10)+1))
		res.Body.Close()
		if err == nil && len(data) <= 512<<10 {
			if icon := decodeSiteIcon(data); icon != nil {
				site.icon = icon
				break
			}
		}
	}
	return site
}

func siteHead(r io.Reader) (string, []string) {
	z := html.NewTokenizer(r)
	var title string
	var icons []string
	for {
		switch z.Next() {
		case html.ErrorToken:
			return title, icons
		case html.EndTagToken:
			name, _ := z.TagName()
			if string(name) == "head" {
				return title, icons
			}
		case html.SelfClosingTagToken, html.StartTagToken:
			t := z.Token()
			switch t.Data {
			case "body":
				return title, icons
			case "title":
				if z.Next() == html.TextToken {
					title = strings.Join(strings.Fields(string(z.Text())), " ")
					runes := []rune(title)
					title = string(runes[:min(len(runes), 200)])
				}
			case "link":
				var rel, href string
				for _, attr := range t.Attr {
					switch attr.Key {
					case "rel":
						rel = strings.ToLower(attr.Val)
					case "href":
						href = attr.Val
					}
				}
				if len(icons) == 0 && href != "" && (slices.Contains(strings.Fields(rel), "icon") || rel == "apple-touch-icon") && !slices.Contains(icons, href) {
					icons = append(icons, href)
				}
			}
		}
	}
}

func decodeSiteIcon(data []byte) ui.ImageSource {
	if len(data) > 6 && bytes.Equal(data[:4], []byte{0, 0, 1, 0}) {
		// ICO directories can contain several sizes, stored as PNG or DIB.
		n := int(binary.LittleEndian.Uint16(data[4:]))
		for i := 0; i < n && 6+16*(i+1) <= len(data); i++ {
			entry := data[6+i*16:]
			size, off := int(binary.LittleEndian.Uint32(entry[8:])), int(binary.LittleEndian.Uint32(entry[12:]))
			if off < 0 || size < 0 || off > len(data) || size > len(data)-off {
				continue
			}
			frame := data[off : off+size]
			if bytes.HasPrefix(frame, []byte("\x89PNG")) {
				if b := decodeSiteBitmap(frame); b != nil {
					return b
				}
			}
			if b := decodeIconDIB(frame); b != nil {
				return b
			}
		}
		return nil
	}
	if b := decodeSiteBitmap(data); b != nil {
		return b
	}
	if bytes.Contains(data[:min(len(data), 1024)], []byte("<svg")) {
		if svg, err := ui.ParseSVG(data); err == nil {
			return svg
		}
	}
	return nil
}

func decodeSiteBitmap(data []byte) *ui.Bitmap {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 2048 || cfg.Height > 2048 {
		return nil
	}
	b, _ := ui.DecodeBitmapScaled(data, 48)
	return b
}

// A classic ICO frame is a BMP without its file header, followed by a
// one-bit transparency mask. Its stored height includes both bitmaps.
func decodeIconDIB(frame []byte) *ui.Bitmap {
	if len(frame) < 40 || binary.LittleEndian.Uint32(frame) != 40 || binary.LittleEndian.Uint32(frame[16:]) != 0 {
		return nil
	}
	w, h := int(binary.LittleEndian.Uint32(frame[4:])), int(binary.LittleEndian.Uint32(frame[8:]))/2
	if w < 1 || h < 1 || w > 256 || h > 256 {
		return nil
	}
	bits := int(binary.LittleEndian.Uint16(frame[14:]))
	var colors int
	switch bits {
	case 1, 4, 8:
		colors = int(binary.LittleEndian.Uint32(frame[32:]))
		if colors < 0 || colors > 1<<bits {
			return nil
		}
		if colors == 0 {
			colors = 1 << bits
		}
	case 24, 32:
	default:
		return nil
	}
	offset := 40 + 4*colors
	stride := (w*bits + 31) / 32 * 4
	mask := offset + stride*h
	if mask > len(frame) {
		return nil
	}
	bmp := make([]byte, 14+mask)
	copy(bmp, "BM")
	binary.LittleEndian.PutUint32(bmp[2:], uint32(len(bmp)))
	binary.LittleEndian.PutUint32(bmp[10:], uint32(14+offset))
	copy(bmp[14:], frame[:mask])
	binary.LittleEndian.PutUint32(bmp[22:], uint32(h))
	img, err := bmpcodec.Decode(bytes.NewReader(bmp))
	if err != nil {
		return nil
	}
	im := image.NewNRGBA(img.Bounds())
	draw.Draw(im, im.Bounds(), img, image.Point{}, draw.Src)
	maskStride := (w + 31) / 32 * 4
	hasAlpha := false
	if bits == 32 {
		for i := offset + 3; i < mask; i += 4 {
			if frame[i] != 0 {
				hasAlpha = true
				break
			}
		}
	}
	for y := range h {
		for x := range w {
			row := h - 1 - y
			i := im.PixOffset(x, y) + 3
			switch {
			case hasAlpha:
				im.Pix[i] = frame[offset+row*stride+4*x+3]
			case len(frame)-mask >= h*maskStride && frame[mask+row*maskStride+x/8]&(0x80>>uint(x%8)) != 0:
				im.Pix[i] = 0
			default:
				im.Pix[i] = 255
			}
		}
	}
	return ui.NewBitmap(im)
}
