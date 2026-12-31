package ui

import (
	"fmt"
	"os"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"macos-diskclean/internal/analyzer"
	"macos-diskclean/internal/brand"
	"macos-diskclean/internal/cleaner"
	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/safety"
	"macos-diskclean/internal/uninstaller"
)

// AppModel holds shared engines and reactive signals for the main window.
type AppModel struct {
	HomeDir      string
	PrefsPath    string
	ApplyThemeFn func(core.ThemeMode)
	Guard        *safety.Guard
	Whitelist    *safety.WhitelistStore
	Cleaner      *cleaner.Engine
	Analyzer     *analyzer.Engine
	Uninstaller  *uninstaller.Engine

	// Global reactive state
	NavTab       *myui.Signal[string]
	DiskUsage    *myui.Signal[core.DiskUsage]
	HasFDA       *myui.Signal[bool]
	FDADismissed *myui.Signal[bool]
	CleanBadge   *myui.Signal[string]
	WhitelistSig *myui.Signal[[]safety.WhitelistEntry]
	ThemeMode    *myui.Signal[core.ThemeMode]
}

// NewAppModel wires all production engines with macOS defaults.
func NewAppModel() (*AppModel, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	ws, err := safety.NewWhitelistStore(home, "")
	if err != nil {
		return nil, err
	}
	guard := safety.NewGuard(home, ws, macos.NewProcessDetector())
	priv := macos.OSAScriptPrivExecutor{}

	cleanEng, err := cleaner.NewEngine(home, guard, priv)
	if err != nil {
		return nil, err
	}
	analyzeEng, err := analyzer.NewEngine(home, guard)
	if err != nil {
		return nil, err
	}
	uninstEng := uninstaller.NewEngine(home, guard, priv)

	return NewAppModelWithEngines(home, guard, ws, cleanEng, analyzeEng, uninstEng), nil
}

// NewAppModelWithEngines allows tests to inject isolated engines.
func NewAppModelWithEngines(
	home string,
	guard *safety.Guard,
	ws *safety.WhitelistStore,
	cleanEng *cleaner.Engine,
	analyzeEng *analyzer.Engine,
	uninstEng *uninstaller.Engine,
) *AppModel {
	usage, _ := macos.QueryDiskUsage("/")
	if usage.VolumeName == "" {
		usage.VolumeName = "Macintosh HD"
	}
	prefsPath := core.DefaultPreferencesPath(home)
	prefs := core.LoadPreferences(prefsPath)
	return &AppModel{
		HomeDir:      home,
		PrefsPath:    prefsPath,
		ApplyThemeFn: ApplySystemTheme,
		Guard:        guard,
		Whitelist:    ws,
		Cleaner:      cleanEng,
		Analyzer:     analyzeEng,
		Uninstaller:  uninstEng,
		NavTab:       myui.NewSignal("clean"),
		DiskUsage:    myui.NewSignal(usage),
		HasFDA:       myui.NewSignal(macos.HasFullDiskAccess(home)),
		FDADismissed: myui.NewSignal(false),
		CleanBadge:   myui.NewSignal(""),
		WhitelistSig: myui.NewSignalFunc(ws.List(), nil),
		ThemeMode:    myui.NewSignal(prefs.Theme),
	}
}

// ApplySystemTheme forwards a core.ThemeMode to MyGo's native window & UI appearance system.
func ApplySystemTheme(mode core.ThemeMode) {
	switch core.NormalizeThemeMode(mode) {
	case core.ThemeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case core.ThemeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

// SetThemeMode updates reactive appearance state, applies native macOS appearance, and persists to disk.
func (m *AppModel) SetThemeMode(mode core.ThemeMode) {
	norm := core.NormalizeThemeMode(mode)
	m.ThemeMode.Set(norm)
	if m.ApplyThemeFn != nil {
		m.ApplyThemeFn(norm)
	}
	_ = core.SavePreferences(m.PrefsPath, core.Preferences{Theme: norm})
}

// RefreshDiskAndFDA refreshes volume capacity and Full Disk Access state.
func (m *AppModel) RefreshDiskAndFDA() {
	if u, err := macos.QueryDiskUsage("/"); err == nil {
		m.DiskUsage.Set(u)
	}
	m.HasFDA.Set(macos.HasFullDiskAccess(m.HomeDir))
}

// RefreshWhitelist reloads whitelist entries into the reactive signal.
func (m *AppModel) RefreshWhitelist() {
	m.WhitelistSig.Set(m.Whitelist.List())
}

// RootView constructs the MyGo 1.0 Native UI root view per docs/DESIGN.md §2.
func (m *AppModel) RootView() func() {
	return func() {
		cleanState := newCleanViewState(m)
		analyzeState := newAnalyzeViewState(m)
		uninstallState := newUninstallViewState(m)
		settingsState := newSettingsViewState(m)

		myui.Row().Style(stRootRow).Children(func() {
			// Left Sidebar (216px) + Brand Header + Disk summary card at bottom
			myui.Column().Style(stSidebarWrap).Children(func() {
				// Brand lockup header (Logo + 清盘 / DiskSweep)
				logoBmp, _ := myui.DecodeBitmap(brand.IconPNG)
				myui.Row().Style(s.Of(
					s.Width(s.Fill),
					s.Padding(14, 14, 10, 14),
					s.Align(s.Center),
					s.Gap(10),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(s.Palette.Border),
				)).Children(func() {
					if logoBmp != nil {
						myui.Image(logoBmp).Style(s.Width(34), s.Height(34), s.Radius(999), s.NoShrink(true))
					}
					myui.Column().Style(s.Gap(1)).Children(func() {
						myui.Text(brand.AppNameCN).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
						myui.Text(brand.AppNameEN).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
				})

				myui.Sidebar(m.NavTab, func() {
					myui.SidebarSection("清理与分析", nil, func() {
						myui.SidebarItem("clean", svgSparkles, "磁盘垃圾清理").Children(func() {
							myui.Show(func() bool { return m.CleanBadge.Get() != "" }, func() {
								myui.Badge(m.CleanBadge)
							})
						})
						myui.SidebarItem("analyze", svgDrive, "磁盘空间分析")
						myui.SidebarItem("uninstall", svgApps, "应用彻底卸载")
					})
					myui.SidebarSection("安全与权限", nil, func() {
						myui.SidebarItem("settings", svgShield, "白名单与权限").Children(func() {
							myui.Show(func() bool { return !m.HasFDA.Get() }, func() {
								statusDot(colorNoticeDot)
							})
						})
					})
				}).Label("主导航").Style(s.Width(s.Fill), s.Grow(1), s.Background(s.Transparent))

				// Compact 3-way Appearance Switcher (Light / Dark / System) right above disk card
				myui.Box().Style(s.Of(
					s.Width(s.Fill),
					s.Padding(0, 12, 10, 12),
				)).Children(func() {
					myui.Row().Style(stSegContainer, s.Width(s.Fill)).Children(func() {
						renderSidebarThemeSeg(m, core.ThemeLight, svgSun, "浅色")
						renderSidebarThemeSeg(m, core.ThemeDark, svgMoon, "深色")
						renderSidebarThemeSeg(m, core.ThemeSystem, svgMonitor, "自动")
					})
				})

				// Bottom disk usage summary card (calm custom slim progress bar, no harsh red meter)
				myui.Column().Style(s.Of(
					s.Width(s.Fill),
					s.Padding(14, 14),
					s.Gap(7),
					s.BorderWidth(1, 0, 0, 0),
					s.BorderColor(colorBorderHair),
				)).Children(func() {
					myui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						myui.Text(func() string { return m.DiskUsage.Get().VolumeName }).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
						myui.Spacer()
						myui.Text(func() string {
							u := m.DiskUsage.Get()
							if u.TotalBytes == 0 {
								return ""
							}
							pct := float64(u.UsedBytes) * 100 / float64(u.TotalBytes)
							return fmt.Sprintf("%.0f%%", pct)
						}).Style(stRowSub, s.FontFeatures("tnum"))
					})

					// Slim 5px calm usage bar
					myui.Box().Style(s.Of(
						s.Width(s.Fill),
						s.Height(5),
						s.Radius(999),
						s.Background(colorDiskTrack),
					)).Children(func() {
						myui.Box().Style(s.Dynamic(func() s.Attr {
							u := m.DiskUsage.Get()
							ratio := 0.0
							if u.TotalBytes > 0 {
								ratio = float64(u.UsedBytes) / float64(u.TotalBytes)
								if ratio > 1 {
									ratio = 1
								}
							}
							barCol := colorDiskNormal
							if ratio >= 0.88 {
								barCol = colorDiskHigh
							}
							return s.Of(
								s.Width(s.Percent(float32(ratio * 100))),
								s.Height(5),
								s.Radius(999),
								s.Background(barCol),
							)
						}))
					})

					myui.Text(func() string {
						u := m.DiskUsage.Get()
						return fmt.Sprintf("可用 %s · 共 %s", core.FormatUintBytes(u.AvailableBytes), core.FormatUintBytes(u.TotalBytes))
					}).Style(stRowSub, s.FontFeatures("tnum"))
				})
			})

			// Right Main Column
			myui.Column().Style(stMainCol).Children(func() {
				// Calm neutral inline FDA notice bar (hidden on Settings tab to avoid duplicate banners)
				myui.Show(func() bool { return !m.HasFDA.Get() && !m.FDADismissed.Get() && m.NavTab.Get() != "settings" }, func() {
					myui.Row().Style(stFDABanner).Children(func() {
						statusDot(colorNoticeDot)
						myui.Text("未开启完全磁盘访问权限（FDA），部分受保护目录可能无法扫描").Style(
							s.FontSize(12),
							s.TextColor(s.Palette.TextMuted),
						)
						myui.Spacer()
						myui.Button("重新检测").Style(svgGhostBtn).OnClick(func() {
							m.RefreshDiskAndFDA()
						})
						myui.Button("前往系统设置").Style(stSubtleBtn).OnClick(func() {
							_ = macos.OpenFullDiskAccessSettings()
						})
						myui.Button("×").Style(svgGhostBtn).OnClick(func() {
							m.FDADismissed.Set(true)
						})
					})
				})

				// Module views switched by NavTab
				myui.Show(func() bool { return m.NavTab.Get() == "clean" }, func() {
					renderCleanView(cleanState)
				})
				myui.Show(func() bool { return m.NavTab.Get() == "analyze" }, func() {
					renderAnalyzeView(analyzeState)
				})
				myui.Show(func() bool { return m.NavTab.Get() == "uninstall" }, func() {
					renderUninstallView(uninstallState)
				})
				myui.Show(func() bool { return m.NavTab.Get() == "settings" }, func() {
					renderSettingsView(settingsState)
				})
			})
		})
	}
}

func renderSidebarThemeSeg(m *AppModel, mode core.ThemeMode, ic *myui.SVG, label string) {
	myui.Row().Style(s.Dynamic(func() s.Attr {
		base := s.Of(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Padding(4, 4))
		if m.ThemeMode.Get() == mode {
			return s.Of(stSegItemActive, base)
		}
		return s.Of(stSegItem, base)
	})).OnClick(func() {
		m.SetThemeMode(mode)
	}).Children(func() {
		myui.Icon(ic).Style(s.Width(13), s.Height(13), s.NoShrink(true))
		myui.Text(label).Style(s.FontSize(11.5))
	})
}
