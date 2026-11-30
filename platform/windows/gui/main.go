//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"

	"ykvera/internal/windriver"
)

func main() {
	runtime.LockOSThread()
	app := newApp()
	app.wnd.RunAsMain()
}

type app struct {
	wnd *ui.Main

	driver  *ui.Static
	yubiKey *ui.Static
	helper  *ui.Static

	volumes *ui.ListView
	log     *ui.Edit

	createBtn  *ui.Button
	mountBtn   *ui.Button
	passwdBtn  *ui.Button
	permsBtn   *ui.Button
	refreshBtn *ui.Button
	quitBtn    *ui.Button
}

func newApp() *app {
	a := &app{}

	a.wnd = ui.NewMain(
		ui.OptsMain().
			Title("ykVera").
			Center(true).
			Size(ui.Dpi(920, 680)).
			Style(co.WS_OVERLAPPEDWINDOW | co.WS_VISIBLE),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("ykVera").
			Position(ui.Dpi(20, 18)),
	)
	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("VeraCrypt volumes unlocked by a YubiKey").
			Position(ui.Dpi(20, 50)),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("Driver").
			Position(ui.Dpi(20, 92)),
	)
	a.driver = ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("checking...").
			Position(ui.Dpi(20, 114)),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("YubiKey").
			Position(ui.Dpi(320, 92)),
	)
	a.yubiKey = ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("not checked").
			Position(ui.Dpi(320, 114)),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("Helper").
			Position(ui.Dpi(620, 92)),
	)
	a.helper = ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("not found").
			Position(ui.Dpi(620, 114)),
	)

	a.refreshBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Refresh").
			Position(ui.Dpi(800, 100)).
			Width(ui.DpiX(90)),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("Mounted volumes").
			Position(ui.Dpi(20, 150)),
	)

	a.volumes = ui.NewListView(a.wnd,
		ui.OptsListView().
			Position(ui.Dpi(20, 172)).
			Size(ui.Dpi(880, 280)).
			Column("Volume", ui.DpiX(300)).
			Column("Mount point", ui.DpiX(220)).
			Column("Device", ui.DpiX(220)).
			Column("Read-only", ui.DpiX(100)),
	)

	a.createBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Create...").
			Position(ui.Dpi(20, 470)).
			Width(ui.DpiX(100)),
	)
	a.mountBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Mount...").
			Position(ui.Dpi(130, 470)).
			Width(ui.DpiX(100)),
	)
	a.passwdBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Change password...").
			Position(ui.Dpi(240, 470)).
			Width(ui.DpiX(150)),
	)
	a.permsBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Permissions...").
			Position(ui.Dpi(400, 470)).
			Width(ui.DpiX(120)),
	)
	a.quitBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Quit").
			Position(ui.Dpi(810, 470)).
			Width(ui.DpiX(90)),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("Log").
			Position(ui.Dpi(20, 512)),
	)

	a.log = ui.NewEdit(a.wnd,
		ui.OptsEdit().
			Position(ui.Dpi(20, 534)).
			Width(ui.DpiX(880)).
			Height(ui.DpiY(110)).
			CtrlStyle(co.ES_MULTILINE|co.ES_READONLY|co.ES_AUTOVSCROLL).
			WndStyle(co.WS_CHILD|co.WS_VISIBLE|co.WS_VSCROLL),
	)

	a.events()
	return a
}

func (a *app) events() {
	a.wnd.On().WmCreate(func(_ ui.WmCreate) int {
		a.logf("ykVera for Windows (native Win32 GUI).")
		a.refresh()
		return 0
	})

	a.refreshBtn.On().BnClicked(func() { a.refresh() })
	a.createBtn.On().BnClicked(func() { a.notYet("Create") })
	a.mountBtn.On().BnClicked(func() { a.notYet("Mount") })
	a.passwdBtn.On().BnClicked(func() { a.notYet("Change password") })
	a.permsBtn.On().BnClicked(func() { a.notYet("Permissions") })
	a.quitBtn.On().BnClicked(func() { _ = a.wnd.Hwnd().DestroyWindow() })
}

func (a *app) refresh() {
	driver := "not installed"
	if _, err := os.Stat(driverPath()); err == nil {
		driver = "driver file present"
	}

	if status, err := windriver.Query(""); err == nil {
		switch {
		case status.Running:
			driver = fmt.Sprintf("running (driver 0x%04x)", status.Version)
		case status.ServiceExists:
			driver = "service installed, not running"
		}
	} else {
		a.logf("Driver service query: %v", err)
	}

	helper := "not found"
	if path := helperPath(); path != "" {
		helper = filepath.Base(path)
	}

	a.driver.SetTextAndResize(driver)
	a.yubiKey.SetTextAndResize("HID probe not wired up yet")
	a.helper.SetTextAndResize(helper)
	a.logf("Probe: %s; helper: %s", driver, helper)
}

func (a *app) notYet(action string) {
	a.logf("%s is not implemented in this scaffold yet.", action)
}

func (a *app) logf(format string, args ...any) {
	line := fmt.Sprintf("%s  %s\r\n",
		time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
	a.log.SetText(a.log.Text() + line)
}

func driverPath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "drivers", "veracrypt.sys")
}

func helperPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, name := range []string{"ykvera-helper.exe", "ykvera.exe"} {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}
