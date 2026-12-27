package agent

import (
	"context"
	"fmt"
	"time"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	s "github.com/egoist/mygo/style"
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
		a.post(func() {
			if a.cli != cli {
				return
			}
			a.usageBusy = false
			defer a.live.usage.refresh()
			if err != nil {
				a.usageErr = shortErr(err.Error())
				return
			}
			a.usage, a.usageErr = limits, ""
		})
	}()
}

func (a *App) usageButton() {
	remaining := usageRemaining(a.usage)
	tip := "Codex 用量 · 暂无数据"
	if remaining >= 0 {
		tip = fmt.Sprintf("Codex 用量 · 剩余 %.0f%%", remaining)
	}
	b := ui.ButtonBase().Style(s.Width(30), s.Height(30), s.Radius(design.RadiusControl), s.Cursor(s.CursorPointer)).Label("Codex 用量").Tooltip(tip)
	hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
	b.Children(func() {
		ui.Icon(kit.Usage).Style(s.FontSize(8), s.TextColor(design.Ink3))
	})
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W/2, r.Y+r.H/2
		ring := (&ui.Path{}).Circle(x, y, railIconSize/2-1)
		p.StrokePath(ring, 1.6, design.LineStrong)
		if remaining > 0 {
			p.Transform(ui.Rotation(-90).Around(x, y), func() {
				p.StrokePath(ring.Trim(0, float32(remaining/100)), 1.6, design.Ink3)
			})
		}
	})
	b.OnClick(a.live.usage.action(func() {
		a.usageOpen = !a.usageOpen
		if a.usageOpen {
			a.refreshUsage()
		}
	}))

	ui.PopoverBase(b, popoverSignal(&a.usageOpen), func(panel ui.Element) {
		panel.Style(s.Width(280), s.MaxWidth(s.Percent(94)), s.Padding(14))
		design.Popover(panel)
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text("Codex 用量").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(design.Ink), s.Grow(1))
				if a.plan() != "" {
					kit.Tag(a.plan(), design.Ink3, design.Inset)
				}
				kit.IconButtonSized(kit.Refresh, 24, 16, design.Ink3, "刷新用量", a.live.usage.action(a.refreshUsage)).Disabled(a.usageBusy)
			})
			if a.usage.Primary != nil {
				usageWindow("短期额度", a.usage.Primary)
			}
			if a.usage.Secondary != nil {
				usageWindow("长期额度", a.usage.Secondary)
			}

			if a.usageErr != "" {
				ui.Text("用量读取失败："+a.usageErr).Style(s.FontSize(11.5), s.TextColor(design.RedInk))
			} else if a.usage.Primary == nil && a.usage.Secondary == nil {
				text := "当前账号未提供用量数据"
				if a.usageBusy {
					text = "正在读取用量…"
				} else if a.conn != ConnReady {
					text = "连接 Codex 后可查看用量"
				}
				ui.Text(text).Style(s.FontSize(12), s.TextColor(design.Muted))
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 6})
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

func usageWindow(label string, window *codex.RateWindow) {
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
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			ui.Text(label).Style(s.FontSize(12), s.TextColor(design.Ink2), s.Grow(1))
			ui.Textf("剩余 %.0f%%", remaining).Style(s.FontSize(12), s.TextColor(design.Ink))
		})
		ui.ProgressBar(remaining/100).Style(s.Width(s.Fill), s.Height(4))

		if window.ResetsAt > 0 {
			ui.Text(time.Unix(window.ResetsAt, 0).Local().Format("1月2日 15:04 重置")).Style(s.FontSize(10.5), s.TextColor(design.Muted))
		}
	})
}
