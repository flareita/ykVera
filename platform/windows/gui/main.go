//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"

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

type statusKind int

const (
	statusInfo statusKind = iota
	statusOK
	statusWarn
	statusError
)

// Dashboard geometry, in 96-DPI units. Cards are painted in WM_PAINT; the
// controls sit on top of them.
const (
	winW = 700
	winH = 608

	statusCardY = 80
	statusCardH = 52
	actionsY    = 144
	volCardY    = 196
	volCardH    = 198
	logCardY    = 406
	logCardH    = 154
	footerY     = 570
)

type app struct {
	wnd   *ui.Main
	theme *theme
	skin  *skin

	yubiKey   *ui.Static
	status    *ui.Edit
	volCount  *ui.Static
	volumes   *ui.ListView
	volHint   *ui.Static
	log       *ui.Edit
	lastFetch string

	createBtn  *ui.Button
	mountBtn   *ui.Button
	passwdBtn  *ui.Button
	permsBtn   *ui.Button
	unmountBtn *ui.Button
	refreshBtn *ui.Button
	quitBtn    *ui.Button

	yubiKeyPresent bool
	statusKind     statusKind

	busy       atomic.Bool
	refreshing atomic.Bool
}

func newApp() *app {
	a := &app{theme: newTheme()}
	a.skin = a.theme.newSkin(colorWindow)
	s, f := a.skin, a.theme.fonts

	a.wnd = ui.NewMain(
		ui.OptsMain().
			Title("ykVera").
			Center(true).
			Size(ui.Dpi(winW, winH)).
			ClassBrush(a.theme.brush(colorWindow)).
			Style(co.WS_CAPTION | co.WS_SYSMENU | co.WS_MINIMIZEBOX |
				co.WS_CLIPCHILDREN | co.WS_VISIBLE),
	)

	// Header
	s.label(a.wnd, "ykVera", 20, 10, 200, 38, f.title, colorText, colorWindow, co.SS_LEFT)
	a.yubiKey = s.label(a.wnd, "Looking for a YubiKey...", 34, 50, 300, 20,
		f.body, colorSecondary, colorWindow, co.SS_LEFT)
	s.label(a.wnd, "Build "+buildVersion, 520, 18, 160, 18,
		f.small, colorSecondary, colorWindow, co.SS_RIGHT)

	// Status card
	a.status = ui.NewEdit(a.wnd,
		ui.OptsEdit().
			Position(ui.Dpi(48, statusCardY+9)).
			Width(ui.DpiX(620)).
			Height(ui.DpiY(statusCardH-16)).
			CtrlStyle(co.ES_MULTILINE|co.ES_READONLY).
			WndExStyle(co.WS_EX_LEFT),
	)
	s.text(a.status, f.body, colorText, colorCard)
	a.status.SetText("Ready.")

	// Actions
	const btnW, btnGap = 159, 8
	x := 20
	a.createBtn = s.button(a.wnd, buttonBrown, "Create...", x, actionsY, btnW, 38, colorWindow)
	x += btnW + btnGap
	a.mountBtn = s.button(a.wnd, buttonPrimary, "Mount...", x, actionsY, btnW, 38, colorWindow)
	x += btnW + btnGap
	a.passwdBtn = s.button(a.wnd, buttonBrown, "Change password...", x, actionsY, btnW, 38, colorWindow)
	x += btnW + btnGap
	a.permsBtn = s.button(a.wnd, buttonBrown, "Permissions...", x, actionsY, btnW, 38, colorWindow)

	// Mounted volumes card
	s.label(a.wnd, "Mounted volumes", 34, volCardY+12, 200, 22, f.heading, colorText, colorCard, co.SS_LEFT)
	a.volCount = s.label(a.wnd, "", 220, volCardY+15, 200, 18, f.small, colorSecondary, colorCard, co.SS_LEFT)
	a.unmountBtn = s.button(a.wnd, buttonBrown, "Unmount", 548, volCardY+9, 120, 28, colorCard)
	a.volumes = ui.NewListView(a.wnd,
		ui.OptsListView().
			Position(ui.Dpi(32, volCardY+44)).
			Size(ui.Dpi(636, 120)).
			CtrlStyle(co.LVS_REPORT|co.LVS_NOSORTHEADER|co.LVS_SHOWSELALWAYS|co.LVS_SINGLESEL).
			CtrlExStyle(co.LVS_EX_FULLROWSELECT|co.LVS_EX_DOUBLEBUFFER).
			WndExStyle(co.WS_EX_LEFT).
			Column("Drive", ui.DpiX(70)).
			Column("Volume", ui.DpiX(460)).
			Column("Size", ui.DpiX(90)),
	)
	s.text(a.volumes, f.body, colorText, colorCard)
	a.volHint = s.label(a.wnd, "", 34, volCardY+volCardH-30, 630, 18,
		f.small, colorSecondary, colorCard, co.SS_LEFT)

	// Log card
	s.label(a.wnd, "Log", 34, logCardY+12, 200, 22, f.heading, colorText, colorCard, co.SS_LEFT)
	a.log = newReadOnlyBox(a.wnd, 32, logCardY+40, 636, logCardH-50, false)
	s.text(a.log, f.mono, colorText, colorCard)

	// Footer
	a.refreshBtn = s.button(a.wnd, buttonPlain, "Refresh", 492, footerY, 90, 28, colorWindow)
	a.quitBtn = s.button(a.wnd, buttonPlain, "Quit", 590, footerY, 90, 28, colorWindow)

	a.events()
	return a
}

func (a *app) events() {
	a.skin.attach(a.wnd, func() {
		a.volumes.Hwnd().SendMessage(co.LVM_SETBKCOLOR, 0, win.LPARAM(colorCard))
		a.volumes.Hwnd().SendMessage(co.LVM_SETTEXTBKCOLOR, 0, win.LPARAM(colorCard))
		a.updateVolumeControls()
		a.logf("ykVera for Windows, build %s", buildVersion)
		a.refreshAsync(true)
		go a.autoRefresh()
	})

	a.wnd.On().WmPaint(func() {
		hwnd := a.wnd.Hwnd()
		var ps win.PAINTSTRUCT
		hdc, err := hwnd.BeginPaint(&ps)
		if err != nil {
			return
		}
		defer hwnd.EndPaint(&ps)

		t := a.theme
		t.card(hdc, 20, statusCardY, 660, statusCardH)
		t.card(hdc, 20, volCardY, 660, volCardH)
		t.card(hdc, 20, logCardY, 660, logCardH)

		yubiColor := colorRed
		if a.yubiKeyPresent {
			yubiColor = colorGreen
		}
		t.dot(hdc, 25, 60, 8, yubiColor)
		t.dot(hdc, 35, statusCardY+19, 10, statusColor(a.statusKind))
	})

	a.volumes.On().NmCustomDraw(func(p *win.NMLVCUSTOMDRAW) co.CDRF {
		switch p.Nmcd.DwDrawStage {
		case co.CDDS_PREPAINT:
			return co.CDRF_NOTIFYITEMDRAW
		case co.CDDS_ITEMPREPAINT:
			return co.CDRF_NOTIFYSUBITEMDRAW
		case co.CDDS_ITEMPREPAINT | co.CDDS_SUBITEM:
			switch p.ISubItem {
			case 0:
				p.ClrText = colorBrown
				_, _ = p.Nmcd.Hdc.SelectObjectFont(a.theme.fonts.button)
			case 2:
				p.ClrText = colorSecondary
				_, _ = p.Nmcd.Hdc.SelectObjectFont(a.theme.fonts.body)
			default:
				p.ClrText = colorText
				_, _ = p.Nmcd.Hdc.SelectObjectFont(a.theme.fonts.body)
			}
			return co.CDRF_NEWFONT
		}
		return co.CDRF_DODEFAULT
	})
	a.volumes.On().LvnItemChanged(func(_ *win.NMLISTVIEW) { a.updateVolumeControls() })
	a.volumes.On().NmDblClk(func(p *win.NMITEMACTIVATE) {
		if p.IItem >= 0 {
			a.openDrive(a.volumes.Item(int(p.IItem)).Text(0))
		}
	})
	a.volumes.On().NmRClick(func(p *win.NMITEMACTIVATE) { a.volumeMenu(int(p.IItem)) })
	a.volumes.On().LvnKeyDown(func(p *win.NMLVKEYDOWN) {
		switch p.WVKey {
		case co.VK_DELETE:
			a.unmountSelected(false)
		case co.VK_RETURN:
			if letter, ok := a.selectedDrive(); ok {
				a.openDrive(letter)
			}
		}
	})

	a.createBtn.On().BnClicked(func() { a.openCreate() })
	a.mountBtn.On().BnClicked(func() { a.openMount() })
	a.passwdBtn.On().BnClicked(func() { a.openChangePassword() })
	a.permsBtn.On().BnClicked(func() { a.openPermissions() })
	a.unmountBtn.On().BnClicked(func() { a.unmountSelected(false) })
	a.refreshBtn.On().BnClicked(func() { a.refreshAsync(true) })
	a.quitBtn.On().BnClicked(func() { _ = a.wnd.Hwnd().DestroyWindow() })
}

func statusColor(kind statusKind) win.COLORREF {
	switch kind {
	case statusOK:
		return colorGreen
	case statusWarn:
		return colorAmber
	case statusError:
		return colorRed
	default:
		return colorGrey
	}
}

// newReadOnlyBox creates a multi-line read-only edit. With border false it is
// meant to sit inside a card.
func newReadOnlyBox(parent ui.Parent, x, y, w, h int, border bool) *ui.Edit {
	exStyle := co.WS_EX_LEFT
	if border {
		exStyle |= co.WS_EX_CLIENTEDGE
	}
	return ui.NewEdit(parent,
		ui.OptsEdit().
			Position(ui.Dpi(x, y)).
			Width(ui.DpiX(w)).
			Height(ui.DpiY(h)).
			CtrlStyle(co.ES_MULTILINE|co.ES_READONLY|co.ES_AUTOVSCROLL).
			WndStyle(co.WS_CHILD|co.WS_VISIBLE|co.WS_VSCROLL).
			WndExStyle(exStyle),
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
		driverStatus := "VeraCrypt driver not running. Open Permissions to install or start it."
		driverKind := statusWarn
		var volumes []winioctl.Volume

		if driver, err := winioctl.Open(); err == nil {
			if version, err := driver.Version(); err == nil {
				driverStatus = fmt.Sprintf("VeraCrypt driver running (version %x.%02x).",
					version>>8, version&0xff)
				driverKind = statusInfo
			}
			if list, err := winmount.List(driver); err == nil {
				volumes = list
			} else {
				driverStatus += " List error: " + err.Error()
				driverKind = statusError
			}
			driver.Close()
		}

		a.wnd.UiThread(func() {
			a.setYubiKeyPresent(present)
			// Only overwrite the status line when the driver state changes,
			// so the result of the last action stays visible.
			if !a.busy.Load() && (verbose || driverStatus != a.lastFetch) {
				a.setStatus(driverKind, driverStatus)
			}
			a.lastFetch = driverStatus
			a.updateVolumes(volumes)
			if verbose {
				a.logf("Refresh: %s %d mounted.", driverStatus, len(volumes))
			}
		})
	}()
}

func (a *app) setYubiKeyPresent(present bool) {
	text := "YubiKey not found"
	if present {
		text = "YubiKey found"
	}
	if a.yubiKeyPresent == present && a.yubiKey.Text() == text {
		return
	}
	a.yubiKeyPresent = present
	_ = a.yubiKey.Hwnd().SetWindowText(text)
	rc := dpiRect(18, 52, 12, 16)
	_ = a.wnd.Hwnd().InvalidateRect(&rc, true)
}

func (a *app) updateVolumes(volumes []winioctl.Volume) {
	if a.volumesMatch(volumes) {
		return
	}

	selected, _ := a.selectedDrive()

	a.volumes.SetRedraw(false)
	a.volumes.DeleteAllItems()
	for _, volume := range volumes {
		item := a.volumes.AddItem(volume.DriveLetter, volume.Volume, formatSize(volume.DiskLength))
		if volume.DriveLetter == selected {
			item.Select(true)
		}
	}
	// With a single volume there is nothing to choose: select it so Unmount
	// works straight away.
	if len(volumes) == 1 && len(a.volumes.SelectedItems()) == 0 {
		a.volumes.Item(0).Select(true)
	}
	a.volumes.SetRedraw(true)
	a.updateVolumeControls()
}

func (a *app) volumesMatch(volumes []winioctl.Volume) bool {
	if a.volumes.ItemCount() != len(volumes) {
		return false
	}
	for i, volume := range volumes {
		item := a.volumes.Item(i)
		if item.Text(0) != volume.DriveLetter || item.Text(1) != volume.Volume {
			return false
		}
	}
	return true
}

// updateVolumeControls syncs the Unmount button, the count and the hint with
// the list and its selection.
func (a *app) updateVolumeControls() {
	count := a.volumes.ItemCount()
	switch count {
	case 0:
		_ = a.volCount.Hwnd().SetWindowText("")
		_ = a.volHint.Hwnd().SetWindowText("No volumes mounted. Use Mount... to open one.")
	case 1:
		_ = a.volCount.Hwnd().SetWindowText("1 volume")
	default:
		_ = a.volCount.Hwnd().SetWindowText(fmt.Sprintf("%d volumes", count))
	}
	if count > 0 {
		_ = a.volHint.Hwnd().SetWindowText(
			"Double-click to open in Explorer  ·  right-click for more  ·  Del to unmount")
	}

	letter, ok := a.selectedDrive()
	label := "Unmount"
	if ok {
		label = "Unmount " + letter
	}
	a.unmountBtn.SetText(label)
	a.unmountBtn.Hwnd().EnableWindow(ok && !a.busy.Load())
}

func (a *app) setActionsEnabled(enabled bool) {
	for _, b := range []*ui.Button{a.createBtn, a.mountBtn, a.passwdBtn, a.permsBtn, a.refreshBtn} {
		b.Hwnd().EnableWindow(enabled)
	}
	a.updateVolumeControls()
}

func (a *app) logf(format string, args ...any) {
	line := fmt.Sprintf("%s  %s\r\n",
		time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
	// Append at the end instead of rewriting the whole text on every line.
	hwnd := a.log.Hwnd()
	n, _ := hwnd.GetWindowTextLength()
	a.log.SetSelection(n, n)
	if ptr, err := windows.UTF16PtrFromString(line); err == nil {
		hwnd.SendMessage(co.EM_REPLACESEL, 0, win.LPARAM(unsafe.Pointer(ptr)))
	}
}

func (a *app) setStatus(kind statusKind, text string) {
	a.status.SetText(strings.TrimSpace(text))
	if a.statusKind != kind {
		a.statusKind = kind
		rc := dpiRect(27, statusCardY+11, 16, 16)
		_ = a.wnd.Hwnd().InvalidateRect(&rc, true)
	}
}

func formatSize(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	value := float64(bytes)
	suffixes := []string{"KB", "MB", "GB", "TB"}
	i := -1
	for value >= unit && i < len(suffixes)-1 {
		value /= unit
		i++
	}
	if value >= 100 {
		return fmt.Sprintf("%.0f %s", value, suffixes[i])
	}
	return fmt.Sprintf("%.1f %s", value, suffixes[i])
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
