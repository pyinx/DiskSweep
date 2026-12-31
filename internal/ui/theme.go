package ui

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	myui "github.com/egoist/mygo/ui"
)

// Refined macOS neutral-first color palette (zero garish red/yellow blocks).
// Light/Dark dual-mode calibrated for high visual calm and strict typographic order.
var (
	colorCanvasBg   = s.LightDark(s.Hex("#F7F8FA"), s.Hex("#111317"))
	colorSidebarBg  = s.LightDark(s.Hex("#F2F4F7"), s.Hex("#15181E"))
	colorCardBg     = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1A1E25"))
	colorBorderHair = s.LightDark(s.Hex("#E5E8EE"), s.Hex("#272C36"))
	colorBorderMid  = s.LightDark(s.Hex("#CFD5E0"), s.Hex("#3A4150"))

	colorBrandBlue      = s.LightDark(s.Hex("#2563EB"), s.Hex("#3B82F6"))
	colorBrandBlueHover = s.LightDark(s.Hex("#1D4ED8"), s.Hex("#60A5FA"))
	colorRowSelBg       = s.LightDark(s.Hex("#F2F6FE"), s.Hex("#192334"))
	colorRowHoverBg     = s.LightDark(s.Hex("#F5F7FA"), s.Hex("#20252F"))

	// Muted Morandi semantic tones — calm, readable, never loud.
	colorSafeFg = s.LightDark(s.Hex("#1E6F4E"), s.Hex("#6EE7B7"))
	colorSafeBg = s.LightDark(s.Hex("#ECF6F1"), s.Hex("#142C22"))

	colorReviewFg = s.LightDark(s.Hex("#8A5A1E"), s.Hex("#E5B874"))
	colorReviewBg = s.LightDark(s.Hex("#F6F1E7"), s.Hex("#2B2316"))

	colorManualFg = s.LightDark(s.Hex("#3B5B8A"), s.Hex("#93B4E8"))
	colorManualBg = s.LightDark(s.Hex("#EEF3FA"), s.Hex("#182233"))

	colorNeutralPillFg = s.LightDark(s.Hex("#5B6370"), s.Hex("#9CA3AF"))
	colorNeutralPillBg = s.LightDark(s.Hex("#EFF1F5"), s.Hex("#242933"))

	colorDangerFg = s.LightDark(s.Hex("#B3403A"), s.Hex("#E88B86"))
	colorDangerBg = s.LightDark(s.Hex("#F9ECEB"), s.Hex("#321C1B"))

	colorNoticeBarBg = s.LightDark(s.Hex("#F2F4F7"), s.Hex("#1A1E26"))
	colorNoticeDot   = s.LightDark(s.Hex("#B47228"), s.Hex("#D99B4E"))

	colorDiskTrack   = s.LightDark(s.Hex("#E3E7EE"), s.Hex("#282D38"))
	colorDiskNormal  = s.LightDark(s.Hex("#2563EB"), s.Hex("#3B82F6"))
	colorDiskHigh    = s.LightDark(s.Hex("#C0564B"), s.Hex("#D47268"))

	// Executive dark-ink primary action button (replaces harsh red button).
	colorInkBtnBg      = s.LightDark(s.Hex("#181B20"), s.Hex("#ECEFF4"))
	colorInkBtnHover   = s.LightDark(s.Hex("#2B303A"), s.Hex("#FFFFFF"))
	colorInkBtnText    = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#111317"))
	colorSegBarBg      = s.LightDark(s.Hex("#ECEFF4"), s.Hex("#111419"))
	colorSegActiveBg   = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#282F3D"))
	colorSegActiveBdr  = s.LightDark(s.Hex("#E2E6EE"), s.Hex("#384152"))
)

// Shared layout & typography style packs.
var (
	stRootRow = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(colorCanvasBg),
	)
	stSidebarWrap = s.Of(
		s.Width(220),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.Background(colorSidebarBg),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(colorBorderHair),
	)
	stMainCol = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.Height(s.Fill),
		s.Background(colorCanvasBg),
	)
	stTopBar = s.Of(
		s.Width(s.Fill),
		s.Height(56),
		s.NoShrink(true),
		s.Padding(0, 22),
		s.Align(s.Center),
		s.Gap(10),
		s.Background(colorCardBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(colorBorderHair),
	)
	stBottomBar = s.Of(
		s.Width(s.Fill),
		s.Height(60),
		s.NoShrink(true),
		s.Padding(0, 22),
		s.Align(s.Center),
		s.Gap(12),
		s.Background(colorCardBg),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(colorBorderHair),
	)
	stFDABanner = s.Of(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Padding(8, 22),
		s.Align(s.Center),
		s.Gap(10),
		s.Background(colorNoticeBarBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(colorBorderHair),
	)
	stPageScroll = s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.Padding(16, 22),
		s.Gap(12),
	)
	stCard = s.Of(
		s.Width(s.Fill),
		s.Padding(14, 16),
		s.Radius(12),
		s.Gap(10),
		s.Background(colorCardBg),
		s.BorderWidth(1),
		s.BorderColor(colorBorderHair),
	)
	stListRow = s.Of(
		s.Width(s.Fill),
		s.Padding(9, 10),
		s.Radius(8),
		s.Align(s.Center),
		s.Gap(10),
		s.Hover(s.Background(colorRowHoverBg)),
	)
	stTitle = s.Of(
		s.FontSize(17),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Palette.Text),
	)
	stHeroNumber = s.Of(
		s.FontSize(26),
		s.FontWeight(s.Bold),
		s.FontFeatures("tnum"),
		s.TextColor(s.Palette.Text),
	)
	stSectionTitle = s.Of(
		s.FontSize(13.5),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Palette.Text),
	)
	stRowTitle = s.Of(
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.TextColor(s.Palette.Text),
	)
	stRowSub = s.Of(
		s.FontSize(11.5),
		s.TextColor(s.Palette.TextMuted),
	)
	stMonoSub = s.Of(
		s.FontSize(11.2),
		s.Font("Menlo"),
		s.TextColor(s.Palette.TextMuted),
	)
	stSizeCol = s.Of(
		s.FontSize(12.5),
		s.FontWeight(s.Medium),
		s.FontFeatures("tnum"),
		s.TextAlign(s.End),
		s.NoShrink(true),
		s.TextColor(s.Palette.Text),
	)
	// Refined executive button for destructive/commit footer action (calm graphite ink, zero harsh red).
	stDangerBtn = s.Of(
		s.Background(colorInkBtnBg),
		s.TextColor(colorInkBtnText),
		s.Padding(8, 16),
		s.Radius(8),
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.Hover(s.Background(colorInkBtnHover)),
		s.Disabled(s.Opacity(0.35)),
	)
	stSegContainer = s.Of(
		s.Background(colorSegBarBg),
		s.Padding(3),
		s.Radius(8),
		s.Align(s.Center),
		s.Gap(2),
	)
	stSegItem = s.Of(
		s.Padding(4, 10),
		s.Radius(6),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(colorCardBg), s.TextColor(s.Palette.Text)),
	)
	stSegItemActive = s.Of(
		s.Padding(4, 10),
		s.Radius(6),
		s.FontSize(12),
		s.FontWeight(s.Semibold),
		s.Background(colorSegActiveBg),
		s.BorderWidth(1),
		s.BorderColor(colorSegActiveBdr),
		s.TextColor(s.Palette.Text),
	)
	stSubtleBtn = s.Of(
		s.Padding(5, 11),
		s.Radius(7),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.Background(colorCardBg),
		s.BorderWidth(1),
		s.BorderColor(colorBorderHair),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(colorRowHoverBg), s.BorderColor(colorBorderMid)),
		s.Disabled(s.Opacity(0.4)),
	)
	stPillBase = s.Of(
		s.Padding(2, 8),
		s.Radius(6),
		s.FontSize(11),
		s.FontWeight(s.Medium),
		s.NoShrink(true),
	)
	stPillSafe = s.Of(
		stPillBase,
		s.Background(colorSafeBg),
		s.TextColor(colorSafeFg),
	)
	stPillReview = s.Of(
		stPillBase,
		s.Background(colorReviewBg),
		s.TextColor(colorReviewFg),
	)
	stPillManual = s.Of(
		stPillBase,
		s.Background(colorManualBg),
		s.TextColor(colorManualFg),
	)
	stPillNeutral = s.Of(
		stPillBase,
		s.Background(colorNeutralPillBg),
		s.TextColor(colorNeutralPillFg),
	)
	stPillDanger = s.Of(
		stPillBase,
		s.Background(colorDangerBg),
		s.TextColor(colorDangerFg),
	)
	stIconActionBtn = s.Of(
		s.Width(26),
		s.Height(26),
		s.NoShrink(true),
		s.Radius(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(colorNeutralPillBg), s.TextColor(s.Palette.Text)),
	)
	svgGhostBtn = s.Of(
		s.Padding(4, 9),
		s.Radius(6),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(colorRowHoverBg), s.TextColor(s.Palette.Text)),
	)
)

// Minimal crisp SVG icons (1.6-1.8px stroke, unified optical weight).
var (
	svgSparkles     = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3z"/><path d="M19 16l.8 2.2L22 19l-2.2.8L19 22l-.8-2.2L16 19l2.2-.8L19 16z"/></svg>`))
	svgDrive        = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="3"/><line x1="3" y1="14" x2="21" y2="14"/><circle cx="7" cy="16.5" r="0.8" fill="currentColor"/></svg>`))
	svgApps         = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4" width="7" height="7" rx="1.5"/><rect x="13" y="4" width="7" height="7" rx="1.5"/><rect x="4" y="13" width="7" height="7" rx="1.5"/><rect x="13" y="13" width="7" height="7" rx="1.5"/></svg>`))
	svgShield       = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l7 3v6c0 4.5-3 7.5-7 9-4-1.5-7-4.5-7-9V6l7-3z"/></svg>`))
	svgCheck        = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M3.3 8.4L6.5 11.5L12.7 4.9"/></svg>`))
	svgMinus        = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"><line x1="3.8" y1="8" x2="12.2" y2="8"/></svg>`))
	svgFolder       = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor"><path d="M2.5 5.5A2 2 0 0 1 4.5 3.5h3.6c.5 0 1 .2 1.3.6l1 1.1c.2.2.5.3.8.3h4.3a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-11a2 2 0 0 1-2-2v-9z"/></svg>`))
	svgHiddenFolder = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><path d="M2.5 5.5A2 2 0 0 1 4.5 3.5h3.5l1.4 1.6h6.1a2 2 0 0 1 2 2v7.4a2 2 0 0 1-2 2h-11a2 2 0 0 1-2-2v-9z"/></svg>`))
	svgFile         = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><path d="M5 2.5h6.5L15.5 6.5v11a1 1 0 0 1-1 1h-9.5a1 1 0 0 1-1-1v-14a1 1 0 0 1 1-1z"/><path d="M11.5 2.5v4h4"/></svg>`))
	svgArchive      = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><rect x="3" y="4" width="14" height="3.5" rx="1"/><path d="M4.5 7.5v8a1.5 1.5 0 0 0 1.5 1.5h8a1.5 1.5 0 0 0 1.5-1.5v-8"/><line x1="8" y1="11" x2="12" y2="11"/></svg>`))
	svgMedia        = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><rect x="2.5" y="4" width="15" height="12" rx="2"/><polygon points="8.5,7.5 13.5,10 8.5,12.5" fill="currentColor" stroke="none"/></svg>`))
	svgAppPkg       = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><path d="M10 2.5l6.5 3.6v7.8L10 17.5l-6.5-3.6V6.1L10 2.5z"/><path d="M3.5 6.1L10 9.7l6.5-3.6M10 9.7v7.8"/></svg>`))
	svgReveal       = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 4.8A1.3 1.3 0 0 1 3.8 3.5h2.7l1.2 1.3h4.5a1.3 1.3 0 0 1 1.3 1.3v5.1a1.3 1.3 0 0 1-1.3 1.3H3.8a1.3 1.3 0 0 1-1.3-1.3V4.8z"/></svg>`))
	svgWhitelist    = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.2l4.8 2v3.7c0 2.9-2 5-4.8 6-2.8-1-4.8-3.1-4.8-6V4.2l4.8-2z"/></svg>`))
	svgChevronDown  = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 6.2L8 9.8L11.5 6.2"/></svg>`))
	svgChevronRight = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6.2 4.5L9.8 8L6.2 11.5"/></svg>`))
	svgSun          = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="8" cy="8" r="2.8"/><path d="M8 1.8v1.4M8 12.8v1.4M1.8 8h1.4M12.8 8h1.4M3.6 3.6l1 1M11.4 11.4l1 1M12.4 3.6l-1 1M4.6 11.4l-1 1"/></svg>`))
	svgMoon         = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M13.2 9.8A5.4 5.4 0 0 1 6.2 2.8a5.4 5.4 0 1 0 7 7z"/></svg>`))
	svgMonitor      = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2.6" width="12" height="8.4" rx="1.4"/><path d="M5.5 13.4h5M8 11v2.4"/></svg>`))
)

type checkVisualState int

const (
	checkUnchecked checkVisualState = iota
	checkChecked
	checkPartial
)

var (
	stCheckBoxUnchecked = s.Of(
		s.Width(18), s.Height(18), s.NoShrink(true),
		s.Radius(5),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(colorCardBg),
		s.BorderWidth(1.5),
		s.BorderColor(colorBorderMid),
		s.Hover(s.BorderColor(colorBrandBlue)),
	)
	stCheckBoxChecked = s.Of(
		s.Width(18), s.Height(18), s.NoShrink(true),
		s.Radius(5),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(colorBrandBlue),
		s.BorderWidth(1.5),
		s.BorderColor(colorBrandBlue),
		s.TextColor(s.RGB(255, 255, 255)),
		s.Hover(s.Background(colorBrandBlueHover), s.BorderColor(colorBrandBlueHover)),
	)
	stCheckBoxLocked = s.Of(
		s.Width(18), s.Height(18), s.NoShrink(true),
		s.Radius(5),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(colorBrandBlue),
		s.Opacity(0.45),
		s.TextColor(s.RGB(255, 255, 255)),
	)
)

// checkToggleBox renders a crisp 18x18 macOS checkbox with solid slate-blue fill vs clean border.
func checkToggleBox(stateFn func() checkVisualState, onClick func()) {
	myui.Box().Style(s.Dynamic(func() s.Attr {
		if stateFn() == checkUnchecked {
			return stCheckBoxUnchecked
		}
		return stCheckBoxChecked
	})).OnClick(onClick).Children(func() {
		myui.Show(func() bool { return stateFn() == checkChecked }, func() {
			myui.Icon(svgCheck).Style(s.Width(12), s.Height(12), s.TextColor(s.RGB(255, 255, 255)))
		})
		myui.Show(func() bool { return stateFn() == checkPartial }, func() {
			myui.Icon(svgMinus).Style(s.Width(12), s.Height(12), s.TextColor(s.RGB(255, 255, 255)))
		})
	})
}

func lockedCheckBox() {
	myui.Box().Style(stCheckBoxLocked).Children(func() {
		myui.Icon(svgCheck).Style(s.Width(12), s.Height(12), s.TextColor(s.RGB(255, 255, 255)))
	})
}

func iconActionButton(ic *myui.SVG, onClick func()) {
	myui.Box().Style(stIconActionBtn).OnClick(onClick).Children(func() {
		myui.Icon(ic).Style(s.Width(14), s.Height(14))
	})
}

func statusDot(col s.Color) {
	myui.Box().Style(s.Of(s.Width(6), s.Height(6), s.Radius(999), s.NoShrink(true), s.Background(col)))
}

func selectableRowStyle(selectedFn func() bool) s.Attr {
	return s.Of(stListRow, s.Dynamic(func() s.Attr {
		if selectedFn() {
			return s.Background(colorRowSelBg)
		}
		return s.Of()
	}))
}

func copyTextToClipboard(text string) {
	_ = mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(text)))))
}

func badgePill(label string, st s.Attr) {
	myui.Box().Style(st).Children(func() {
		myui.Text(label)
	})
}
