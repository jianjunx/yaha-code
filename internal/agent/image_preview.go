package agent

import (
	"fmt"
	"sync/atomic"

	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

type imageLoad struct {
	path, url string
	result    atomic.Pointer[imageLoadResult]
}

type imageLoadResult struct{ bitmap *ui.Bitmap }

func (job *imageLoad) start(services ui.Services, maxSide int) {
	go func() {
		job.result.Store(&imageLoadResult{bitmap: loadMessageBitmap(job.path, job.url, maxSide)})
		services.Invalidate()
	}()
}

func (a *App) imageThumbnail(c *ui.Context, source messageAttachment, bitmap *ui.Bitmap, width, height float32, label string, remove func()) {
	cell := ui.Box(c).Size(width, height).Shrink(0)
	var unavailable bool
	if bitmap == nil {
		load := ui.Local(cell, "image-load", func() *imageLoad { return nil })
		if *load == nil || (*load).path != source.path || (*load).url != source.url {
			*load = &imageLoad{path: source.path, url: source.url}
			(*load).start(c.Services(), 512)
		}
		if result := (*load).result.Load(); result != nil {
			bitmap, unavailable = result.bitmap, result.bitmap == nil
		}
	}
	cell.Children(func() {
		var keyboardFocused bool
		if bitmap != nil {
			services := c.Services()
			thumb := ui.ButtonBase(c).Fill().Radius(design.RadiusControl).Clip().
				Background(design.Inset).Border(1, design.Line).Label(label).Cursor(ui.CursorPointer)
			thumb.OnClick(func() {
				a.openImagePreview(services, source, bitmap)
			})
			thumb.Children(func() {
				ui.Image(c, bitmap).Fill().Fit(ui.Cover)
			})
			keyboardFocused = thumb.FocusVisible()
		} else {
			status := "正在读取图片…"
			if unavailable {
				status = "图片不可用"
			}
			ui.Box(c).Fill().Radius(design.RadiusControl).Background(design.Inset).
				Center().Label(status).Tooltip(status).Children(func() {
				ui.Icon(c, kit.Layers).FontSize(15).TextColor(design.Ink3)
			})
		}
		if remove != nil {
			focus := ui.Local(cell, "remove-focus", func() ui.Handle { return ui.Handle{} })
			if !cell.Hovered() && !keyboardFocused && !focus.Focused(c) {
				return
			}
			c.Key("remove-image")
			b := ui.ButtonBase(c).Absolute().Top(-3).Right(-3).ZIndex(1).Size(16, 16).Radius(8).Bind(focus).
				Cursor(ui.CursorPointer).Label("移除图片").Tooltip("移除图片").OnClick(remove)
			hoverSurface(b, design.Ink3, design.Ink2, design.Ink3)
			b.Children(func() { ui.Icon(c, kit.X).FontSize(10).TextColor(design.Surface) })
		}
	})
}

type imagePreview struct {
	title    string
	bitmap   *ui.Bitmap
	original *imageLoad
	open     bool
	zoom     float32
	scroll   ui.ScrollState
}

func (a *App) openImagePreview(services ui.Services, source messageAttachment, bitmap *ui.Bitmap) {
	title := source.name
	if title == "" {
		title = "图片预览"
	}
	preview := &imagePreview{title: title, bitmap: bitmap, open: true, zoom: 1}
	if source.path != "" || source.url != "" {
		preview.original = &imageLoad{path: source.path, url: source.url}
		preview.original.start(services, 3072)
	}
	a.imagePreview = preview
}

func (a *App) imagePreviewDialog(c *ui.Context) {
	p := a.imagePreview
	if p == nil {
		return
	}
	bitmap := p.bitmap
	if p.original != nil {
		if result := p.original.result.Load(); result != nil && result.bitmap != nil {
			bitmap = result.bitmap
		}
	}
	winW, winH := c.Size()
	width, height := minf(winW-40, 1280), minf(winH-32, 960)
	stageW, stageH := width, height-96
	w, h := ui.ImageSize(bitmap)
	fit := minf((stageW-24)/w, (stageH-24)/h)
	imageW, imageH := w*fit, h*fit
	setZoom := func(zoom float32) {
		p.zoom = minf(maxf(zoom, .25), 4)
		p.scroll.X = maxf(0, imageW*p.zoom+24-stageW) / 2
		p.scroll.Y = maxf(0, imageH*p.zoom+24-stageH) / 2
	}
	closePreview := func() { a.imagePreview = nil }
	panel := ui.DialogBase(c, &p.open, func(backdrop, panel ui.Element) {
		// Only the controls have a surface. Keep the conversation visible
		// through the same scrim on both sides of the image.
		opacity := float32(.74)
		if design.DarkMode() {
			opacity = .56
		}
		backdrop.Background(ui.RGBA(10, 13, 19, opacity))
		panel.Size(width, height).Background(ui.Transparent).Label("图片预览")
		ink := ui.Hex("#f5f6f8")
		controls := ui.RGBA(24, 27, 34, .84)
		edge := ui.RGBA(255, 255, 255, .15)
		control := func(icon *ui.SVG, label string, action func()) ui.Element {
			b := ui.ButtonBase(c).Size(32, 32).Radius(16).Center().Label(label).Tooltip(label).Cursor(ui.CursorPointer)
			hoverSurface(b, ui.Transparent, ui.RGBA(255, 255, 255, .13), ui.RGBA(255, 255, 255, .2))
			b.Children(func() { ui.Icon(c, icon).FontSize(15).TextColor(ink) })
			return b.OnClick(action)
		}
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).Height(48).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, kit.FileImage).FontSize(16).TextColor(ink)
				ui.Text(c, p.title).FontSize(13).FontWeight(500).TextColor(ink).SingleLine().Ellipsis("…").Grow(1)
				ui.Box(c).Radius(17).Border(1, edge).Background(controls).Children(func() {
					control(kit.X, "关闭预览", closePreview)
				})
			})
			ui.ScrollBoth(c).TrackScroll(&p.scroll).Size(stageW, stageH).ScrollbarStyle(design.PaneScrollbar).
				Background(ui.Transparent).Clip().Children(func() {
				ui.Box(c).Size(maxf(stageW, imageW*p.zoom+24), maxf(stageH, imageH*p.zoom+24)).
					Center().Children(func() {
					ui.Image(c, bitmap).Size(imageW*p.zoom, imageH*p.zoom).Shrink(0).
						Fit(ui.Contain).Radius(6).Clip().Label("预览图片")
				})
			})
			ui.Row(c).Height(48).FillWidth().Center().Children(func() {
				ui.Row(c).Padding(3, 5).Gap(3).AlignItems(ui.Center).Radius(20).Background(controls).Border(1, edge).
					Shadow(0, 3, 10, -2, ui.RGBA(0, 0, 0, .24)).Children(func() {
					control(kit.Minus, "缩小", func() { setZoom(p.zoom - .25) }).Disabled(p.zoom <= .25)
					reset := ui.ButtonBase(c).Size(60, 30).Center().Radius(10).Label("适合窗口").Tooltip("恢复适合窗口尺寸").Cursor(ui.CursorPointer)
					hoverSurface(reset, ui.Transparent, ui.RGBA(255, 255, 255, .13), ui.RGBA(255, 255, 255, .2))
					reset.OnClick(func() { setZoom(1) }).Children(func() {
						ui.Text(c, fmt.Sprintf("%.0f%%", p.zoom*100)).Font(design.Mono).FontSize(12).TextColor(ink)
					})
					control(kit.Plus, "放大", func() { setZoom(p.zoom + .25) }).Disabled(p.zoom >= 4)
				})
			})
		})
	})
	if panel.Dismissed() {
		closePreview()
	}
}

// replyImage shares the attachment decoder and preview, but keeps the whole
// image visible at its native aspect ratio within the conversation column.
func (a *App) replyImage(c *ui.Context, source messageAttachment) {
	cell := ui.Column(c).FillWidth().Margin(4, 0)
	load := ui.Local(cell, "reply-image", func() *imageLoad { return nil })
	services := c.Services()
	if *load == nil || (*load).path != source.path || (*load).url != source.url {
		*load = &imageLoad{path: source.path, url: source.url}
		(*load).start(services, 1536)
	}
	result := (*load).result.Load()
	cell.Children(func() {
		if result == nil || result.bitmap == nil {
			label := "正在读取图片…"
			if result != nil {
				label = source.name + " · 图片不可用"
			}
			ui.Text(c, label).FontSize(12).TextColor(design.Muted)
			return
		}
		bitmap := result.bitmap
		w, h := ui.ImageSize(bitmap)
		// Bound portrait screenshots as well as wide images, without enlarging small ones.
		scale := minf(1, minf(360/w, 240/h))
		button := ui.ButtonBase(c).AlignSelf(ui.Start).Width(w * scale).MaxWidthPercent(100).AspectRatio(w / h).
			Radius(design.RadiusControl).Clip().Label(source.name).Cursor(ui.CursorPointer)
		button.OnClick(func() { a.openImagePreview(services, source, bitmap) })
		button.Children(func() { ui.Image(c, bitmap).Fill().Fit(ui.Contain) })
	})
}
