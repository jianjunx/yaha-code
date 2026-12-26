package agent

import (
	"fmt"
	"time"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type imageKey struct {
	path, url string
	side      int
}

type imageLoadResult struct{ bitmap *ui.Bitmap }

type imageLoad struct {
	result   *ui.Signal[*imageLoadResult]
	users    int
	lastUsed time.Time
}

// A virtual list can release a row before its replacement is laid out.
// Keep a small cache across that gap, never evicting a mounted image.
func (a *App) loadImage(source messageAttachment, side int) *ui.Signal[*imageLoadResult] {
	key := imageKey{source.path, source.url, side}
	c := ui.Current()
	load := a.images[key]
	if load == nil {
		if a.images == nil {
			a.images = make(map[imageKey]*imageLoad)
		}
		load = &imageLoad{result: ui.NewSignal[*imageLoadResult](nil)}
		a.images[key] = load
		go func() {
			bitmap := loadMessageBitmap(key.path, key.url, side)
			c.Post(func() {
				if a.images[key] == load {
					load.result.Set(&imageLoadResult{bitmap})
				}
			})
		}()
	}
	load.lastUsed = time.Now()
	load.users++
	ui.OnCleanup(func() {
		load.users--
		if len(a.images) > 12 && load.users == 0 {
			var oldest *imageLoad
			var victim imageKey
			for key, entry := range a.images {
				if entry.users == 0 && (oldest == nil || entry.lastUsed.Before(oldest.lastUsed)) {
					oldest, victim = entry, key
				}
			}
			delete(a.images, victim)
		}
	})
	return load.result
}

func (a *App) imageThumbnail(source messageAttachment, bitmap *ui.Bitmap, width, height float32, label string, remove func()) {
	c := ui.Current()
	cell := ui.Box().Style(s.Width(width), s.Height(height), s.NoShrink(true))
	var load *ui.Signal[*imageLoadResult]
	if bitmap == nil {
		load = a.loadImage(source, 512)
	}
	hovered := ui.NewSignal(false)
	if remove != nil {
		cell.OnHover(hovered.Set)
	}
	cell.Children(func() {
		ui.Dynamic(func() {
			var unavailable bool
			if load != nil {
				if result := load.Get(); result != nil {
					bitmap, unavailable = result.bitmap, result.bitmap == nil
				}
			}
			var thumb ui.Element
			if bitmap != nil {
				thumb = ui.ButtonBase().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(design.RadiusControl), s.Overflow(s.Clip), s.Background(design.Inset), s.BorderWidth(1), s.BorderColor(design.Line), s.Cursor(s.CursorPointer)).Label(label)
				thumb.OnClick(a.action(func() {
					a.openImagePreview(c, source, bitmap)
				}))
				thumb.Children(func() {
					ui.Image(bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
				})
			} else {
				status := "正在读取图片…"
				if unavailable {
					status = "图片不可用"
				}
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(design.RadiusControl), s.Background(design.Inset), s.Align(s.Center), s.Justify(s.Center)).Label(status).Tooltip(status).Children(func() {
					ui.Icon(kit.Layers).Style(s.FontSize(15), s.TextColor(design.Ink3))
				})
			}

			if remove != nil {
				ui.Show(func() bool { return hovered.Get() || thumb.Valid() && thumb.FocusVisible() || cell.FocusWithin() }, func() {
					b := ui.ButtonBase().Style(s.Position(s.Absolute), s.Top(-3), s.Right(-3), s.ZIndex(1), s.Width(16), s.Height(16), s.Radius(8), s.Cursor(s.CursorPointer)).Key("remove-image").
						Label("移除图片").Tooltip("移除图片").OnClick(a.action(remove))
					hoverSurface(b, design.Ink3, design.Ink2, design.Ink3)
					b.Children(func() { ui.Icon(kit.X).Style(s.FontSize(10), s.TextColor(design.Surface)) })
				})
			}
		})
	})
}

type imagePreview struct {
	title  string
	image  *ui.Signal[ui.ImageSource]
	zoom   *ui.Signal[float32]
	scroll *ui.ScrollState
}

func (a *App) openImagePreview(c *ui.Context, source messageAttachment, bitmap *ui.Bitmap) {
	title := source.name
	if title == "" {
		title = "图片预览"
	}
	preview := &imagePreview{title: title, image: ui.NewSignal[ui.ImageSource](bitmap), zoom: ui.NewSignal(float32(1)), scroll: ui.NewScrollState()}
	a.imagePreview = preview
	if source.path != "" || source.url != "" {
		go func() {
			full := loadMessageBitmap(source.path, source.url, 3072)
			c.Post(func() {
				if a.imagePreview == preview && full != nil {
					preview.image.Set(full)
				}
			})
		}()
	}
}

func (a *App) imagePreviewDialog() {
	c := ui.Current()
	p := a.imagePreview
	if p == nil {
		return
	}
	size := c.Size().Peek()
	winW, winH := size.Width, size.Height
	width, height := minf(winW-40, 1280), minf(winH-32, 960)
	stageW, stageH := width, height-96
	w, h := ui.ImageSize(p.image.Peek())
	fit := minf((stageW-24)/w, (stageH-24)/h)
	imageW, imageH := w*fit, h*fit
	setZoom := func(zoom float32) {
		zoom = minf(maxf(zoom, .25), 4)
		p.zoom.Set(zoom)
		p.scroll.ScrollTo(maxf(0, imageW*zoom+24-stageW)/2, maxf(0, imageH*zoom+24-stageH)/2)
	}
	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(v, _ bool) {
		if !v && a.imagePreview == p {
			a.imagePreview = nil
			a.refresh()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		// Only the controls have a surface. Keep the conversation visible
		// through the same scrim on both sides of the image.
		opacity := float32(.74)
		if design.DarkMode() {
			opacity = .56
		}

		backdrop.Style(s.Background(s.RGBA(10, 13, 19, opacity)))

		panel.Style(s.Width(width), s.Height(height), s.Background(s.Transparent)).Label("图片预览")
		ink := s.Hex("#f5f6f8")
		controls := s.RGBA(24, 27, 34, .84)
		edge := s.RGBA(255, 255, 255, .15)
		control := func(icon *ui.SVG, label string, action func()) ui.Element {
			b := ui.ButtonBase().Style(s.Width(32), s.Height(32), s.Radius(16), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(label).Tooltip(label)
			hoverSurface(b, s.Transparent, s.RGBA(255, 255, 255, .13), s.RGBA(255, 255, 255, .2))
			b.Children(func() { ui.Icon(icon).Style(s.FontSize(15), s.TextColor(ink)) })
			return b.OnClick(action)
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Row().Style(s.Height(48), s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Icon(kit.FileImage).Style(s.FontSize(16), s.TextColor(ink))
				ui.Text(p.title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1))
				ui.Box().Style(s.Radius(17), s.BorderWidth(1), s.BorderColor(edge), s.Background(controls)).Children(func() {
					control(kit.X, "关闭预览", func() { open.Set(false) })
				})
			})

			ui.ScrollView().Style(s.Overflow(s.ScrollBoth), s.Width(stageW), s.Height(stageH), s.Background(s.Transparent)).TrackScroll(p.scroll).ScrollbarStyle(design.PaneScrollbar).
				Children(func() {
					ui.Box().Style(s.Width(func() float32 { return maxf(stageW, imageW*p.zoom.Get()+24) }), s.Height(func() float32 { return maxf(stageH, imageH*p.zoom.Get()+24) }), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Image(p.image).Fit(ui.Contain).Style(s.Width(func() float32 { return imageW * p.zoom.Get() }), s.Height(func() float32 { return imageH * p.zoom.Get() }), s.NoShrink(true), s.Radius(6), s.Overflow(s.Clip)).Label("预览图片")
					})
				})
			ui.Row().Style(s.Height(48), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Row().Style(s.Padding(3, 5), s.Gap(3), s.Align(s.Center), s.Radius(20), s.Background(controls), s.BorderWidth(1), s.BorderColor(edge), s.Shadow(s.BoxShadow{X: 0, Y: 3, Blur: 10, Spread: -2, Color: s.RGBA(0, 0, 0, .24)})).Children(func() {
					control(kit.Minus, "缩小", func() { setZoom(p.zoom.Peek() - .25) }).Disabled(func() bool { return p.zoom.Get() <= .25 })
					reset := ui.ButtonBase().Style(s.Width(60), s.Height(30), s.Align(s.Center), s.Justify(s.Center), s.Radius(10), s.Cursor(s.CursorPointer)).Label("适合窗口").Tooltip("恢复适合窗口尺寸")
					hoverSurface(reset, s.Transparent, s.RGBA(255, 255, 255, .13), s.RGBA(255, 255, 255, .2))
					reset.OnClick(func() { setZoom(1) }).Children(func() {
						ui.Text(func() string { return fmt.Sprintf("%.0f%%", p.zoom.Get()*100) }).Style(s.Font(design.Mono), s.FontSize(12), s.TextColor(ink))
					})
					control(kit.Plus, "放大", func() { setZoom(p.zoom.Peek() + .25) }).Disabled(func() bool { return p.zoom.Get() >= 4 })
				})
			})
		})
	})
}

// replyImage shares the attachment decoder and preview, but keeps the whole
// image visible at its native aspect ratio within the conversation column.
func (a *App) replyImage(source messageAttachment) {
	c := ui.Current()
	cell := ui.Column().Style(s.Width(s.Fill), s.Margin(4, 0))

	load := a.loadImage(source, 1536)
	cell.Children(func() {
		ui.Dynamic(func() {
			result := load.Get()
			if result == nil || result.bitmap == nil {
				label := "正在读取图片…"
				if result != nil {
					label = source.name + " · 图片不可用"
				}
				ui.Text(label).Style(s.FontSize(12), s.TextColor(design.Muted))
				return
			}
			bitmap := result.bitmap
			w, h := ui.ImageSize(bitmap)
			// Bound portrait screenshots as well as wide images, without enlarging small ones.
			scale := minf(1, minf(360/w, 240/h))

			button := ui.ButtonBase().Style(s.AlignSelf(s.Start), s.Width(w*scale), s.MaxWidth(s.Percent(100)), s.AspectRatio(w/h), s.Radius(design.RadiusControl), s.Overflow(s.Clip), s.Cursor(s.CursorPointer)).Label(source.name)
			button.OnClick(a.action(func() { a.openImagePreview(c, source, bitmap) }))
			button.Children(func() { ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)) })
		})
	})
}
