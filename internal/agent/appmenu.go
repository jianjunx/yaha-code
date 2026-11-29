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

// menuAction turns one of the app's handlers into a menu item's click.
// The menu calls it on the main thread, the thread the UI lives on.
func (a *App) menuAction(fn func()) func(*mygo.MenuItem, *mygo.Window) {
	return func(*mygo.MenuItem, *mygo.Window) { fn() }
}

func (a *App) installMenu() {
	sep := &mygo.MenuItem{Type: mygo.MenuItemSeparator}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		// The app menu is the system's: About, Hide, Quit and the rest.
		{Role: mygo.RoleAppMenu},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{ID: "file.newTask", Label: "新建任务", Accelerator: "CmdOrCtrl+N",
				Click: a.menuAction(a.newThread)},
			{ID: "file.openFolder", Label: "打开文件夹…", Accelerator: "CmdOrCtrl+O",
				Click: a.menuAction(a.pickFolder)},
			sep,
			{ID: "file.save", Label: "保存", Accelerator: "CmdOrCtrl+S",
				Click: a.menuAction(a.saveActiveFile)},
			{ID: "file.closeTab", Label: "关闭标签", Accelerator: "CmdOrCtrl+W",
				Click: a.menuAction(func() { a.closeTab(a.tabIndex) })},
		}},
		// The edit menu stays the system's: the standard commands of a
		// text field, in the language the app shows for.
		{Role: mygo.RoleEditMenu},
		{Label: "显示", Submenu: []*mygo.MenuItem{
			{ID: "view.explorer", Label: "资源管理器", Accelerator: "CmdOrCtrl+B",
				Click: a.menuAction(func() { a.togglePanel(PanelExplorer) })},
			{ID: "view.search", Label: "搜索", Accelerator: "Shift+CmdOrCtrl+F",
				Click: a.menuAction(func() { a.togglePanel(PanelSearch) })},
			{ID: "view.git", Label: "版本", Accelerator: "CmdOrCtrl+Shift+G",
				Click: a.menuAction(func() { a.togglePanel(PanelGit) })},
			{ID: "view.terminal", Label: "终端", Accelerator: "CmdOrCtrl+J",
				Click: a.menuAction(a.toggleTerminal)},
			sep,
			{ID: "view.appearance", Label: "切换外观", Accelerator: "Shift+CmdOrCtrl+L",
				Click: a.menuAction(a.toggleAppearance)},
			sep,
			{ID: "view.settings", Label: "设置…", Accelerator: "CmdOrCtrl+,",
				Click: a.menuAction(func() { a.openSettings(0) })},
		}},
		{Role: mygo.RoleWindowMenu},
	}))
}
