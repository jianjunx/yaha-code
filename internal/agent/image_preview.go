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
	width, height := minf(winW-48, 1000), minf(winH-48, 740)
	stageW, stageH := width-24, height-100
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
		backdrop.Background(scrimColor())
		panel.Size(width, height).Radius(design.RadiusWindow).Background(design.Surface).
			Border(1, design.LineStrong).Label("图片预览").Clip()
		design.Shadow(panel, 4)
		ui.Column(c).Fill().PaddingX(11).Children(func() {
			ui.Row(c).Height(49).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, kit.FileImage).FontSize(15).TextColor(design.Ink3)
				ui.Text(c, p.title).FontSize(13).FontWeight(600).TextColor(design.Ink).SingleLine().Ellipsis("…").Grow(1)
				kit.IconButtonSized(c, kit.X, 28, 14, design.Ink2, "关闭预览", closePreview).Label("关闭预览")
			})
			ui.ScrollBoth(c).TrackScroll(&p.scroll).Size(stageW, stageH).ScrollbarStyle(design.PaneScrollbar).
				Radius(design.RadiusCard).Background(design.Inset).Clip().Children(func() {
				ui.Box(c).Size(maxf(stageW, imageW*p.zoom+24), maxf(stageH, imageH*p.zoom+24)).
					Center().Children(func() {
					ui.Image(c, bitmap).Size(imageW*p.zoom, imageH*p.zoom).Shrink(0).
						Fit(ui.Contain).Radius(3).Clip().Label("预览图片")
				})
			})
			ui.Row(c).Height(49).FillWidth().Gap(5).Center().Children(func() {
				kit.IconButtonSized(c, kit.Minus, 30, 14, design.Ink2, "缩小", func() { setZoom(p.zoom - .25) }).
					Label("缩小").Disabled(p.zoom <= .25)
				kit.QuietButton(c, fmt.Sprintf("%.0f%%", p.zoom*100), func() { setZoom(1) }).
					Width(60).Label("适合窗口").Tooltip("恢复适合窗口尺寸")
				kit.IconButtonSized(c, kit.Plus, 30, 14, design.Ink2, "放大", func() { setZoom(p.zoom + .25) }).
					Label("放大").Disabled(p.zoom >= 4)
			})
		})
	})
	if panel.Dismissed() {
		closePreview()
	}
}
