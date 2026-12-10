// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build linux

// Command ykVera is the GNOME app: GTK4 and libadwaita, calling the Go
// packages directly (internal/linuxmount, internal/udisks, internal/yk), as
// the Windows app does. The layout follows the macOS app: status, one row of
// actions, the mounted volumes and a log.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	glibv2 "github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"ykvera/internal/linuxmount"
	"ykvera/internal/udisks"
)

const (
	appID        = "it.flare.ykVera"
	buildVersion = "1.0.0-beta"

	refreshEvery = 3 * time.Second
)

func main() {
	// Started by a mount, without the UI: see linuxmount.Watch.
	if len(os.Args) > 1 && os.Args[1] == linuxmount.WatchCommand {
		if err := linuxmount.RunWatch(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "ykVera:", err)
			os.Exit(1)
		}
		return
	}
	app := adw.NewApplication(appID, gio.ApplicationHandlesOpen)
	var w *window
	ensure := func() *window {
		if w == nil {
			w = newWindow(app)
		}
		return w
	}
	app.ConnectActivate(func() { ensure().win.Present() })
	// "Open with" and ykVera FILE: open the Mount dialog with the path.
	app.ConnectOpen(func(files []gio.Filer, hint string) {
		w := ensure()
		w.win.Present()
		if len(files) > 0 {
			w.openMount(files[0].Path())
		}
	})
	os.Exit(app.Run(os.Args))
}

type statusKind int

const (
	statusInfo statusKind = iota
	statusOK
	statusWarn
	statusError
)

type window struct {
	app *adw.Application
	win *adw.ApplicationWindow

	title  *adw.WindowTitle
	banner *adw.Banner
	toasts *adw.ToastOverlay

	statusIcon  *gtk.Image
	statusLabel *gtk.Label

	actions []*gtk.Button

	volumesGroup *adw.PreferencesGroup
	volumeCount  *gtk.Label
	volumeRows   []gtk.Widgetter
	volumeKey    string // what the rows show, to rebuild only on change
	volumes      []udisks.Volume

	logView   *gtk.TextView
	logBox    *gtk.Widget
	logToggle *gtk.ToggleButton
	logFile   *os.File

	setup      setupState
	busy       atomic.Bool
	refreshing atomic.Bool
}

func newWindow(app *adw.Application) *window {
	w := &window{app: app}
	w.win = adw.NewApplicationWindow(&app.Application)
	w.win.SetTitle("ykVera")
	w.win.SetDefaultSize(720, 760)
	w.win.SetIconName(appID)

	// Header bar: title with the YubiKey state, refresh and the main menu.
	header := adw.NewHeaderBar()
	w.title = adw.NewWindowTitle("ykVera", "Looking for a YubiKey…")
	header.SetTitleWidget(w.title)
	refresh := gtk.NewButtonFromIconName("view-refresh-symbolic")
	refresh.SetTooltipText("Refresh")
	refresh.ConnectClicked(func() { w.refreshAsync(true) })
	header.PackStart(refresh)
	header.PackEnd(w.mainMenu())

	// Setup problems (udisks, VeraCrypt support, YubiKey permission).
	w.banner = adw.NewBanner("")
	w.banner.SetButtonLabel("Setup…")
	w.banner.ConnectButtonClicked(func() { w.openSetup() })

	page := gtk.NewBox(gtk.OrientationVertical, 18)
	page.SetMarginTop(18)
	page.SetMarginBottom(18)
	page.SetMarginStart(12)
	page.SetMarginEnd(12)
	page.Append(w.statusCard())
	page.Append(w.actionRow())
	page.Append(w.volumesCard())
	page.Append(w.logCard())

	clamp := adw.NewClamp()
	clamp.SetMaximumSize(760)
	clamp.SetChild(page)
	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetChild(clamp)
	w.toasts = adw.NewToastOverlay()
	w.toasts.SetChild(scroll)

	view := adw.NewToolbarView()
	view.AddTopBar(header)
	view.AddTopBar(w.banner)
	view.SetContent(w.toasts)
	w.win.SetContent(view)

	w.setupDrop()
	w.setupActions()
	w.openLogFile()
	w.logf("ykVera for Linux, build %s", buildVersion)
	w.refreshAsync(true)
	glib.TimeoutAdd(uint(refreshEvery/time.Millisecond), func() bool {
		w.refreshAsync(false)
		return true
	})
	w.win.ConnectCloseRequest(func() bool {
		if w.logFile != nil {
			w.logFile.Close()
		}
		return false
	})
	return w
}

func (w *window) mainMenu() *gtk.MenuButton {
	menu := gio.NewMenu()
	menu.Append("Setup…", "app.setup")
	menu.Append("About ykVera", "app.about")
	menu.Append("Quit", "app.quit")
	button := gtk.NewMenuButton()
	button.SetIconName("open-menu-symbolic")
	button.SetMenuModel(menu)
	button.SetTooltipText("Main menu")
	return button
}

func (w *window) setupActions() {
	add := func(name string, accels []string, f func()) {
		action := gio.NewSimpleAction(name, nil)
		action.ConnectActivate(func(*glibv2.Variant) { f() })
		w.app.AddAction(action)
		if len(accels) > 0 {
			w.app.SetAccelsForAction("app."+name, accels)
		}
	}
	add("setup", nil, w.openSetup)
	add("about", nil, w.openAbout)
	add("quit", []string{"<Control>q"}, func() { w.win.Close() })
	add("mount", []string{"<Control>o"}, func() { w.openMount("") })
	add("create", []string{"<Control>n"}, w.openCreate)
	add("refresh", []string{"<Control>r", "F5"}, func() { w.refreshAsync(true) })
}

func (w *window) statusCard() gtk.Widgetter {
	box := gtk.NewBox(gtk.OrientationHorizontal, 12)
	box.AddCSSClass("card")
	w.statusIcon = gtk.NewImageFromIconName("dialog-information-symbolic")
	w.statusIcon.SetVAlign(gtk.AlignStart)
	w.statusIcon.SetMarginTop(14)
	w.statusIcon.SetMarginStart(14)
	w.statusLabel = gtk.NewLabel("Ready.")
	w.statusLabel.SetWrap(true)
	w.statusLabel.SetXAlign(0)
	w.statusLabel.SetSelectable(true)
	w.statusLabel.SetFocusable(false) // selectable with the mouse, never selected on start
	w.statusLabel.SetHExpand(true)
	w.statusLabel.SetMarginTop(12)
	w.statusLabel.SetMarginBottom(12)
	w.statusLabel.SetMarginEnd(14)
	box.Append(w.statusIcon)
	box.Append(w.statusLabel)
	return box
}

func (w *window) actionRow() gtk.Widgetter {
	box := gtk.NewBox(gtk.OrientationHorizontal, 8)
	box.SetHomogeneous(true)
	add := func(label, icon string, suggested bool, f func()) {
		content := adw.NewButtonContent()
		content.SetLabel(label)
		content.SetIconName(icon)
		button := gtk.NewButton()
		button.SetChild(content)
		button.AddCSSClass("pill")
		if suggested {
			button.AddCSSClass("suggested-action")
		}
		button.ConnectClicked(f)
		box.Append(button)
		w.actions = append(w.actions, button)
	}
	add("Create…", "list-add-symbolic", false, w.openCreate)
	add("Mount…", "drive-harddisk-symbolic", true, func() { w.openMount("") })
	add("Change password…", "dialog-password-symbolic", false, w.openChangePassword)
	add("Setup…", "emblem-system-symbolic", false, w.openSetup)
	return box
}

func (w *window) volumesCard() gtk.Widgetter {
	w.volumesGroup = adw.NewPreferencesGroup()
	w.volumesGroup.SetTitle("Mounted volumes")
	w.volumesGroup.SetDescription("Drop a volume on this window to mount it.")
	w.volumeCount = gtk.NewLabel("")
	w.volumeCount.AddCSSClass("dim-label")
	w.volumesGroup.SetHeaderSuffix(w.volumeCount)
	w.showVolumes(nil)
	return w.volumesGroup
}

func (w *window) logCard() gtk.Widgetter {
	group := adw.NewPreferencesGroup()
	group.SetTitle("Log")
	w.logToggle = gtk.NewToggleButton()
	w.logToggle.SetIconName("view-conceal-symbolic")
	w.logToggle.SetTooltipText("Hide the log")
	w.logToggle.AddCSSClass("flat")
	group.SetHeaderSuffix(w.logToggle)

	w.logView = gtk.NewTextView()
	w.logView.SetEditable(false)
	w.logView.SetCursorVisible(false)
	w.logView.SetMonospace(true)
	w.logView.SetWrapMode(gtk.WrapWordChar)
	w.logView.SetLeftMargin(10)
	w.logView.SetRightMargin(10)
	w.logView.SetTopMargin(8)
	w.logView.SetBottomMargin(8)
	scroll := gtk.NewScrolledWindow()
	scroll.SetMinContentHeight(150)
	scroll.SetMaxContentHeight(150)
	scroll.SetChild(w.logView)
	frame := gtk.NewFrame("")
	frame.SetChild(scroll)
	group.Add(frame)
	w.logBox = &frame.Widget

	w.logToggle.ConnectToggled(func() {
		hidden := w.logToggle.Active()
		frame.SetVisible(!hidden)
		if hidden {
			w.logToggle.SetIconName("view-reveal-symbolic")
			w.logToggle.SetTooltipText("Show the log")
		} else {
			w.logToggle.SetIconName("view-conceal-symbolic")
			w.logToggle.SetTooltipText("Hide the log")
		}
	})
	return group
}

// setupDrop opens the Mount dialog for a file dropped on the window.
func (w *window) setupDrop() {
	drop := gtk.NewDropTarget(gio.GTypeFile, gdk.ActionCopy)
	drop.ConnectDrop(func(value glib.Value, x, y float64) bool {
		f, ok := value.GoValue().(interface{ Path() string })
		if !ok || f.Path() == "" {
			return false
		}
		path := f.Path()
		glib.IdleAdd(func() { w.openMount(path) })
		return true
	})
	w.win.AddController(drop)
}

// setStatus shows text in the status card.
func (w *window) setStatus(kind statusKind, text string) {
	icons := map[statusKind]string{
		statusInfo:  "dialog-information-symbolic",
		statusOK:    "object-select-symbolic",
		statusWarn:  "dialog-warning-symbolic",
		statusError: "dialog-error-symbolic",
	}
	w.statusIcon.SetFromIconName(icons[kind])
	for _, c := range []string{"success", "warning", "error"} {
		w.statusIcon.RemoveCSSClass(c)
	}
	switch kind {
	case statusOK:
		w.statusIcon.AddCSSClass("success")
	case statusWarn:
		w.statusIcon.AddCSSClass("warning")
	case statusError:
		w.statusIcon.AddCSSClass("error")
	}
	w.statusLabel.SetText(text)
}

func (w *window) toast(text string) {
	t := adw.NewToast(text)
	t.SetTimeout(3)
	w.toasts.AddToast(t)
}

// logf appends a line to the log pane and the log file. Call on the UI thread.
func (w *window) logf(format string, args ...interface{}) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, args...)
	buf := w.logView.Buffer()
	end := buf.EndIter()
	if buf.CharCount() > 0 {
		buf.Insert(end, "\n")
		end = buf.EndIter()
	}
	buf.Insert(end, line)
	w.logView.ScrollToMark(buf.CreateMark("", buf.EndIter(), false), 0, false, 0, 1)
	if w.logFile != nil {
		fmt.Fprintln(w.logFile, time.Now().Format(time.RFC3339)+" "+fmt.Sprintf(format, args...))
	}
}

// openLogFile keeps errors and state changes in
// $XDG_STATE_HOME/ykVera/ykVera.log (~/.local/state/ykVera/ykVera.log).
func (w *window) openLogFile() {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		dir = filepath.Join(home, ".local", "state")
	}
	dir = filepath.Join(dir, "ykVera")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "ykVera.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err == nil {
		w.logFile = f
	}
}

// refreshAsync reads the setup state, the YubiKey and the mounted volumes in
// the background and updates the window. It skips while an operation runs:
// that operation may be talking to the YubiKey.
func (w *window) refreshAsync(logIt bool) {
	if w.busy.Load() || !w.refreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		st := readSetup()
		var vols []udisks.Volume
		var listErr error
		if st.client != nil {
			vols, listErr = listVolumes(st.client)
			st.client.Close()
			st.client = nil
		}
		glib.IdleAdd(func() {
			w.refreshing.Store(false)
			prev := w.setup
			w.setup = st
			w.showSetup(st)
			if listErr != nil {
				w.logf("list volumes: %v", listErr)
			}
			w.showVolumes(vols)
			if logIt || prev.summary() != st.summary() {
				w.logf("%s", st.summary())
			}
		})
	}()
}

// showSetup updates the header subtitle and the banner.
func (w *window) showSetup(st setupState) {
	w.title.SetSubtitle(st.yubiKeyText())
	if problem := st.problem(); problem != "" {
		w.banner.SetTitle(problem)
		w.banner.SetRevealed(true)
	} else {
		w.banner.SetRevealed(false)
	}
}

// showVolumes rebuilds the mounted-volumes rows when they changed.
func (w *window) showVolumes(vols []udisks.Volume) {
	var key strings.Builder
	for _, v := range vols {
		fmt.Fprintf(&key, "%s|%s|%v|%v\n", v.BackingFile, v.CleartextDevice, v.MountPoints, v.ReadOnly)
	}
	if w.volumeRows != nil && key.String() == w.volumeKey {
		return
	}
	w.volumeKey = key.String()
	w.volumes = vols
	for _, row := range w.volumeRows {
		w.volumesGroup.Remove(row)
	}
	w.volumeRows = nil
	w.volumeCount.SetText(fmt.Sprint(len(vols)))

	if len(vols) == 0 {
		row := adw.NewActionRow()
		row.SetTitle("None.")
		row.AddCSSClass("dim-label")
		w.volumesGroup.Add(row)
		w.volumeRows = append(w.volumeRows, row)
		return
	}
	for _, v := range vols {
		w.volumesGroup.Add(w.volumeRow(v))
	}
}

func (w *window) volumeRow(v udisks.Volume) gtk.Widgetter {
	row := adw.NewActionRow()
	row.SetTitle(filepath.Base(v.BackingFile))
	where := "not mounted"
	if len(v.MountPoints) > 0 {
		where = v.MountPoints[0]
	}
	details := []string{where, v.CleartextDevice}
	if v.IDType != "" {
		details = append(details, v.IDType)
	}
	if v.ReadOnly {
		details = append(details, "read-only")
	}
	row.SetSubtitle(strings.Join(details, " · "))
	row.SetTooltipText(v.BackingFile)
	row.AddPrefix(gtk.NewImageFromIconName("drive-harddisk-symbolic"))

	if len(v.MountPoints) > 0 {
		mp := v.MountPoints[0]
		open := gtk.NewButtonFromIconName("folder-open-symbolic")
		open.SetTooltipText("Open in Files")
		open.SetVAlign(gtk.AlignCenter)
		open.AddCSSClass("flat")
		open.ConnectClicked(func() { w.openFolder(mp) })
		row.AddSuffix(open)
		row.SetActivatableWidget(open)
	}
	eject := gtk.NewButtonFromIconName("media-eject-symbolic")
	eject.SetTooltipText("Unmount")
	eject.SetVAlign(gtk.AlignCenter)
	eject.AddCSSClass("flat")
	eject.ConnectClicked(func() { w.unmount(v, false) })
	row.AddSuffix(eject)

	w.volumeRows = append(w.volumeRows, row)
	return row
}

func (w *window) openFolder(path string) {
	uri := gio.NewFileForPath(path).URI()
	if err := gio.AppInfoLaunchDefaultForURI(uri, nil); err != nil {
		w.logf("open %s: %v", path, err)
		w.setStatus(statusError, err.Error())
	}
}

func (w *window) openAbout() {
	about := adw.NewAboutDialog()
	about.SetApplicationName("ykVera")
	about.SetApplicationIcon(appID)
	about.SetVersion(buildVersion)
	about.SetDeveloperName("Flare")
	about.SetCopyright("© Flare 2026")
	about.SetWebsite("https://www.flare.it")
	about.SetComments("VeraCrypt volumes unlocked with a YubiKey.")
	about.SetLicenseType(gtk.LicenseApache20)
	about.Present(w.win)
}

// ellipsized returns a label that shortens long paths in the middle.
func ellipsized(text string) *gtk.Label {
	l := gtk.NewLabel(text)
	l.SetEllipsize(pango.EllipsizeMiddle)
	l.SetXAlign(0)
	return l
}
