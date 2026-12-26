package agent

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"my-codex/internal/agentapi"
	"my-codex/internal/agentinstall"
	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"
)

// Owned by the window so closing and reopening the picker never starts a
// second installation or loses the result of the first one.
type engineUpdate struct {
	current, latest         string
	checking, busy, restart bool
	nextCheck               time.Time
	failure                 string
}

func (a *App) engineRow(k agentapi.Kind) {
	ready := a.agentReady(k)
	u := a.engineUpdates[k]
	if u == nil {
		u = &engineUpdate{}
	}
	name := agentLabel(k)
	ink := design.Ink
	if !ready {
		ink = design.Muted
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Align(s.Center), s.Gap(6), s.Padding(0, 4, 0, 4)).Children(func() {
		b := ui.ButtonBase().Style(s.Grow(1), s.Height(32), s.Justify(s.Start), s.Radius(design.RadiusControl), s.Padding(0, 6, 0, 6), s.Gap(7), s.Align(s.Center)).Label(name).Disabled(!ready).DimDisabled(false)
		if ready {
			b.Style(s.Cursor(s.CursorPointer)).AccessSelected(a.agent == k)
			hoverSurface(b, s.Transparent, design.Hover, design.Hover2)
			b.OnClick(a.action(func() { a.agentPickerOpen = false; a.selectAgent(k) }))
		}
		if u.current != "" {
			b.Tooltip(name + " " + u.current)
		}
		b.Children(func() {
			if ready && a.agent == k {
				ui.Icon(kit.Check).Style(s.FontSize(12), s.TextColor(ink))
			} else {
				ui.Box().Style(s.Width(12))
			}
			ui.Icon(engineIcon(k)).Style(s.FontSize(15), s.TextColor(ink))
			ui.Text(name).Style(s.FontSize(design.SizeMD), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
		})
		action := "安装"
		if ready {
			action = "升级"
		}

		switch {
		case u.busy:
			ui.Box().Style(s.Width(48), s.Height(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(15), s.Height(15), s.TextColor(design.AccentInk)).Label("正在" + action + name)
			})
		case u.restart:
			ui.Text("重启生效").Style(s.FontSize(design.SizeSM), s.TextColor(design.Ink2)).Tooltip("已升级至 " + u.latest)
		case a.conn != ConnConnecting && (!ready || agentinstall.Newer(u.latest, u.current)):
			button := ui.ButtonBase().Style(s.Width(48), s.Height(24), s.Align(s.Center), s.Justify(s.Center), s.Radius(design.RadiusChip), s.Cursor(s.CursorPointer)).Label(action + name)
			fg := design.OnAccent
			if ready {
				fg = design.Ink
				hoverSurface(button, design.Field, design.Hover, design.Hover2)
			} else {
				hoverSurface(button, design.Accent, design.AccentHover, design.AccentPressed)
			}
			button.OnClick(a.action(func() { a.installEngine(k) }))
			if ready {
				button.Tooltip(u.current + " → " + u.latest + "，重启后生效")
			} else {
				button.Tooltip("通过 npm 全局安装，权限不足时改用应用目录")
			}
			button.Children(func() { ui.Text(action).Style(s.FontSize(design.SizeSM), s.FontWeight(500), s.TextColor(fg)) })
		}
	})

	if u.failure != "" {
		ui.Text(u.failure).Style(s.FontSize(11.5), s.TextColor(design.RedInk), s.MaxLines(2), s.Padding(0, 8, 0, 8)).Tooltip(u.failure)
	}
}

func (a *App) updateFor(k agentapi.Kind) *engineUpdate {
	if a.engineUpdates == nil {
		a.engineUpdates = make(map[agentapi.Kind]*engineUpdate)
	}
	if a.engineUpdates[k] == nil {
		a.engineUpdates[k] = &engineUpdate{}
	}
	return a.engineUpdates[k]
}

func (a *App) checkEngineUpdates() {
	for _, k := range engineKinds {
		cli := a.backends[k]
		if cli == nil || cli.BinaryPath() == "" || agentinstall.Override(k) != "" {
			continue
		}
		u := a.updateFor(k)
		if u.checking || u.busy || u.restart || time.Now().Before(u.nextCheck) {
			continue
		}
		u.checking = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			current, latest, err := agentinstall.Check(ctx, k, cli.BinaryPath())
			a.update(func() {
				u.checking = false
				if u.busy || u.restart || a.backends[k] != cli {
					return
				}
				if err != nil {
					u.nextCheck = time.Now().Add(time.Minute)
					return
				}
				u.current, u.latest = current, latest
				u.nextCheck = time.Now().Add(30 * time.Minute)
			})
		}()
	}
}

func (a *App) installEngine(k agentapi.Kind) {
	u := a.updateFor(k)
	upgrade := a.agentReady(k)
	if u.busy || u.restart || upgrade && !agentinstall.Newer(u.latest, u.current) {
		return
	}
	u.busy, u.failure = true, ""
	dir, want := a.cwd, u.latest
	var active string
	if upgrade {
		active = a.backends[k].BinaryPath()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		path, version, err := agentinstall.Install(ctx, k, want, active)
		suffix := ""
		if err == nil && agentinstall.Private(k, path) {
			suffix = "（全局权限不足，仅安装在应用目录）"
		}
		var cli agentapi.Backend
		var live, archived []codex.SessionInfo
		if err == nil && !upgrade {
			cli, err = a.startEngine(k, dir, path)
			if err == nil {
				listCtx, stop := context.WithTimeout(ctx, 30*time.Second)
				live, _ = cli.ListThreads(listCtx, false, 80)
				archived, _ = cli.ListThreads(listCtx, true, 40)
				stop()
			}
		}
		a.update(func() {
			u.busy = false
			if err != nil {
				u.failure = shortErr(err.Error())
				a.setNotice(agentLabel(k) + " 操作失败：" + u.failure)
				return
			}
			u.latest = version
			if upgrade {
				u.restart = true
				a.setNotice(agentLabel(k) + " 已升级至 " + version + suffix + "，重启后生效")
				return
			}
			if a.backends[k] != nil {
				go cli.Close()
				return
			}
			u.current = version
			u.nextCheck = time.Now().Add(30 * time.Minute)
			a.backends[k] = cli
			a.applyPreferences(k)
			for i := len(live) - 1; i >= 0; i-- {
				info := live[i]
				info.Agent = string(k)
				a.ensureSession(info)
				a.touch(info.ID)
			}
			for _, info := range archived {
				info.Agent = string(k)
				a.archived = append(a.archived, info)
			}
			if a.cli == nil {
				a.conn, a.engineMissing, a.errText = ConnReady, false, ""
				a.switchEngine(k)
				a.saveState()
			} else {
				a.refreshAgentInfo(k)
			}
			a.setNotice(agentLabel(k) + " " + version + " 已安装" + suffix)
		})
	}()
}
