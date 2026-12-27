package agent

import (
	"github.com/egoist/mygo"
)

// The app's menu bar. The system menus are ours, item by item, with one
// rule: nothing here answers ⌘W with the window's own close. The native
// Close item runs performClose:, which shuts the window — and with it the
// app — instead of closing the tab the strip shows, so 关闭标签 is a plain
// item that calls the same handler ⌘W does. The Window menu keeps the
// system's minimize and zoom, which nothing of ours replaces.

// The system menus are written out item by item rather than taken as
// {Role: RoleEditMenu} & co: MyGo ships one locale catalog (English), so a
// role menu's own title and items come out in English next to the app's
// Chinese ones. An item keeps its native behavior through its Role — the
// platform menu binds the selector from the role and the key equivalent
// from the role's default — so labeling them in Chinese changes only the
// words, never what 撤销 or ⌘M do. 服务 is left out on purpose: without a
// submenu of its own it is an item that answers nothing.

// menuAction turns one of the app's handlers into a menu item's click.
// The menu calls it on the main thread, the thread the UI lives on.
func (a *App) menuAction(fn func()) func(*mygo.MenuItem, *mygo.Window) {
	return a.localMenuAction(func() { fn(); a.refresh() })
}

func (a *App) localMenuAction(fn func()) func(*mygo.MenuItem, *mygo.Window) {
	return func(_ *mygo.MenuItem, win *mygo.Window) {
		fn()
		// Native menu actions do not pass through the UI's input redraw.
		if win == nil {
			win = a.win
		}
		if win != nil {
			win.Invalidate()
		}
	}
}

func (a *App) installMenu() {
	sep := &mygo.MenuItem{Type: mygo.MenuItemSeparator}
	name := mygo.App.Name()
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Label: name, Submenu: []*mygo.MenuItem{
			{Label: "关于 " + name, Role: mygo.RoleAbout},
			sep,
			{Label: "隐藏 " + name, Role: mygo.RoleHide},
			{Label: "隐藏其他", Role: mygo.RoleHideOthers},
			{Label: "全部显示", Role: mygo.RoleUnhide},
			sep,
			{Label: "退出 " + name, Role: mygo.RoleQuit},
		}},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{ID: "file.newTask", Label: "新建任务", Accelerator: "CmdOrCtrl+N",
				Click: a.menuAction(a.newThread)},
			{ID: "file.openFolder", Label: "打开文件夹…", Accelerator: "CmdOrCtrl+O",
				Click: a.menuAction(a.pickFolder)},
			sep,
			{ID: "file.save", Label: "保存", Accelerator: "CmdOrCtrl+S",
				Click: a.localMenuAction(a.saveActiveFile)},
			{ID: "file.closeTab", Label: "关闭标签", Accelerator: "CmdOrCtrl+W",
				Click: a.menuAction(func() { a.closeTab(a.tabIndex) })},
		}},
		{Label: "编辑", Submenu: []*mygo.MenuItem{
			{Label: "撤销", Role: mygo.RoleUndo},
			{Label: "重做", Role: mygo.RoleRedo},
			sep,
			{Label: "剪切", Role: mygo.RoleCut},
			{Label: "复制", Role: mygo.RoleCopy},
			{Label: "粘贴", Role: mygo.RolePaste},
			{Label: "粘贴并匹配样式", Role: mygo.RolePasteAndMatchStyle},
			{Label: "删除", Role: mygo.RoleDelete},
			{Label: "全选", Role: mygo.RoleSelectAll},
			sep,
			{Label: "语音", Submenu: []*mygo.MenuItem{
				{Label: "开始朗读", Role: mygo.RoleStartSpeaking},
				{Label: "停止朗读", Role: mygo.RoleStopSpeaking},
			}},
		}},
		{Label: "显示", Submenu: []*mygo.MenuItem{
			{ID: "view.explorer", Label: "资源管理器", Accelerator: "CmdOrCtrl+B",
				Click: a.menuAction(func() { a.togglePanel(PanelExplorer) })},
			{ID: "view.search", Label: "搜索", Accelerator: "Shift+CmdOrCtrl+F",
				Click: a.menuAction(func() { a.togglePanel(PanelSearch) })},
			{ID: "view.git", Label: "版本", Accelerator: "CmdOrCtrl+Shift+G",
				Click: a.menuAction(func() { a.togglePanel(PanelGit) })},
			{ID: "view.terminal", Label: "终端", Accelerator: "Ctrl+`",
				Click: a.localMenuAction(a.toggleTerminal)},
			sep,
			{ID: "view.appearance", Label: "切换外观", Accelerator: "Shift+CmdOrCtrl+L",
				Click: a.menuAction(a.toggleAppearance)},
			sep,
			{ID: "view.settings", Label: "设置…", Accelerator: "CmdOrCtrl+,",
				Click: a.menuAction(a.toggleSettings)},
		}},
		{Label: "窗口", Submenu: []*mygo.MenuItem{
			{Label: "最小化", Role: mygo.RoleMinimize},
			{Label: "缩放", Role: mygo.RoleZoom},
			sep,
			{Label: "前置全部窗口", Role: mygo.RoleFront},
		}},
	}))
}
