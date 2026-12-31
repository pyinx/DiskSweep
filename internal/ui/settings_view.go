package ui

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/safety"
)

type settingsViewState struct {
	app           *AppModel
	patternInput  *myui.Signal[string]
	inputError    *myui.Signal[string]
	showProtected *myui.Signal[bool]
}

func newSettingsViewState(app *AppModel) *settingsViewState {
	return &settingsViewState{
		app:           app,
		patternInput:  myui.NewSignal(""),
		inputError:    myui.NewSignal(""),
		showProtected: myui.NewSignal(true),
	}
}

func renderSettingsView(st *settingsViewState) {
	ctx := myui.Current()

	myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		// Top Bar
		myui.Row().Style(stTopBar).Children(func() {
			myui.Text("白名单与权限").Style(stTitle)
			myui.Spacer()
			myui.Button("重新检测权限").Style(stSubtleBtn).OnClick(func() {
				st.app.RefreshDiskAndFDA()
				if st.app.HasFDA.Peek() {
					ctx.Toast("完全磁盘访问权限已开启")
				} else {
					ctx.Toast("尚未检测到完全磁盘访问权限")
				}
			})
		})

		myui.ScrollView().Style(stPageScroll).Children(func() {
			myui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Gap(14)).Children(func() {
				// 0. Appearance Theme Card (Industry standard: Light / Dark / System, persisted)
				myui.Column().Style(stCard).Children(func() {
					myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
						myui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							myui.Text("外观主题").Style(stSectionTitle)
							myui.Text("自由切换浅色或深色界面，或自动跟随 macOS 系统外观变化").Style(stRowSub)
						})
						myui.Row().Style(stSegContainer).Children(func() {
							renderThemeOptionBtn(st.app, core.ThemeLight, svgSun, "浅色")
							renderThemeOptionBtn(st.app, core.ThemeDark, svgMoon, "深色")
							renderThemeOptionBtn(st.app, core.ThemeSystem, svgMonitor, "跟随系统")
						})
					})
				})

				// 1. FDA Permission Status Card
				myui.Column().Style(stCard).Children(func() {
					myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
						myui.Text("完全磁盘访问权限（Full Disk Access）").Style(stSectionTitle)
						myui.Show(st.app.HasFDA, func() {
							badgePill("已开启", stPillSafe)
						}, func() {
							badgePill("未开启", stPillReview)
						})
						myui.Spacer()
						myui.Button("前往系统设置").Style(stSubtleBtn).OnClick(func() {
							_ = macos.OpenFullDiskAccessSettings()
						})
					})
					myui.Text("开启后可扫描 Safari、Mail、沙盒容器与系统诊断缓存并获得更准确的磁盘占用统计；授权后请重开应用使其完全生效。").Style(stRowSub)
				})

				// 2. Custom Whitelist Card
				myui.Column().Style(stCard).Children(func() {
					myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						myui.Text("自定义白名单（仅作用于磁盘垃圾清理）").Style(stSectionTitle)
						myui.Spacer()
						myui.Button("添加目录…").Style(stSubtleBtn).OnClick(func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Title:     "选择永不清理的目录",
								Directory: true,
								Multiple:  true,
							})
							if err != nil || len(paths) == 0 {
								return
							}
							added := 0
							for _, p := range paths {
								if aerr := st.app.Whitelist.Add(p, safety.SourceManual); aerr != nil {
									st.inputError.Set(aerr.Error())
								} else {
									added++
								}
							}
							if added > 0 {
								st.inputError.Set("")
								st.app.RefreshWhitelist()
								ctx.Toast("已加入白名单")
							}
						})
					})

					myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						myui.TextInput(st.patternInput).Placeholder("输入路径或规则模式，如 ~/Library/Caches/com.example.keepme").Style(s.Grow(1))
						myui.Button("添加规则").Style(stDangerBtn, s.Padding(6, 14), s.FontSize(12.5)).OnClick(func() {
							pat := st.patternInput.Peek()
							if err := st.app.Whitelist.Add(pat, safety.SourceManual); err != nil {
								st.inputError.Set(err.Error())
								return
							}
							st.patternInput.Set("")
							st.inputError.Set("")
							st.app.RefreshWhitelist()
							ctx.Toast("已添加白名单规则")
						})
					})

					myui.Show(func() bool { return st.inputError.Get() != "" }, func() {
						myui.Text(st.inputError).Style(s.FontSize(12), s.TextColor(colorDangerFg))
					})

					myui.Divider()

					myui.Show(func() bool { return len(st.app.WhitelistSig.Get()) == 0 }, func() {
						myui.Text("暂无自定义白名单规则。也可在「磁盘垃圾清理」预览列表中点击行尾盾牌图标快速加入白名单。").Style(stRowSub)
					}, func() {
						myui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
							myui.For(st.app.WhitelistSig, func(e safety.WhitelistEntry) string { return e.Pattern }, func(e safety.WhitelistEntry) {
								myui.Row().Style(s.Of(
									s.Width(s.Fill),
									s.Padding(7, 8),
									s.Align(s.Center),
									s.Gap(10),
									s.BorderWidth(0, 0, 1, 0),
									s.BorderColor(colorBorderHair),
									s.Hover(s.Background(colorRowHoverBg)),
								)).Children(func() {
									myui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
										myui.Text(e.Pattern).Style(stMonoSub, s.TextColor(s.Palette.Text))
										myui.Text(sourceLabel(e.Source) + " · " + e.AddedAt.Format("2006-01-02")).Style(stRowSub)
									})
									myui.Button("移除").Style(svgGhostBtn).OnClick(func() {
										_ = st.app.Whitelist.Remove(e.Pattern)
										st.app.RefreshWhitelist()
										ctx.Toast("已从白名单移除")
									})
								})
							})
						})
					})
				})

				// 3. Built-in Hard Protection Summary (Read-only)
				myui.Column().Style(stCard).Children(func() {
					myui.Collapsible("内置安全保护清单（只读，不可关闭）", st.showProtected, func() {
						myui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
							for _, item := range safety.BuiltinProtectionSummaries() {
								myui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
									myui.Text(item.Title).Style(stRowTitle, s.FontWeight(s.Medium))
									myui.Text(item.Description).Style(stRowSub)
									myui.Text("范围：" + item.Examples).Style(stMonoSub)
								})
							}
						})
					})
				})
			})
		})
	})
}

func renderThemeOptionBtn(app *AppModel, mode core.ThemeMode, ic *myui.SVG, label string) {
	myui.Row().Style(s.Dynamic(func() s.Attr {
		base := s.Of(s.Align(s.Center), s.Justify(s.Center), s.Gap(5), s.Padding(5, 11))
		if app.ThemeMode.Get() == mode {
			return s.Of(stSegItemActive, base)
		}
		return s.Of(stSegItem, base)
	})).OnClick(func() {
		app.SetThemeMode(mode)
	}).Children(func() {
		myui.Icon(ic).Style(s.Width(13), s.Height(13), s.NoShrink(true))
		myui.Text(label).Style(s.FontSize(12))
	})
}

func sourceLabel(src safety.WhitelistSource) string {
	switch src {
	case safety.SourceCleanView:
		return "从清理页加入"
	case safety.SourceMole:
		return "从 Mole 导入"
	default:
		return "手动添加"
	}
}
