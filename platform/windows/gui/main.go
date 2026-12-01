//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"

	"ykvera/internal/winioctl"
	"ykvera/internal/winmount"
	"ykvera/internal/yk"
)

const buildVersion = "1.0.0"

func main() {
	runtime.LockOSThread()
	app := newApp()
	app.wnd.RunAsMain()
}

type app struct {
	wnd *ui.Main

	yubiKey *ui.Static
	status  *ui.Edit
	volumes *ui.ListView
	log     *ui.Edit

	createBtn  *ui.Button
	mountBtn   *ui.Button
	passwdBtn  *ui.Button
	permsBtn   *ui.Button
	refreshBtn *ui.Button
	quitBtn    *ui.Button

	busy       atomic.Bool
	refreshing atomic.Bool
}

func newApp() *app {
	a := &app{}

	a.wnd = ui.NewMain(
		ui.OptsMain().
			Title("ykVera").
			Center(true).
			Size(ui.Dpi(700, 600)).
			Style(co.WS_OVERLAPPEDWINDOW | co.WS_VISIBLE),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("ykVera").
			Position(ui.Dpi(20, 14)),
	)
	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("VeraCrypt volumes unlocked by a YubiKey").
			Position(ui.Dpi(20, 40)),
	)
	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("Build "+buildVersion).
			Position(ui.Dpi(600, 14)),
	)
	a.yubiKey = ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("YubiKey not checked").
			Position(ui.Dpi(20, 62)),
	)

	a.status = newReadOnlyBox(a.wnd, 20, 88, 660, 40)
	a.status.SetText("Ready.")

	a.createBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Create...").
			Position(ui.Dpi(20, 138)).
			Width(ui.DpiX(150)),
	)
	a.mountBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Mount").
			Position(ui.Dpi(178, 138)).
			Width(ui.DpiX(150)),
	)
	a.passwdBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Change password...").
			Position(ui.Dpi(336, 138)).
			Width(ui.DpiX(150)),
	)
	a.permsBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Permissions...").
			Position(ui.Dpi(494, 138)).
			Width(ui.DpiX(166)),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("Mounted volumes").
			Position(ui.Dpi(20, 188)),
	)
	a.volumes = ui.NewListView(a.wnd,
		ui.OptsListView().
			Position(ui.Dpi(20, 208)).
			Size(ui.Dpi(660, 150)).
			Column("Volume", ui.DpiX(360)).
			Column("Mount point", ui.DpiX(240)).
			Column("Read-only", ui.DpiX(60)),
	)

	ui.NewStatic(a.wnd,
		ui.OptsStatic().
			Text("Log").
			Position(ui.Dpi(20, 368)),
	)
	a.log = newReadOnlyBox(a.wnd, 20, 388, 660, 150)

	a.refreshBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Refresh").
			Position(ui.Dpi(540, 550)).
			Width(ui.DpiX(90)),
	)
	a.quitBtn = ui.NewButton(a.wnd,
		ui.OptsButton().
			Text("Quit").
			Position(ui.Dpi(640, 550)).
			Width(ui.DpiX(60)),
	)

	a.events()
	return a
}

func (a *app) events() {
	a.wnd.On().WmCreate(func(_ ui.WmCreate) int {
		a.logf("ykVera for Windows, build %s", buildVersion)
		a.refreshAsync(true)
		go a.autoRefresh()
		return 0
	})

	a.createBtn.On().BnClicked(func() { a.openCreate() })
	a.mountBtn.On().BnClicked(func() { a.openMount() })
	a.passwdBtn.On().BnClicked(func() { a.openChangePassword() })
	a.permsBtn.On().BnClicked(func() { a.openPermissions() })
	a.refreshBtn.On().BnClicked(func() { a.refreshAsync(true) })
	a.quitBtn.On().BnClicked(func() { _ = a.wnd.Hwnd().DestroyWindow() })
}

func newReadOnlyBox(parent ui.Parent, x, y, w, h int) *ui.Edit {
	return ui.NewEdit(parent,
		ui.OptsEdit().
			Position(ui.Dpi(x, y)).
			Width(ui.DpiX(w)).
			Height(ui.DpiY(h)).
			CtrlStyle(co.ES_MULTILINE|co.ES_READONLY|co.ES_AUTOVSCROLL).
			WndStyle(co.WS_CHILD|co.WS_VISIBLE|co.WS_VSCROLL),
	)
}

func (a *app) autoRefresh() {
	ticker := time.NewTicker(2500 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		a.refreshAsync(false)
	}
}

func (a *app) refreshAsync(verbose bool) {
	if a.busy.Load() || !a.refreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.refreshing.Store(false)

		present := yk.Present()
		driverStatus := "Driver: not running."
		var volumes []winioctl.Volume

		if driver, err := winioctl.Open(); err == nil {
			if version, err := driver.Version(); err == nil {
				driverStatus = fmt.Sprintf("Driver running (version 0x%04x).", version)
			}
			if list, err := winmount.List(driver); err == nil {
				volumes = list
			} else {
				driverStatus += " List error: " + err.Error()
			}
			driver.Close()
		}

		a.wnd.UiThread(func() {
			if present {
				a.yubiKey.SetTextAndResize("YubiKey found")
			} else {
				a.yubiKey.SetTextAndResize("YubiKey not found")
			}
			if !a.busy.Load() {
				a.status.SetText(driverStatus)
			}
			a.volumes.DeleteAllItems()
			for _, volume := range volumes {
				readOnly := ""
				a.volumes.AddItem(volume.Volume, volume.DriveLetter, readOnly)
			}
			if verbose {
				a.logf("Refresh: %s, %d mounted", driverStatus, len(volumes))
			}
		})
	}()
}

func (a *app) logf(format string, args ...any) {
	line := fmt.Sprintf("%s  %s\r\n",
		time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
	a.log.SetText(a.log.Text() + line)
}

func (a *app) setStatus(text string) {
	a.status.SetText(strings.TrimSpace(text))
}

func (a *app) startOperation(
	modal *ui.Modal,
	status *ui.Edit,
	cancelBtn, primaryBtn *ui.Button,
	fn func(setStatus func(string)) error,
	onSuccess func(),
) {
	if !a.busy.CompareAndSwap(false, true) {
		return
	}
	cancelBtn.Hwnd().EnableWindow(false)
	primaryBtn.Hwnd().EnableWindow(false)
	status.SetText("Working...")

	go func() {
		err := fn(func(text string) {
			modal.UiThread(func() { status.SetText(strings.TrimSpace(text)) })
		})
		modal.UiThread(func() {
			a.busy.Store(false)
			if err != nil {
				status.SetText(err.Error())
				cancelBtn.Hwnd().EnableWindow(true)
				primaryBtn.Hwnd().EnableWindow(true)
				a.logf("error: %v", err)
				return
			}
			closeModal(modal)
			a.logf("done")
			if onSuccess != nil {
				onSuccess()
			}
			a.refreshAsync(false)
		})
	}()
}
