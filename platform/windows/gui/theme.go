// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// Palette taken from the macOS dashboard (gui/YkVeraApp.swift): brown action
// buttons, an orange primary button, white cards on a warm grey window.
var (
	colorWindow       = win.RGB(243, 241, 238)
	colorCard         = win.RGB(255, 255, 255)
	colorCardBorder   = win.RGB(226, 222, 217)
	colorText         = win.RGB(29, 29, 31)
	colorSecondary    = win.RGB(112, 110, 114)
	colorBrown        = win.RGB(156, 99, 64)
	colorBrownBorder  = win.RGB(110, 66, 38)
	colorOrange       = win.RGB(236, 128, 24)
	colorOrangeBorder = win.RGB(206, 108, 14)
	colorGreen        = win.RGB(52, 178, 84)
	colorRed          = win.RGB(222, 60, 50)
	colorAmber        = win.RGB(236, 150, 20)
	colorGrey         = win.RGB(160, 158, 155)
	colorDisabledFill = win.RGB(228, 225, 221)
	colorDisabledText = win.RGB(160, 156, 150)
	colorPlainFill    = win.RGB(255, 255, 255)
	colorPlainBorder  = win.RGB(200, 196, 191)
	colorLink         = win.RGB(0, 102, 204)
)

type buttonKind int

const (
	buttonBrown   buttonKind = iota // dashboard actions
	buttonPrimary                   // orange: the main action of a window
	buttonPlain                     // white with a grey border: Cancel, Choose...
)

type themedButton struct {
	btn  *ui.Button
	kind buttonKind
	bg   win.COLORREF
}

type themedText struct {
	ctrl  interface{ Hwnd() win.HWND }
	font  win.HFONT
	color win.COLORREF
	bg    win.COLORREF
}

type fonts struct {
	title, sheet, heading, body, button, small, link, mono win.HFONT
}

// theme owns the GDI objects shared by every window. It lives for the whole
// process, so the objects are never deleted.
type theme struct {
	fonts   fonts
	brushes map[win.COLORREF]win.HBRUSH
	pens    map[win.COLORREF]win.HPEN
}

func newTheme() *theme {
	t := &theme{
		brushes: map[win.COLORREF]win.HBRUSH{},
		pens:    map[win.COLORREF]win.HPEN{},
	}
	t.fonts = fonts{
		title:   makeFont("Segoe UI", 28, co.FW_BOLD),
		sheet:   makeFont("Segoe UI", 20, co.FW_BOLD),
		heading: makeFont("Segoe UI", 16, co.FW_SEMIBOLD),
		body:    makeFont("Segoe UI", 14, co.FW_NORMAL),
		button:  makeFont("Segoe UI", 14, co.FW_SEMIBOLD),
		small:   makeFont("Segoe UI", 12, co.FW_NORMAL),
		link:    makeUnderlinedFont("Segoe UI", 12),
		mono:    makeFont("Consolas", 13, co.FW_NORMAL),
	}
	return t
}

func makeFont(face string, px int, weight co.FW) win.HFONT {
	lf := win.LOGFONT{
		Height:  -int32(ui.DpiY(px)),
		Weight:  weight,
		CharSet: co.CHARSET_DEFAULT,
		Quality: co.QUALITY_CLEARTYPE,
	}
	lf.SetFaceName(face)
	font, err := win.CreateFontIndirect(&lf)
	if err != nil {
		return 0
	}
	return font
}

func makeUnderlinedFont(face string, px int) win.HFONT {
	lf := win.LOGFONT{
		Height:    -int32(ui.DpiY(px)),
		Weight:    co.FW_NORMAL,
		Underline: 1,
		CharSet:   co.CHARSET_DEFAULT,
		Quality:   co.QUALITY_CLEARTYPE,
	}
	lf.SetFaceName(face)
	font, err := win.CreateFontIndirect(&lf)
	if err != nil {
		return 0
	}
	return font
}

func (t *theme) brush(color win.COLORREF) win.HBRUSH {
	if b, ok := t.brushes[color]; ok {
		return b
	}
	b, _ := win.CreateBrushIndirect(&win.LOGBRUSH{Style: co.BRS_SOLID, Color: color})
	t.brushes[color] = b
	return b
}

func (t *theme) pen(color win.COLORREF) win.HPEN {
	if p, ok := t.pens[color]; ok {
		return p
	}
	p, _ := win.CreatePen(co.PS_SOLID, 1, color)
	t.pens[color] = p
	return p
}

// skin styles the controls of one window (the dashboard or a modal sheet).
// Register controls before the window is created; the handlers are installed
// by attach.
type skin struct {
	t       *theme
	bg      win.COLORREF
	buttons []themedButton
	texts   []themedText
}

func (t *theme) newSkin(bg win.COLORREF) *skin {
	return &skin{t: t, bg: bg}
}

// button creates an owner-drawn push button.
func (s *skin) button(parent ui.Parent, kind buttonKind, text string, x, y, w, h int, bg win.COLORREF) *ui.Button {
	btn := ui.NewButton(parent,
		ui.OptsButton().
			Text(text).
			Position(ui.Dpi(x, y)).
			Width(ui.DpiX(w)).
			Height(ui.DpiY(h)).
			CtrlStyle(co.BS_OWNERDRAW))
	s.buttons = append(s.buttons, themedButton{btn: btn, kind: kind, bg: bg})
	return btn
}

// text gives a static or a read-only edit its font and colours.
func (s *skin) text(ctrl interface{ Hwnd() win.HWND }, font win.HFONT, color, bg win.COLORREF) {
	s.texts = append(s.texts, themedText{ctrl: ctrl, font: font, color: color, bg: bg})
}

// label creates a static with a fixed size, styled with font and colour.
func (s *skin) label(parent ui.Parent, text string, x, y, w, h int, font win.HFONT, color, bg win.COLORREF, style co.SS) *ui.Static {
	st := ui.NewStatic(parent,
		ui.OptsStatic().
			Text(text).
			Position(ui.Dpi(x, y)).
			Size(ui.Dpi(w, h)).
			CtrlStyle(style|co.SS_NOTIFY))
	s.text(st, font, color, bg)
	return st
}

// attach installs the colour and drawing handlers. onCreate, if not nil, runs
// after the fonts are set.
func (s *skin) attach(parent ui.Parent, onCreate func()) {
	parent.On().WmCreate(func(_ ui.WmCreate) int {
		for _, tx := range s.texts {
			if tx.font != 0 {
				tx.ctrl.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(tx.font), 1)
			}
		}
		for _, b := range s.buttons {
			b.btn.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(s.t.fonts.button), 1)
		}
		if onCreate != nil {
			onCreate()
		}
		return 0
	})
	parent.On().WmCtlColorStatic(func(p ui.WmCtlColor) win.HBRUSH {
		color, bg := colorText, s.bg
		for _, tx := range s.texts {
			if tx.ctrl.Hwnd() == p.HwndControl() {
				color, bg = tx.color, tx.bg
				break
			}
		}
		hdc := p.Hdc()
		hdc.SetTextColor(color)
		hdc.SetBkColor(bg)
		return s.t.brush(bg)
	})
	parent.On().WmCtlColorBtn(func(p ui.WmCtlColor) win.HBRUSH {
		return s.t.brush(s.bg)
	})
	parent.On().WmDrawItem(func(p ui.WmDrawItem) {
		d := p.DrawItemStruct()
		if d.CtlType != co.ODT_BUTTON {
			return
		}
		for _, b := range s.buttons {
			if b.btn.Hwnd() == d.HwndItem {
				s.t.drawButton(d, b.kind, b.bg)
				return
			}
		}
	})
}

func (t *theme) drawButton(d *win.DRAWITEMSTRUCT, kind buttonKind, bg win.COLORREF) {
	hdc := d.Hdc
	rc := d.RcItem
	_ = hdc.FillRect(&rc, t.brush(bg))

	var fill, border, text win.COLORREF
	switch kind {
	case buttonPrimary:
		fill, border, text = colorOrange, colorOrangeBorder, colorCard
	case buttonPlain:
		fill, border, text = colorPlainFill, colorPlainBorder, colorText
	default:
		fill, border, text = colorBrown, colorBrownBorder, colorCard
	}
	disabled := d.ItemState&co.ODS_DISABLED != 0
	pressed := d.ItemState&co.ODS_SELECTED != 0
	switch {
	case disabled:
		fill, border, text = colorDisabledFill, colorDisabledFill, colorDisabledText
	case pressed:
		fill = darken(fill, 0.85)
	}

	oldPen, _ := hdc.SelectObjectPen(t.pen(border))
	oldBrush, _ := hdc.SelectObjectBrush(t.brush(fill))
	radius := ui.DpiX(9)
	_ = hdc.RoundRect(rc, win.SIZE{Cx: int32(radius), Cy: int32(radius)})
	_, _ = hdc.SelectObjectBrush(oldBrush)
	_, _ = hdc.SelectObjectPen(oldPen)

	if d.ItemState&co.ODS_FOCUS != 0 && !disabled {
		focus := rc
		inset := int32(ui.DpiX(3))
		focus.Left += inset
		focus.Top += inset
		focus.Right -= inset
		focus.Bottom -= inset
		_ = hdc.FrameRect(&focus, t.brush(darken(fill, 0.8)))
	}

	label, _ := d.HwndItem.GetWindowText()
	oldFont, _ := hdc.SelectObjectFont(t.fonts.button)
	_, _ = hdc.SetBkMode(co.BKMODE_TRANSPARENT)
	_, _ = hdc.SetTextColor(text)
	if pressed {
		rc.Top += 1
		rc.Bottom += 1
	}
	_, _ = hdc.DrawText(label, &rc, co.DT_CENTER|co.DT_VCENTER|co.DT_SINGLELINE|co.DT_END_ELLIPSIS)
	_, _ = hdc.SelectObjectFont(oldFont)
}

// card draws a white rounded panel with a thin border; x, y, w, h are in
// 96-DPI units.
func (t *theme) card(hdc win.HDC, x, y, w, h int) {
	left, top := ui.Dpi(x, y)
	right, bottom := ui.Dpi(x+w, y+h)
	oldPen, _ := hdc.SelectObjectPen(t.pen(colorCardBorder))
	oldBrush, _ := hdc.SelectObjectBrush(t.brush(colorCard))
	radius := ui.DpiX(14)
	_ = hdc.RoundRect(
		win.RECT{Left: int32(left), Top: int32(top), Right: int32(right), Bottom: int32(bottom)},
		win.SIZE{Cx: int32(radius), Cy: int32(radius)})
	_, _ = hdc.SelectObjectBrush(oldBrush)
	_, _ = hdc.SelectObjectPen(oldPen)
}

// dot draws a filled circle of diameter size centred on cx, cy (96-DPI units).
func (t *theme) dot(hdc win.HDC, cx, cy, size int, color win.COLORREF) {
	half := size / 2
	left, top := ui.Dpi(cx-half, cy-half)
	right, bottom := ui.Dpi(cx-half+size, cy-half+size)
	oldPen, _ := hdc.SelectObjectPen(t.pen(color))
	oldBrush, _ := hdc.SelectObjectBrush(t.brush(color))
	_ = hdc.Ellipse(win.RECT{Left: int32(left), Top: int32(top), Right: int32(right), Bottom: int32(bottom)})
	_, _ = hdc.SelectObjectBrush(oldBrush)
	_, _ = hdc.SelectObjectPen(oldPen)
}

func darken(c win.COLORREF, f float64) win.COLORREF {
	r := float64(c & 0xff)
	g := float64((c >> 8) & 0xff)
	b := float64((c >> 16) & 0xff)
	return win.RGB(uint8(r*f), uint8(g*f), uint8(b*f))
}

func dpiRect(x, y, w, h int) win.RECT {
	left, top := ui.Dpi(x, y)
	right, bottom := ui.Dpi(x+w, y+h)
	return win.RECT{Left: int32(left), Top: int32(top), Right: int32(right), Bottom: int32(bottom)}
}
