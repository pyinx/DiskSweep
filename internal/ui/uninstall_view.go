package ui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/uninstaller"
)

type uninstallViewState struct {
	app            *AppModel
	splitWidth     *myui.Signal[float32]
	apps           *myui.Signal[[]uninstaller.AppInfo]
	loading        *myui.Signal[bool]
	query          *myui.Signal[string]
	sortBy         *myui.Signal[string] // "按体积", "按最近使用", "按名称"
	selectedApp    *myui.Signal[*uninstaller.AppInfo]
	leftovers      *myui.Signal[[]uninstaller.LeftoverItem]
	leftoverSel    *myui.Signal[map[string]bool]
	confirmOpen    *myui.Signal[bool]
	confirmMsg     *myui.Signal[string]
	forceQuitOpen  *myui.Signal[bool]
	forceQuitApp   *myui.Signal[string]
	forceQuitCh    chan uninstaller.QuitDecision
	uninstalling   *myui.Signal[bool]
	statusText     *myui.Signal[string]
	lastSummary    *myui.Signal[*uninstaller.UninstallSummary]
	started        bool
}

func newUninstallViewState(app *AppModel) *uninstallViewState {
	return &uninstallViewState{
		app:           app,
		splitWidth:    myui.NewSignal[float32](320),
		apps:          myui.NewSignalFunc([]uninstaller.AppInfo(nil), nil),
		loading:       myui.NewSignal(false),
		query:         myui.NewSignal(""),
		sortBy:        myui.NewSignal("按体积"),
		selectedApp:   myui.NewSignal[*uninstaller.AppInfo](nil),
		leftovers:     myui.NewSignalFunc([]uninstaller.LeftoverItem(nil), nil),
		leftoverSel:   myui.NewSignalFunc(map[string]bool{}, nil),
		confirmOpen:   myui.NewSignal(false),
		confirmMsg:    myui.NewSignal(""),
		forceQuitOpen: myui.NewSignal(false),
		forceQuitApp:  myui.NewSignal(""),
		uninstalling:  myui.NewSignal(false),
		statusText:    myui.NewSignal(""),
		lastSummary:   myui.NewSignal[*uninstaller.UninstallSummary](nil),
	}
}

func (st *uninstallViewState) refreshApps(uiCtx *myui.Context) {
	st.loading.Set(true)
	go func() {
		list, _ := st.app.Uninstaller.ListApps()
		uiCtx.Post(func() {
			st.apps.Set(list)
			st.loading.Set(false)
		})
	}()
}

func (st *uninstallViewState) selectApp(uiCtx *myui.Context, app uninstaller.AppInfo) {
	cp := app
	st.selectedApp.Set(&cp)
	st.lastSummary.Set(nil)
	st.leftovers.Set(nil)
	st.leftoverSel.Set(map[string]bool{})

	go func() {
		lf := st.app.Uninstaller.ScanLeftovers(cp)
		sel := make(map[string]bool, len(lf))
		for _, it := range lf {
			sel[it.ID] = true
		}
		uiCtx.Post(func() {
			st.leftovers.Set(lf)
			st.leftoverSel.Set(sel)
		})
	}()
}

func (st *uninstallViewState) filteredApps() []uninstaller.AppInfo {
	all := st.apps.Get()
	q := strings.ToLower(strings.TrimSpace(st.query.Get()))
	sortMode := st.sortBy.Get()

	out := make([]uninstaller.AppInfo, 0, len(all))
	for _, a := range all {
		if q != "" && !strings.Contains(strings.ToLower(a.Name), q) && !strings.Contains(strings.ToLower(a.BundleID), q) {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		switch sortMode {
		case "按最近使用":
			return out[i].LastUsed.Before(out[j].LastUsed) // oldest unused first
		case "按名称":
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		default:
			if out[i].AppBytes != out[j].AppBytes {
				return out[i].AppBytes > out[j].AppBytes
			}
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
	})
	return out
}

func (st *uninstallViewState) selectedTotals() (count int, userBytes, sysBytes, totalBytes int64, needsAdmin bool) {
	app := st.selectedApp.Get()
	if app == nil {
		return
	}
	count = 1
	totalBytes = app.AppBytes
	needsAdmin = app.NeedsAdminApp
	sel := st.leftoverSel.Get()
	for _, lf := range st.leftovers.Get() {
		if !sel[lf.ID] {
			continue
		}
		count++
		totalBytes += lf.Bytes
		if lf.IsSystem {
			sysBytes += lf.Bytes
			needsAdmin = true
		} else {
			userBytes += lf.Bytes
		}
	}
	return
}

func (st *uninstallViewState) executeUninstall(uiCtx *myui.Context) {
	app := st.selectedApp.Peek()
	if app == nil {
		return
	}
	sel := st.leftoverSel.Peek()
	raw := st.leftovers.Peek()
	lfCopy := make([]uninstaller.LeftoverItem, len(raw))
	for i, it := range raw {
		it.Selected = sel[it.ID]
		lfCopy[i] = it
	}

	st.uninstalling.Set(true)
	st.statusText.Set("正在卸载 " + app.Name + "（若应用运行中将尝试在 5 秒内优雅退出）…")

	go func() {
		sum := st.app.Uninstaller.Uninstall(*app, lfCopy, func(appName string) uninstaller.QuitDecision {
			ch := make(chan uninstaller.QuitDecision, 1)
			uiCtx.Post(func() {
				st.forceQuitCh = ch
				st.forceQuitApp.Set(appName)
				st.forceQuitOpen.Set(true)
			})
			return <-ch
		})
		uiCtx.Post(func() {
			st.uninstalling.Set(false)
			st.statusText.Set("")
			st.lastSummary.Set(sum)
			st.app.RefreshDiskAndFDA()
			if sum.Aborted {
				uiCtx.Toast(fmt.Sprintf("已中止卸载 %s：%s", sum.AppName, sum.AbortReason))
			} else {
				uiCtx.Toast(fmt.Sprintf("已将 %s 及关联残留（%s）移到废纸篓", sum.AppName, core.FormatBytes(sum.TrashedBytes)))
				st.selectedApp.Set(nil)
				st.leftovers.Set(nil)
				st.refreshApps(uiCtx)
			}
		})
	}()
}

func (st *uninstallViewState) sendForceQuitDecision(d uninstaller.QuitDecision) {
	if st.forceQuitCh != nil {
		select {
		case st.forceQuitCh <- d:
		default:
		}
		st.forceQuitCh = nil
	}
}

func renderUninstallView(st *uninstallViewState) {
	uiCtx := myui.Current()
	if !st.started {
		st.started = true
		// Defer initial signal writes out of component render body via uiCtx.Post.
		uiCtx.Post(func() {
			st.refreshApps(uiCtx)
		})
	}
	// If user dismisses Force Quit dialog with Escape, unblock goroutine safely as QuitSkip.
	myui.Effect(func() {
		if !st.forceQuitOpen.Get() {
			st.sendForceQuitDecision(uninstaller.QuitSkip)
		}
	})

	myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		// Top Bar
		myui.Row().Style(stTopBar).Children(func() {
			myui.Text("应用彻底卸载").Style(stTitle)
			myui.Text("已自动隐藏 macOS 系统自带应用").Style(stRowSub)
			myui.Spacer()
			myui.Button("刷新列表").Style(stSubtleBtn).Disabled(st.loading).OnClick(func() {
				st.refreshApps(uiCtx)
			})
		})

		// Split layout: Left 320px app list | Right leftover detail
		myui.Split(st.splitWidth, func() {
			// Left Pane: Search + Sort + App List
			myui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				myui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
					myui.SearchField(st.query).Placeholder("搜索应用名或 Bundle ID").Style(s.Width(s.Fill))
					myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
						myui.Text("排序：").Style(stRowSub)
						myui.Select(st.sortBy, []string{"按体积", "按最近使用", "按名称"}).Style(s.Grow(1))
					})
				})

				myui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(8), s.Gap(2)).Children(func() {
					myui.Show(st.loading, func() {
						myui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(12)).Children(func() {
							myui.Spinner()
							myui.Text("正在扫描已安装应用…").Style(stRowSub)
						})
					}, func() {
						myui.Dynamic(func() {
							list := st.filteredApps()
							if len(list) == 0 {
								myui.Text("未找到匹配的第三方应用").Style(stRowSub, s.Padding(12))
								return
							}
							now := time.Now()
							curSel := st.selectedApp.Get()
							for _, a := range list {
								app := a
								isSel := curSel != nil && curSel.Path == app.Path
								rowStyle := stListRow
								if isSel {
									rowStyle = s.Of(stListRow, s.Background(s.Palette.Selection))
								}
								myui.Row().Style(rowStyle).Children(func() {
									myui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
										myui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
											myui.Text(app.Name).Style(stRowTitle, s.FontWeight(s.Medium))
											if app.Running {
												badgePill("运行中", stPillSafe)
											}
										})
										myui.Text(core.FormatRelativeTime(app.LastUsed, now)).Style(stRowSub)
									})
									myui.Text(core.FormatBytes(app.AppBytes)).Style(stSizeCol, s.Width(72))
								}).OnClick(func() {
									st.selectApp(uiCtx, app)
								})
							}
						})
					})
				})
			})
		}, func() {
			// Right Pane: Detail & Leftovers
			myui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				myui.Show(st.uninstalling, func() {
					myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
						myui.Spinner()
						myui.Text(st.statusText).Style(stRowTitle)
					})
				}, func() {
					myui.Dynamic(func() {
						app := st.selectedApp.Get()
						if app == nil {
							myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
								myui.Text("从左侧选择一个应用以查看关联残留文件").Style(stSectionTitle)
								myui.Text("卸载时将应用本体与已勾选的用户级/系统级残留一并移入废纸篓，避免不可逆误删。").Style(stRowSub)
								if sum := st.lastSummary.Get(); sum != nil {
									myui.Column().Style(stCard, s.MaxWidth(460), s.MarginTop(12)).Children(func() {
										myui.Text("上次卸载：" + sum.AppName).Style(stSectionTitle)
										if sum.Aborted {
											myui.Text("已中止：" + string(sum.AbortReason)).Style(s.TextColor(colorReviewFg))
										} else {
											myui.Text(fmt.Sprintf("已移入废纸篓 %d 项（%s） · 失败 %d 项",
												len(sum.Trashed), core.FormatBytes(sum.TrashedBytes), len(sum.Failed))).Style(stRowSub)
										}
									})
								}
							})
							return
						}

						cnt, userB, sysB, totalB, needsAdmin := st.selectedTotals()

						myui.ScrollView().Style(stPageScroll).Children(func() {
							// App Header Card
							myui.Column().Style(stCard).Children(func() {
								myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
									myui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
										myui.Text(app.Name).Style(stTitle)
										myui.Text(app.BundleID + " · " + app.Path).Style(stMonoSub)
									})
									myui.Text(core.FormatBytes(totalB)).Style(stHeroNumber)
								})
								myui.Text(fmt.Sprintf("本体 %s + 用户级残留 %s + 系统级残留 %s",
									core.FormatBytes(app.AppBytes), core.FormatBytes(userB), core.FormatBytes(sysB))).Style(stRowSub, s.FontFeatures("tnum"))
								if app.Running {
									myui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(7, 11), s.Radius(7), s.Background(colorReviewBg))).Children(func() {
										myui.Text("该应用当前正在运行，卸载前将自动尝试优雅退出（最多等待 5 秒）").Style(s.FontSize(12), s.TextColor(colorReviewFg))
									})
								}
							})

							// App Bundle Row (locked checked)
							myui.Column().Style(stCard).Children(func() {
								myui.Text("应用本体（卸载必选）").Style(stSectionTitle)
								myui.Row().Style(s.Of(stListRow, s.Background(colorRowSelBg))).Children(func() {
									lockedCheckBox()
									myui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
										myui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
											myui.Text(filepath.Base(app.Path)).Style(stRowTitle)
											if app.NeedsAdminApp {
												badgePill("需管理员", stPillReview)
											}
										})
										myui.Text(app.Path).Style(stMonoSub)
									})
									myui.Text(core.FormatBytes(app.AppBytes)).Style(stSizeCol, s.Width(80))
									iconActionButton(svgReveal, func() { _ = macos.RevealInFinder(app.Path) })
								})
							})

							// Leftovers split into User-level & System-level
							var userList, sysList []uninstaller.LeftoverItem
							for _, lf := range st.leftovers.Get() {
								if lf.IsSystem {
									sysList = append(sysList, lf)
								} else {
									userList = append(userList, lf)
								}
							}
							renderLeftoverSection(st, "用户级残留（取消勾选可保留对应配置）", userList, false)
							if len(sysList) > 0 {
								renderLeftoverSection(st, "系统级残留（需管理员授权）", sysList, true)
							}
						})

						// Bottom Bar
						myui.Row().Style(stBottomBar).Children(func() {
							myui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
								myui.Text(fmt.Sprintf("将移到废纸篓：%d 项 · 共 %s（可从废纸篓恢复）", cnt, core.FormatBytes(totalB))).Style(stRowTitle, s.FontFeatures("tnum"))
								if needsAdmin {
									myui.Text("含系统级文件，卸载时将请求一次管理员授权；取消授权不会造成半卸载").Style(s.FontSize(11.5), s.TextColor(colorReviewFg))
								}
							})
							myui.Button("移到废纸篓并卸载").Style(stDangerBtn).OnClick(func() {
								st.confirmMsg.Set(fmt.Sprintf("确认将「%s」本体及已勾选的 %d 项关联残留（共 %s）移到废纸篓？\n移入废纸篓后仍可从废纸篓恢复。",
									app.Name, cnt-1, core.FormatBytes(totalB)))
								st.confirmOpen.Set(true)
							})
						})
					})
				})
			})
		}).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))

		// Confirm Uninstall AlertDialog
		myui.AlertDialog(st.confirmOpen, "确认卸载并移到废纸篓？", st.confirmMsg,
			myui.AlertButton{Label: "取消"},
			myui.AlertButton{
				Label: "移到废纸篓并卸载",
				OnClick: func() {
					st.executeUninstall(uiCtx)
				},
			},
		)

		// Force Quit Dialog (shown only if graceful 5s quit times out)
		myui.AlertDialog(st.forceQuitOpen, func() string {
			return "强制退出 " + st.forceQuitApp.Get() + "？"
		}, "等待 5 秒后该应用仍未退出。强制退出可能导致应用内未保存的数据丢失。",
			myui.AlertButton{
				Label: "跳过此应用",
				OnClick: func() {
					st.sendForceQuitDecision(uninstaller.QuitSkip)
				},
			},
			myui.AlertButton{
				Label:       "强制退出",
				Destructive: true,
				OnClick: func() {
					st.sendForceQuitDecision(uninstaller.QuitForce)
				},
			},
		)
	})
}

func renderLeftoverSection(st *uninstallViewState, title string, items []uninstaller.LeftoverItem, isSys bool) {
	myui.Column().Style(stCard).Children(func() {
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			myui.Text(title).Style(stSectionTitle)
			if isSys {
				badgePill("需管理员", stPillReview)
			}
			myui.Spacer()
			myui.Text(fmt.Sprintf("%d 项", len(items))).Style(stRowSub)
		})
		if len(items) == 0 {
			myui.Text("未发现此类残留文件").Style(stRowSub)
			return
		}
		myui.Divider()
		for _, item := range items {
			lf := item
			myui.Row().Style(selectableRowStyle(func() bool {
				return st.leftoverSel.Get()[lf.ID]
			})).Children(func() {
				checkToggleBox(func() checkVisualState {
					if st.leftoverSel.Get()[lf.ID] {
						return checkChecked
					}
					return checkUnchecked
				}, func() {
					cur := st.leftoverSel.Peek()
					next := make(map[string]bool, len(cur)+1)
					for k, v := range cur {
						next[k] = v
					}
					next[lf.ID] = !next[lf.ID]
					st.leftoverSel.Set(next)
				})
					myui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						myui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							badgePill(lf.Kind, stPillManual)
							myui.Text(filepath.Base(lf.Path)).Style(stRowTitle)
						})
						myui.Text(lf.Path).Style(stMonoSub)
					}).OnClick(func() {
						cur := st.leftoverSel.Peek()
						next := make(map[string]bool, len(cur)+1)
						for k, v := range cur {
							next[k] = v
						}
						next[lf.ID] = !next[lf.ID]
						st.leftoverSel.Set(next)
					})
				myui.Text(core.FormatBytes(lf.Bytes)).Style(stSizeCol, s.Width(80))
				iconActionButton(svgReveal, func() { _ = macos.RevealInFinder(lf.Path) })
			})
		}
	})
}
