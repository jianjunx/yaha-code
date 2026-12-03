package agent

import (
	"context"
	"fmt"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

func (a *App) refreshUsage() {
	if a.usageBusy || a.cli == nil || a.conn != ConnReady {
		return
	}
	cli := a.cli
	a.usageBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		limits, err := cli.ReadRateLimits(ctx)
		a.update(func() {
			if a.cli != cli {
				return
			}
			a.usageBusy = false
			if err != nil {
				a.usageErr = shortErr(err.Error())
				return
			}
			a.usage, a.usageErr = limits, ""
		})
	}()
}

func (a *App) usageButton(c *ui.Context) {
	remaining := usageRemaining(a.usage)
	tip := "Codex 用量 · 暂无数据"
	if remaining >= 0 {
		tip = fmt.Sprintf("Codex 用量 · 剩余 %.0f%%", remaining)
	}
	b := ui.ButtonBase(c).Size(30, 30).Radius(design.RadiusControl).Cursor(ui.CursorPointer).Label("Codex 用量").Tooltip(tip)
	hoverSurface(b, ui.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Icon(c, kit.Usage).FontSize(21).TextColor(design.Ink3).Draw(func(p *ui.Painter, r ui.Rect) {
			x, y := r.X+r.W/2, r.Y+r.H/2
			ring := (&ui.Path{}).Circle(x, y, 7.875)
			p.StrokePath(ring, 1.6, design.LineStrong)
			if remaining > 0 {
				p.Transform(ui.Rotation(-90), x, y, func() {
					p.StrokePath(ring.Trim(0, float32(remaining/100)), 1.6, design.Ink3)
				})
			}
		})
	})
	b.OnClick(func() {
		a.usageOpen = !a.usageOpen
		if a.usageOpen {
			a.refreshUsage()
		}
	})
	ui.PopoverBase(c, b, &a.usageOpen, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 6, 6, 0).
			Width(280).MaxWidthPercent(94).Padding(14).Radius(design.RadiusCard).
			Background(design.Surface).Border(1, design.LineStrong)
		design.Shadow(panel, 3)
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Codex 用量").FontSize(13).FontWeight(600).TextColor(design.Ink).Grow(1)
				if a.plan() != "" {
					kit.Tag(c, a.plan(), design.Ink3, design.Inset)
				}
				kit.IconButtonSized(c, kit.Refresh, 24, 12, design.Ink3, "刷新用量", a.refreshUsage).Disabled(a.usageBusy)
			})
			if a.usage.Primary != nil {
				usageWindow(c, "短期额度", a.usage.Primary)
			}
			if a.usage.Secondary != nil {
				usageWindow(c, "长期额度", a.usage.Secondary)
			}
			if a.usageErr != "" {
				ui.Text(c, "用量读取失败："+a.usageErr).FontSize(11.5).TextColor(design.Red)
			} else if a.usage.Primary == nil && a.usage.Secondary == nil {
				text := "当前账号未提供用量数据"
				if a.usageBusy {
					text = "正在读取用量…"
				} else if a.conn != ConnReady {
					text = "连接 Codex 后可查看用量"
				}
				ui.Text(c, text).FontSize(12).TextColor(design.Muted)
			}
		})
	})
}

// The tighter window limits the usable allowance; -1 means no snapshot yet.
func usageRemaining(limits codex.RateLimits) float64 {
	remaining := float64(-1)
	for _, window := range []*codex.RateWindow{limits.Primary, limits.Secondary} {
		if window != nil {
			value := max(0, min(100, 100-window.UsedPercent))
			if remaining < 0 || value < remaining {
				remaining = value
			}
		}
	}
	return remaining
}

func usageWindow(c *ui.Context, label string, window *codex.RateWindow) {
	if window.WindowDur > 0 {
		if window.WindowDur%1440 == 0 {
			label = fmt.Sprintf("%d 天额度", window.WindowDur/1440)
		} else if window.WindowDur%60 == 0 {
			label = fmt.Sprintf("%d 小时额度", window.WindowDur/60)
		} else {
			label = fmt.Sprintf("%d 分钟额度", window.WindowDur)
		}
	}
	remaining := max(0, min(100, 100-window.UsedPercent))
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			ui.Text(c, label).FontSize(12).TextColor(design.Ink2).Grow(1)
			ui.Text(c, fmt.Sprintf("剩余 %.0f%%", remaining)).FontSize(12).TextColor(design.Ink)
		})
		ui.Progress(c, remaining/100).FillWidth().Height(4)
		if window.ResetsAt > 0 {
			ui.Text(c, time.Unix(window.ResetsAt, 0).Local().Format("1月2日 15:04 重置")).FontSize(10.5).TextColor(design.Muted)
		}
	})
}
