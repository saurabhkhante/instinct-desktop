//go:build windows

package main

import "testing"

func TestPopupRect(t *testing.T) {
	// 1920x1080 with a 48px taskbar, at 100% and 150% scaling.
	x, y, w, h := popupRect(winRect{0, 0, 1920, 1032}, 96)
	if w != 380 || h != 580 || x != 1920-380-12 || y != 1032-580-12 {
		t.Errorf("100%%: %d %d %d %d", x, y, w, h)
	}
	x, y, w, h = popupRect(winRect{0, 0, 2880, 1548}, 144)
	if w != 570 || h != 870 || x != 2880-570-18 || y != 1548-870-18 {
		t.Errorf("150%%: %d %d %d %d", x, y, w, h)
	}
	// A short screen: the popup shrinks instead of running off the top.
	if _, y, _, h = popupRect(winRect{0, 0, 1280, 500}, 96); h != 476 || y < 0 {
		t.Errorf("short screen: y=%d h=%d", y, h)
	}
	if _, _, w, _ = popupRect(winRect{0, 0, 1920, 1032}, 0); w != 380 {
		t.Errorf("unknown dpi: w=%d", w)
	}
}
