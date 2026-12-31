package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"macos-diskclean/internal/brand"
	"macos-diskclean/internal/cleaner"
	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/safety"
)

type cleanPhase int

const (
	cleanPhaseIdle cleanPhase = iota
	cleanPhaseScanning
	cleanPhaseReview
	cleanPhaseCleaning
	cleanPhaseResult
)

type cleanViewState struct {
	app            *AppModel
	phase          *myui.Signal[cleanPhase]
	scanProgress   *myui.Signal[string]
	scanBytes      *myui.Signal[int64]
	scanPct        *myui.Signal[float64]
	groups         *myui.Signal[[]cleaner.CategoryGroup]
	searchQuery    *myui.Signal[string]
	selectedMap    *myui.Signal[map[string]bool]
	expandedMap    *myui.Signal[map[string]bool]
	confirmOpen    *myui.Signal[bool]
	confirmMsg     *myui.Signal[string]
	cleanProgress  *myui.Signal[string]
	cleanFreed     *myui.Signal[int64]
	cleanPct       *myui.Signal[float64]
	summary        *myui.Signal[*cleaner.CleanSummary]
	cancelFn       context.CancelFunc
}

func newCleanViewState(app *AppModel) *cleanViewState {
	return &cleanViewState{
		app:           app,
		phase:         myui.NewSignal(cleanPhaseIdle),
		scanProgress:  myui.NewSignal(""),
		scanBytes:     myui.NewSignal(int64(0)),
		scanPct:       myui.NewSignal(0.0),
		groups:        myui.NewSignalFunc([]cleaner.CategoryGroup(nil), nil),
		searchQuery:   myui.NewSignal(""),
		selectedMap:   myui.NewSignalFunc(map[string]bool{}, nil),
		expandedMap:   myui.NewSignalFunc(map[string]bool{}, nil),
		confirmOpen:   myui.NewSignal(false),
		confirmMsg:    myui.NewSignal(""),
		cleanProgress: myui.NewSignal(""),
		cleanFreed:    myui.NewSignal(int64(0)),
		cleanPct:      myui.NewSignal(0.0),
		summary:       myui.NewSignal[*cleaner.CleanSummary](nil),
	}
}

func (st *cleanViewState) selectedItems() []cleaner.CleanItem {
	sel := st.selectedMap.Peek()
	var out []cleaner.CleanItem
	for _, g := range st.groups.Peek() {
		for _, it := range g.Items {
			if it.Safety != core.SafetyManual && sel[it.ID] {
				out = append(out, it)
			}
		}
	}
	return out
}

func (st *cleanViewState) selectionStats() (count int, bytes int64, hasAdmin bool, reviewItems []cleaner.CleanItem) {
	sel := st.selectedMap.Get()
	for _, g := range st.groups.Get() {
		for _, it := range g.Items {
			if it.Safety != core.SafetyManual && sel[it.ID] {
				count++
				bytes += it.Bytes
				if it.NeedsAdmin {
					hasAdmin = true
				}
				if it.Safety == core.SafetyReview {
					reviewItems = append(reviewItems, it)
				}
			}
		}
	}
	return
}

func (st *cleanViewState) filteredGroups() []cleaner.CategoryGroup {
	gs := st.groups.Get()
	q := strings.ToLower(strings.TrimSpace(st.searchQuery.Get()))
	if q == "" {
		return gs
	}
	var out []cleaner.CategoryGroup
	for _, g := range gs {
		var matched []cleaner.CleanItem
		var total int64
		for _, it := range g.Items {
			if strings.Contains(strings.ToLower(it.Name), q) ||
				strings.Contains(strings.ToLower(it.Path), q) ||
				strings.Contains(strings.ToLower(g.Name), q) {
				matched = append(matched, it)
				total += it.Bytes
			}
		}
		if len(matched) > 0 {
			g.Items = matched
			g.TotalBytes = total
			out = append(out, g)
		}
	}
	return out
}

func (st *cleanViewState) setAllExpanded(open bool) {
	next := make(map[string]bool)
	for _, g := range st.groups.Peek() {
		next[g.Name] = open
	}
	st.expandedMap.Set(next)
}

func (st *cleanViewState) toggleExpanded(catName string) {
	cur := st.expandedMap.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	next[catName] = !next[catName]
	st.expandedMap.Set(next)
}

func (st *cleanViewState) tierTotals() (safeB, reviewB, manualB int64) {
	for _, g := range st.groups.Get() {
		for _, it := range g.Items {
			switch it.Safety {
			case core.SafetySafe:
				safeB += it.Bytes
			case core.SafetyReview:
				reviewB += it.Bytes
			case core.SafetyManual:
				manualB += it.Bytes
			}
		}
	}
	return
}

func (st *cleanViewState) totalScanStats() (items int, bytes int64, cats int) {
	gs := st.groups.Get()
	cats = len(gs)
	for _, g := range gs {
		for _, it := range g.Items {
			items++
			if it.Safety != core.SafetyManual {
				bytes += it.Bytes
			}
		}
	}
	return
}

func (st *cleanViewState) applyPreset(mode string) {
	next := make(map[string]bool)
	for _, g := range st.groups.Peek() {
		for _, it := range g.Items {
			if it.Safety == core.SafetyManual {
				continue
			}
			switch mode {
			case "recommended":
				if it.Safety == core.SafetySafe {
					next[it.ID] = true
				}
			case "all":
				next[it.ID] = true
			case "none":
				// leave false
			}
		}
	}
	st.selectedMap.Set(next)
}

func (st *cleanViewState) toggleItem(id string) {
	cur := st.selectedMap.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	next[id] = !next[id]
	st.selectedMap.Set(next)
}

func (st *cleanViewState) toggleCategory(catName string) {
	cur := st.selectedMap.Peek()
	next := make(map[string]bool, len(cur)+8)
	for k, v := range cur {
		next[k] = v
	}
	var selectable []cleaner.CleanItem
	allSelected := true
	for _, g := range st.groups.Peek() {
		if g.Name != catName {
			continue
		}
		for _, it := range g.Items {
			if it.Safety == core.SafetyManual {
				continue
			}
			selectable = append(selectable, it)
			if !cur[it.ID] {
				allSelected = false
			}
		}
	}
	target := !allSelected
	for _, it := range selectable {
		next[it.ID] = target
	}
	st.selectedMap.Set(next)
}

func (st *cleanViewState) startScan(uiCtx *myui.Context) {
	if st.cancelFn != nil {
		st.cancelFn()
	}
	scanCtx, cancel := context.WithCancel(context.Background())
	st.cancelFn = cancel
	st.phase.Set(cleanPhaseScanning)
	st.scanProgress.Set("正在准备扫描…")
	st.scanBytes.Set(0)
	st.scanPct.Set(0)

	go func() {
		res, err := st.app.Cleaner.Scan(scanCtx, func(_ string, current string, bytesSoFar int64, done, total int) {
			pct := 0.0
			if total > 0 {
				pct = float64(done) / float64(total)
			}
			uiCtx.Post(func() {
				st.scanProgress.Set("正在扫描：" + current)
				st.scanBytes.Set(bytesSoFar)
				st.scanPct.Set(pct)
			})
		})
		uiCtx.Post(func() {
			if err != nil {
				st.phase.Set(cleanPhaseIdle)
				uiCtx.Toast("已取消扫描")
				return
			}
			sel := make(map[string]bool)
			exp := make(map[string]bool)
			for i, g := range res.Groups {
				if i < 3 {
					exp[g.Name] = true
				}
				for _, it := range g.Items {
					if it.Selected && it.Safety == core.SafetySafe {
						sel[it.ID] = true
					}
				}
			}
			st.groups.Set(res.Groups)
			st.selectedMap.Set(sel)
			st.expandedMap.Set(exp)
			if res.TotalBytes > 0 {
				st.app.CleanBadge.Set(core.FormatBytes(res.TotalBytes))
			} else {
				st.app.CleanBadge.Set("")
			}
			st.app.RefreshDiskAndFDA()
			st.phase.Set(cleanPhaseReview)
		})
	}()
}

func (st *cleanViewState) startClean(uiCtx *myui.Context) {
	items := st.selectedItems()
	if len(items) == 0 {
		return
	}
	if st.cancelFn != nil {
		st.cancelFn()
	}
	execCtx, cancel := context.WithCancel(context.Background())
	st.cancelFn = cancel
	st.phase.Set(cleanPhaseCleaning)
	st.cleanProgress.Set("正在复查运行中进程并准备清理…")
	st.cleanFreed.Set(0)
	st.cleanPct.Set(0)

	go func() {
		sum := st.app.Cleaner.Execute(execCtx, items, func(_ string, current string, freed int64, done, total int) {
			pct := 0.0
			if total > 0 {
				pct = float64(done) / float64(total)
			}
			uiCtx.Post(func() {
				st.cleanProgress.Set("正在清理：" + current)
				st.cleanFreed.Set(freed)
				st.cleanPct.Set(pct)
			})
		})
		uiCtx.Post(func() {
			st.summary.Set(sum)
			st.app.CleanBadge.Set("")
			st.app.RefreshDiskAndFDA()
			st.phase.Set(cleanPhaseResult)
		})
	}()
}

func (st *cleanViewState) whitelistAndRemove(uiCtx *myui.Context, pattern, label string) {
	if err := st.app.Whitelist.Add(pattern, safety.SourceCleanView); err != nil {
		uiCtx.Toast("加入白名单失败：" + err.Error())
		return
	}
	st.app.RefreshWhitelist()

	// Immediately hide matched items from current preview & unselect them.
	oldGroups := st.groups.Peek()
	var nextGroups []cleaner.CategoryGroup
	nextSel := make(map[string]bool)
	curSel := st.selectedMap.Peek()

	for _, g := range oldGroups {
		var kept []cleaner.CleanItem
		var catBytes int64
		for _, it := range g.Items {
			if st.app.Whitelist.Matches(it.Path) {
				continue
			}
			kept = append(kept, it)
			catBytes += it.Bytes
			if curSel[it.ID] {
				nextSel[it.ID] = true
			}
		}
		if len(kept) > 0 {
			g.Items = kept
			g.TotalBytes = catBytes
			nextGroups = append(nextGroups, g)
		}
	}
	st.groups.Set(nextGroups)
	st.selectedMap.Set(nextSel)

	uiCtx.ToastAction("已将「"+label+"」加入白名单", "撤销", func() {
		_ = st.app.Whitelist.Remove(pattern)
		st.app.RefreshWhitelist()
		st.groups.Set(oldGroups)
		st.selectedMap.Set(curSel)
		uiCtx.Toast("已撤销白名单规则")
	})
}

func renderCleanView(st *cleanViewState) {
	uiCtx := myui.Current()

	myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		// Top Bar
		myui.Row().Style(stTopBar).Children(func() {
			myui.Text("磁盘垃圾清理").Style(stTitle)
			myui.Spacer()
			myui.Show(func() bool { return st.phase.Get() == cleanPhaseReview }, func() {
				myui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					myui.Row().Style(stSegContainer).Children(func() {
						myui.Button("推荐选择").Style(stSegItem).OnClick(func() { st.applyPreset("recommended") })
						myui.Button("全选").Style(stSegItem).OnClick(func() { st.applyPreset("all") })
						myui.Button("取消全选").Style(stSegItem).OnClick(func() { st.applyPreset("none") })
					})
					myui.Button("重新扫描").Style(stSubtleBtn).OnClick(func() { st.startScan(uiCtx) })
				})
			})
			myui.Show(func() bool { return st.phase.Get() == cleanPhaseResult }, func() {
				myui.Row().Style(s.Gap(8)).Children(func() {
					myui.Button("返回").Style(stSubtleBtn).OnClick(func() { st.phase.Set(cleanPhaseIdle) })
					myui.Button("重新扫描").Style(stDangerBtn).OnClick(func() { st.startScan(uiCtx) })
				})
			})
		})

		// Phase 1: Crafted Idle First-Impression Screen
		myui.Show(func() bool { return st.phase.Get() == cleanPhaseIdle }, func() {
			heroLogo, _ := myui.DecodeBitmap(brand.IconPNG)
			myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(18), s.Padding(32)).Children(func() {
				if heroLogo != nil {
					myui.Image(heroLogo).Style(s.Width(64), s.Height(64), s.Radius(999), s.NoShrink(true))
				}
				myui.Column().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					myui.Text("扫描可清理的缓存与垃圾").Style(s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					myui.Text("先分级预览、再逐项勾选，清理彻底且不误删核心数据").Style(
						s.FontSize(13), s.TextColor(s.Palette.TextMuted),
					)
				})

				// Three balanced capability & safety pillars
				myui.Row().Style(s.Width(620), s.Gap(12), s.Align(s.Stretch)).Children(func() {
					renderIdleFeatureCard("深度缓存与闲置构建", "系统、浏览器、开发缓存及超 14 天未改动项目产物")
					renderIdleFeatureCard("通讯软件分级清理", "微信 / 钉钉大体积媒体按需勾选，聊天数据库硬保护")
					renderIdleFeatureCard("运行中自动跳过", "删前实时检测活跃应用与构建进程，绝不误伤工作现场")
				})

				myui.Column().Style(s.Align(s.Center), s.Gap(10), s.Padding(4, 0, 0, 0)).Children(func() {
					myui.Button("开始扫描").Style(stDangerBtn, s.Padding(10, 32), s.FontSize(14)).OnClick(func() {
						st.startScan(uiCtx)
					})
					myui.Text(func() string {
						u := st.app.DiskUsage.Get()
						if u.TotalBytes == 0 {
							return ""
						}
						pct := float64(u.UsedBytes) * 100 / float64(u.TotalBytes)
						return fmt.Sprintf("%s · 当前可用 %s / 共 %s（已用 %.0f%%）",
							u.VolumeName, core.FormatUintBytes(u.AvailableBytes), core.FormatUintBytes(u.TotalBytes), pct)
					}).Style(stRowSub, s.FontFeatures("tnum"))
				})
			})
		})

		// Phase 2: Scanning
		myui.Show(func() bool { return st.phase.Get() == cleanPhaseScanning }, func() {
			myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(14), s.Padding(24)).Children(func() {
				myui.Spinner()
				myui.Text(func() string {
					return "已发现 " + core.FormatBytes(st.scanBytes.Get())
				}).Style(stHeroNumber)
				myui.Text(st.scanProgress).Style(stRowSub)
				myui.ProgressBar(st.scanPct).Style(s.Width(320))
				myui.Button("取消扫描").Style(stSubtleBtn).OnClick(func() {
					if st.cancelFn != nil {
						st.cancelFn()
					}
				})
			})
		})

		// Phase 3: Review
		myui.Show(func() bool { return st.phase.Get() == cleanPhaseReview }, func() {
			myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				myui.ScrollView().Style(stPageScroll).Children(func() {
					// Calm Overview Card: Total cleanable + tier breakdown legend + search + expand/collapse
					myui.Column().Style(stCard, s.Gap(10)).Children(func() {
						myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
							myui.Column().Style(s.Gap(5)).Children(func() {
								myui.Row().Style(s.Align(s.End), s.Gap(10)).Children(func() {
									myui.Text(func() string {
										_, totalB, _ := st.totalScanStats()
										return "可清理 " + core.FormatBytes(totalB)
									}).Style(stHeroNumber)
									myui.Text(func() string {
										n, _, cats := st.totalScanStats()
										return fmt.Sprintf("%d 项 · %d 类", n, cats)
									}).Style(stRowSub, s.Padding(0, 0, 4, 0))
								})
								myui.Row().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
									myui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
										statusDot(colorSafeFg)
										myui.Text(func() string {
											safeB, _, _ := st.tierTotals()
											return "安全 " + core.FormatBytes(safeB)
										}).Style(stRowSub, s.FontFeatures("tnum"))
									})
									myui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
										statusDot(colorReviewFg)
										myui.Text(func() string {
											_, revB, _ := st.tierTotals()
											return "需确认 " + core.FormatBytes(revB)
										}).Style(stRowSub, s.FontFeatures("tnum"))
									})
									myui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
										statusDot(colorManualFg)
										myui.Text(func() string {
											_, _, manB := st.tierTotals()
											return "透视 " + core.FormatBytes(manB)
										}).Style(stRowSub, s.FontFeatures("tnum"))
									})
								})
							})
							myui.Spacer()
							myui.SearchField(st.searchQuery).Placeholder("搜索路径或名称…").Style(s.Width(210))
							myui.Row().Style(stSegContainer).Children(func() {
								myui.Button("展开").Style(stSegItem).OnClick(func() { st.setAllExpanded(true) })
								myui.Button("收起").Style(stSegItem).OnClick(func() { st.setAllExpanded(false) })
							})
						})
					})

					myui.Dynamic(func() {
						groups := st.filteredGroups()
						if len(groups) == 0 {
							myui.Column().Style(stCard, s.Align(s.Center), s.Padding(28)).Children(func() {
								if strings.TrimSpace(st.searchQuery.Get()) != "" {
									myui.Text("未找到匹配的清理项").Style(stSectionTitle)
									myui.Text("试试其他关键词，或清空搜索框查看全部分类。").Style(stRowSub)
								} else {
									myui.Text("当前没有发现可清理的垃圾文件").Style(stSectionTitle)
									myui.Text("你的磁盘缓存已很干净，或剩余目录均在白名单与保护范围内。").Style(stRowSub)
								}
							})
							return
						}
						for _, g := range groups {
							renderCleanCategoryCard(st, uiCtx, g)
						}
					})
				})

				// Sticky Bottom Action Bar
				myui.Row().Style(stBottomBar).Children(func() {
					myui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
						myui.Text(func() string {
							cnt, selBytes, _, _ := st.selectionStats()
							u := st.app.DiskUsage.Get()
							afterAvail := u.AvailableBytes + uint64(max(selBytes, 0))
							return fmt.Sprintf("已选 %d 项 · %s · 清理后预计可用 %s",
								cnt, core.FormatBytes(selBytes), core.FormatUintBytes(afterAvail))
						}).Style(stRowTitle, s.FontWeight(s.Medium), s.FontFeatures("tnum"))
						myui.Show(func() bool {
							_, _, hasAdmin, _ := st.selectionStats()
							return hasAdmin
						}, func() {
							myui.Text("包含系统级目录，执行时将弹窗请求一次管理员授权").Style(s.FontSize(11.5), s.TextColor(colorReviewFg))
						})
					})

					myui.Button(func() string {
						_, selBytes, _, _ := st.selectionStats()
						return fmt.Sprintf("清理已选 (%s)", core.FormatBytes(selBytes))
					}).Style(stDangerBtn).Disabled(func() bool {
						cnt, _, _, _ := st.selectionStats()
						return cnt == 0
					}).OnClick(func() {
						cnt, selBytes, hasAdmin, reviewItems := st.selectionStats()
						var b strings.Builder
						fmt.Fprintf(&b, "即将永久删除已选的 %d 项（共 %s）。\n直接删除不经过废纸篓，无法恢复；正在运行的应用或构建工具缓存将自动跳过。", cnt, core.FormatBytes(selBytes))
						if hasAdmin {
							b.WriteString("\n\n包含系统级缓存，点击确认后会请求一次管理员授权。")
						}
						if len(reviewItems) > 0 {
							b.WriteString(fmt.Sprintf("\n\n包含 %d 项「需确认」项目：", len(reviewItems)))
							limit := min(len(reviewItems), 5)
							for i := 0; i < limit; i++ {
								fmt.Fprintf(&b, "\n• %s (%s)", reviewItems[i].Name, core.FormatBytes(reviewItems[i].Bytes))
							}
							if len(reviewItems) > limit {
								fmt.Fprintf(&b, "\n…等共 %d 项", len(reviewItems))
							}
						}
						st.confirmMsg.Set(b.String())
						st.confirmOpen.Set(true)
					})
				})
			})
		})

		// Phase 4: Cleaning Progress
		myui.Show(func() bool { return st.phase.Get() == cleanPhaseCleaning }, func() {
			myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(14), s.Padding(24)).Children(func() {
				myui.Spinner()
				myui.Text(func() string {
					return "已释放 " + core.FormatBytes(st.cleanFreed.Get())
				}).Style(stHeroNumber)
				myui.Text(st.cleanProgress).Style(stRowSub)
				myui.ProgressBar(st.cleanPct).Style(s.Width(320))
				myui.Button("取消清理").Style(stSubtleBtn).OnClick(func() {
					if st.cancelFn != nil {
						st.cancelFn()
					}
				})
			})
		})

		// Phase 5: Result Summary
		myui.Show(func() bool { return st.phase.Get() == cleanPhaseResult }, func() {
			myui.ScrollView().Style(stPageScroll).Children(func() {
				myui.Dynamic(func() {
					sum := st.summary.Get()
					if sum == nil {
						return
					}
					title := "清理完成，已释放 " + core.FormatBytes(sum.FreedBytes)
					if sum.Cancelled {
						title = "已取消，本次已释放 " + core.FormatBytes(sum.FreedBytes)
					}
					myui.Column().Style(stCard).Children(func() {
						myui.Text(title).Style(stHeroNumber)
						myui.Text(fmt.Sprintf("已清理 %d 项 · 已跳过 %d 项 · 失败 %d 项",
							len(sum.Cleaned), len(sum.Skipped), len(sum.Failed))).Style(stRowSub)
					})

					if len(sum.Failed) > 0 {
						renderCleanResultGroup("失败（可前往访达处理或重试）", sum.Failed, stPillDanger)
					}
					if len(sum.Skipped) > 0 {
						renderCleanResultGroup("已跳过", sum.Skipped, stPillReview)
					}
					if len(sum.Cleaned) > 0 {
						renderCleanResultGroup("已清理", sum.Cleaned, stPillSafe)
					}
				})
			})
		})

		// Destructive Confirmation AlertDialog (Default focus stays on Cancel)
		myui.AlertDialog(st.confirmOpen, "确认永久删除已选垃圾文件？", st.confirmMsg,
			myui.AlertButton{Label: "取消"},
			myui.AlertButton{
				Label:       "确认永久删除",
				Destructive: true,
				OnClick: func() {
					st.startClean(uiCtx)
				},
			},
		)
	})
}

func renderIdleFeatureCard(title, desc string) {
	myui.Column().Style(s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.Padding(12, 14),
		s.Radius(10),
		s.Gap(5),
		s.Background(colorCardBg),
		s.BorderWidth(1),
		s.BorderColor(colorBorderHair),
	)).Children(func() {
		myui.Text(title).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		myui.Text(desc).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
	})
}

func renderCleanCategoryCard(st *cleanViewState, uiCtx *myui.Context, g cleaner.CategoryGroup) {
	isOpen := func() bool {
		if strings.TrimSpace(st.searchQuery.Get()) != "" {
			return true
		}
		return st.expandedMap.Get()[g.Name]
	}
	myui.Column().Style(stCard).Children(func() {
		// Category header
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			if g.Safety != core.SafetyManual {
				checkToggleBox(func() checkVisualState {
					sel := st.selectedMap.Get()
					selCnt := 0
					for _, it := range g.Items {
						if sel[it.ID] {
							selCnt++
						}
					}
					switch {
					case selCnt == 0:
						return checkUnchecked
					case selCnt == len(g.Items):
						return checkChecked
					default:
						return checkPartial
					}
				}, func() { st.toggleCategory(g.Name) })
			}
			myui.Text(g.Name).Style(stSectionTitle).OnClick(func() {
				st.toggleExpanded(g.Name)
			})
			switch g.Safety {
			case core.SafetySafe:
				badgePill("安全", stPillSafe)
			case core.SafetyReview:
				badgePill("需确认", stPillReview)
			case core.SafetyManual:
				badgePill("仅提示", stPillManual)
			}
			myui.Spacer()
			myui.Text(func() string {
				if g.Safety == core.SafetyManual {
					return fmt.Sprintf("%d 项 · %s", len(g.Items), core.FormatBytes(g.TotalBytes))
				}
				sel := st.selectedMap.Get()
				selCnt := 0
				var selBytes int64
				for _, it := range g.Items {
					if sel[it.ID] {
						selCnt++
						selBytes += it.Bytes
					}
				}
				return fmt.Sprintf("选中 %d / %d 项 · %s", selCnt, len(g.Items), core.FormatBytes(selBytes))
			}).Style(stRowSub, s.FontFeatures("tnum"))
			myui.Box().Style(stIconActionBtn).OnClick(func() { st.toggleExpanded(g.Name) }).Children(func() {
				myui.Show(isOpen, func() {
					myui.Icon(svgChevronDown).Style(s.Width(14), s.Height(14))
				}, func() {
					myui.Icon(svgChevronRight).Style(s.Width(14), s.Height(14))
				})
			})
		})

		// Collapsible item rows
		myui.Show(isOpen, func() {
			myui.Divider()
			myui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, item := range g.Items {
					it := item
					row := myui.Row().Style(selectableRowStyle(func() bool {
						return it.Safety != core.SafetyManual && st.selectedMap.Get()[it.ID]
					})).Children(func() {
						if it.Safety != core.SafetyManual {
							checkToggleBox(func() checkVisualState {
								if st.selectedMap.Get()[it.ID] {
									return checkChecked
								}
								return checkUnchecked
							}, func() { st.toggleItem(it.ID) })
						} else {
							badgePill("提示", stPillManual)
						}

						infoCol := myui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							myui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
								myui.Text(it.Name).Style(stRowTitle)
								if it.NeedsAdmin {
									badgePill("需管理员", stPillNeutral)
								}
								if it.RunningApp != "" {
									badgePill(it.RunningApp+" 使用中·将跳过", stPillNeutral)
								}
							})
							sub := it.DisplayPath
							if it.ManualHint != "" {
								sub = it.DisplayPath + " — " + it.ManualHint
							} else if it.Safety == core.SafetyReview && it.Description != "" {
								sub = it.DisplayPath + " · " + it.Description
							}
							myui.Text(sub).Style(stMonoSub)
						})
						if it.Safety != core.SafetyManual {
							infoCol.OnClick(func() { st.toggleItem(it.ID) })
						}

						sizeLabel := core.FormatBytes(it.Bytes)
						if it.SnapshotTS != "" && it.Bytes == 0 {
							sizeLabel = "本地快照"
						} else if it.Partial {
							sizeLabel = "≥ " + sizeLabel
						}
						myui.Text(sizeLabel).Style(stSizeCol, s.Width(86))
						hasRealPath := it.SnapshotTS == "" && !strings.HasPrefix(it.Path, "system://") && !strings.HasPrefix(it.Path, "tmutil://")
						if hasRealPath {
							iconActionButton(svgReveal, func() {
								_ = macos.RevealInFinder(it.Path)
							})
						}
						if it.Safety != core.SafetyManual && hasRealPath {
							iconActionButton(svgWhitelist, func() {
								st.whitelistAndRemove(uiCtx, it.Path, filepath.Base(it.Path))
							})
						}
					})

					row.ContextMenu(func(m *myui.Menu) {
						m.Item("在访达中显示").OnClick(func() {
							_ = macos.RevealInFinder(it.Path)
						})
						m.Item("复制路径").OnClick(func() {
							copyTextToClipboard(it.Path)
							uiCtx.Toast("已复制路径")
						})
						if it.Safety != core.SafetyManual {
							m.Separator()
							m.Item("永不清理此项").OnClick(func() {
								st.whitelistAndRemove(uiCtx, it.Path, filepath.Base(it.Path))
							})
							m.Item("永不清理所有“" + filepath.Base(it.Path) + "”目录").OnClick(func() {
								base := filepath.Base(it.Path)
								st.whitelistAndRemove(uiCtx, base, base)
							})
						}
					})
				}
			})
		})
	})
}

func renderCleanResultGroup(title string, items []core.ItemResult, badgeSt s.Attr) {
	open := myui.NewSignal(true)
	myui.Column().Style(stCard).Children(func() {
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			myui.Text(title).Style(stSectionTitle)
			badgePill(fmt.Sprintf("%d 项", len(items)), badgeSt)
			myui.Spacer()
			myui.Button(func() string {
				if open.Get() {
					return "收起"
				}
				return "展开"
			}).OnClick(func() { open.Set(!open.Peek()) })
		})
		myui.Show(open, func() {
			myui.Divider()
			myui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for _, r := range items {
					res := r
					myui.Row().Style(stListRow).Children(func() {
						myui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							myui.Text(res.Name).Style(stRowTitle)
							detail := res.Path
							if res.Reason != "" {
								detail = string(res.Reason) + " · " + res.Path
							}
							myui.Text(detail).Style(stMonoSub)
						})
						myui.Text(core.FormatBytes(res.Bytes)).Style(stSizeCol, s.Width(84))
						if res.Status != core.StatusCleaned {
							myui.Button("在访达中显示").OnClick(func() {
								_ = macos.RevealInFinder(res.Path)
							})
						}
					})
				}
			})
		})
	})
}
