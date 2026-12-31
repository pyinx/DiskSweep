package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"macos-diskclean/internal/analyzer"
	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
)

type analyzeViewState struct {
	app            *AppModel
	scopeIdx       *myui.Signal[int] // 0=Home, 1=Disk(/), 2=Custom
	currentDir     *myui.Signal[string]
	snapshot       *myui.Signal[*analyzer.DirSnapshot]
	loading        *myui.Signal[bool]
	errText        *myui.Signal[string]
	multiSelect    *myui.Signal[bool]
	selectedPaths  *myui.Signal[map[string]bool]
	showSmall      *myui.Signal[bool]
	permDelOpen    *myui.Signal[bool]
	permDelTarget  *myui.Signal[analyzer.DirEntry]
	cancelFn       context.CancelFunc
	started        bool
}

func newAnalyzeViewState(app *AppModel) *analyzeViewState {
	return &analyzeViewState{
		app:           app,
		scopeIdx:      myui.NewSignal(0),
		currentDir:    myui.NewSignal(app.HomeDir),
		snapshot:      myui.NewSignal[*analyzer.DirSnapshot](nil),
		loading:       myui.NewSignal(false),
		errText:       myui.NewSignal(""),
		multiSelect:   myui.NewSignal(false),
		selectedPaths: myui.NewSignalFunc(map[string]bool{}, nil),
		showSmall:     myui.NewSignal(false),
		permDelOpen:   myui.NewSignal(false),
		permDelTarget: myui.NewSignalFunc(analyzer.DirEntry{}, nil),
	}
}

func (st *analyzeViewState) openDir(uiCtx *myui.Context, dirPath string, forceRefresh bool) {
	if st.cancelFn != nil {
		st.cancelFn()
	}
	scanCtx, cancel := context.WithCancel(context.Background())
	st.cancelFn = cancel

	clean := filepath.Clean(dirPath)
	st.currentDir.Set(clean)
	st.multiSelect.Set(false)
	st.selectedPaths.Set(map[string]bool{})
	st.showSmall.Set(false)
	st.loading.Set(true)
	st.errText.Set("")

	go func() {
		snap, err := st.app.Analyzer.ScanDir(scanCtx, clean, forceRefresh, func(partial *analyzer.DirSnapshot) {
			uiCtx.Post(func() {
				st.snapshot.Set(partial)
			})
		})
		uiCtx.Post(func() {
			st.loading.Set(false)
			if err != nil {
				if scanCtx.Err() == nil {
					st.errText.Set("无法读取目录：" + err.Error())
				}
				return
			}
			st.snapshot.Set(snap)
		})
	}()
}

func (st *analyzeViewState) breadcrumbs(dir string) ([]string, []string) {
	clean := filepath.Clean(dir)
	if clean == "/" {
		return []string{"整个磁盘"}, []string{"/"}
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	labels := []string{"整个磁盘"}
	paths := []string{"/"}
	cur := "/"
	for _, p := range parts {
		if p == "" {
			continue
		}
		cur = filepath.Join(cur, p)
		labels = append(labels, p)
		paths = append(paths, cur)
	}
	return labels, paths
}

func (st *analyzeViewState) trashSingle(uiCtx *myui.Context, entry analyzer.DirEntry) {
	res, err := st.app.Analyzer.TrashItem(entry.Path)
	if err != nil {
		if res.Reason != "" {
			uiCtx.Toast(string(res.Reason))
		} else {
			uiCtx.Toast("无法移到废纸篓：" + err.Error())
		}
		return
	}
	st.app.RefreshDiskAndFDA()
	uiCtx.Toast(fmt.Sprintf("已将“%s”（%s）移到废纸篓", entry.Name, core.FormatBytes(res.Bytes)))
	st.openDir(uiCtx, st.currentDir.Peek(), true)
}

func (st *analyzeViewState) trashSelectedBatch(uiCtx *myui.Context) {
	sel := st.selectedPaths.Peek()
	if len(sel) == 0 {
		return
	}
	var movedCount int
	var movedBytes int64
	var failCount int
	for p, ok := range sel {
		if !ok {
			continue
		}
		res, err := st.app.Analyzer.TrashItem(p)
		if err != nil {
			failCount++
		} else {
			movedCount++
			movedBytes += res.Bytes
		}
	}
	st.multiSelect.Set(false)
	st.selectedPaths.Set(map[string]bool{})
	st.app.RefreshDiskAndFDA()
	if failCount > 0 {
		uiCtx.Toast(fmt.Sprintf("已移入废纸篓 %d 项（%s），%d 项受保护或失败", movedCount, core.FormatBytes(movedBytes), failCount))
	} else {
		uiCtx.Toast(fmt.Sprintf("已将 %d 项（%s）移到废纸篓", movedCount, core.FormatBytes(movedBytes)))
	}
	st.openDir(uiCtx, st.currentDir.Peek(), true)
}

func renderAnalyzeView(st *analyzeViewState) {
	uiCtx := myui.Current()
	if !st.started {
		st.started = true
		// Defer initial signal writes out of component render body via uiCtx.Post.
		uiCtx.Post(func() {
			st.openDir(uiCtx, st.app.HomeDir, false)
		})
	}

	myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		// Top Bar
		myui.Row().Style(stTopBar).Children(func() {
			myui.Text("磁盘空间分析").Style(stTitle)
			myui.Segmented(st.scopeIdx, "用户主目录", "整个磁盘", "自定义目录").OnChange(func() {
				switch st.scopeIdx.Peek() {
				case 0:
					st.openDir(uiCtx, st.app.HomeDir, false)
				case 1:
					st.openDir(uiCtx, "/", false)
				case 2:
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
						Title:     "选择要分析的目录",
						Directory: true,
					})
					if err == nil && len(paths) > 0 {
						st.openDir(uiCtx, paths[0], true)
					}
				}
			})
			myui.Spacer()
			myui.Button("刷新").Style(stSubtleBtn).OnClick(func() {
				st.openDir(uiCtx, st.currentDir.Peek(), true)
			})
			myui.Button(func() string {
				if st.multiSelect.Get() {
					return "完成"
				}
				return "多选"
			}).Style(stSubtleBtn).OnClick(func() {
				next := !st.multiSelect.Peek()
				st.multiSelect.Set(next)
				if !next {
					st.selectedPaths.Set(map[string]bool{})
				}
			})
		})

		// Breadcrumb + Overview bar
		myui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(10, 22),
			s.Gap(6),
			s.Background(colorCardBg),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(colorBorderHair),
		)).Children(func() {
			myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				myui.Button("← 上级").Style(stSubtleBtn).Disabled(func() bool {
					return filepath.Clean(st.currentDir.Get()) == "/"
				}).OnClick(func() {
					cur := filepath.Clean(st.currentDir.Peek())
					parent := filepath.Dir(cur)
					if parent != cur {
						st.openDir(uiCtx, parent, false)
					}
				})
				myui.Dynamic(func() {
					labels, paths := st.breadcrumbs(st.currentDir.Get())
					myui.Breadcrumbs(labels, func(i int) {
						if i >= 0 && i < len(paths) {
							st.openDir(uiCtx, paths[i], false)
						}
					})
				})
			})
			myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				myui.Text(func() string {
					snap := st.snapshot.Get()
					if snap == nil {
						return "正在统计目录占用…"
					}
					msg := "当前目录合计 " + core.FormatBytes(snap.TotalBytes)
					if snap.PendingCount > 0 {
						msg += fmt.Sprintf(" · +%d 项计算中", snap.PendingCount)
					}
					return msg
				}).Style(stRowSub, s.FontFeatures("tnum"))
				myui.Spacer()
				myui.Text("APFS 克隆共享数据块可能使文件合计略高于磁盘已用；系统区域已跳过").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})

			// Current directory Chinese note banner
			myui.Dynamic(func() {
				snap := st.snapshot.Get()
				if snap == nil || snap.Note == "" {
					return
				}
				bg := colorNeutralPillBg
				fg := s.Palette.TextMuted
				if snap.Risk == "high" {
					bg = colorReviewBg
					fg = colorReviewFg
				}
				myui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(7, 11), s.Radius(7), s.Background(bg))).Children(func() {
					myui.Text("目录说明：" + snap.Note).Style(s.FontSize(12), s.TextColor(fg))
				})
			})
		})

		// Error bar if unreadable
		myui.Show(func() bool { return st.errText.Get() != "" }, func() {
			myui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(8, 22), s.Background(colorDangerBg))).Children(func() {
				myui.Text(st.errText).Style(s.FontSize(12), s.TextColor(colorDangerFg))
				myui.Button("返回用户主目录").OnClick(func() {
					st.scopeIdx.Set(0)
					st.openDir(uiCtx, st.app.HomeDir, false)
				})
			})
		})

		// Main directory entries scroll list
		myui.ScrollView().Style(stPageScroll).Children(func() {
			myui.Dynamic(func() {
				snap := st.snapshot.Get()
				if snap == nil {
					if st.loading.Get() {
						myui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(20)).Children(func() {
							myui.Spinner()
							myui.Text("正在扫描目录…").Style(stRowSub)
						})
					}
					return
				}
				if len(snap.Entries) == 0 {
					myui.Column().Style(stCard, s.Align(s.Center), s.Padding(24)).Children(func() {
						myui.Text("文件夹为空").Style(stRowSub)
					})
					return
				}

				const visibleCutoff = 35
				showAll := st.showSmall.Get()
				limit := len(snap.Entries)
				if !showAll && limit > visibleCutoff {
					limit = visibleCutoff
				}

				maxBytes := int64(1)
				for _, e := range snap.Entries {
					if e.Bytes > maxBytes {
						maxBytes = e.Bytes
					}
				}

				myui.Column().Style(stCard, s.Gap(2)).Children(func() {
					for i := 0; i < limit; i++ {
						renderAnalyzeEntryRow(st, uiCtx, snap.Entries[i], maxBytes)
					}
					if !showAll && len(snap.Entries) > visibleCutoff {
						rest := snap.Entries[visibleCutoff:]
						var restBytes int64
						for _, r := range rest {
							restBytes += r.Bytes
						}
						myui.Divider()
						myui.Row().Style(stListRow).Children(func() {
							myui.Text(fmt.Sprintf("其余 %d 项（共 %s）", len(rest), core.FormatBytes(restBytes))).Style(stRowSub)
							myui.Spacer()
							myui.Button("展开全部").OnClick(func() { st.showSmall.Set(true) })
						})
					}
				})
			})
		})

		// Multi-select Sticky Bottom Bar
		myui.Show(st.multiSelect, func() {
			myui.Row().Style(stBottomBar).Children(func() {
				myui.Text(func() string {
					sel := st.selectedPaths.Get()
					cnt := 0
					for _, ok := range sel {
						if ok {
							cnt++
						}
					}
					return fmt.Sprintf("已选择 %d 项（移入废纸篓可随时恢复）", cnt)
				}).Style(stRowTitle)
				myui.Spacer()
				myui.PrimaryButton("移到废纸篓").Disabled(func() bool {
					for _, ok := range st.selectedPaths.Get() {
						if ok {
							return false
						}
					}
					return true
				}).OnClick(func() {
					st.trashSelectedBatch(uiCtx)
				})
			})
		})

		// Permanent Delete Confirmation (Only triggered inside ~/.Trash)
		myui.AlertDialog(st.permDelOpen, "永久删除废纸篓中的项目？", func() string {
			t := st.permDelTarget.Get()
			return fmt.Sprintf("“%s”（%s）已经在废纸篓里，永久删除后无法恢复。", t.Name, core.FormatBytes(t.Bytes))
		},
			myui.AlertButton{Label: "取消"},
			myui.AlertButton{
				Label:       "确认永久删除",
				Destructive: true,
				OnClick: func() {
					t := st.permDelTarget.Peek()
					res, err := st.app.Analyzer.DeletePermanently(t.Path)
					if err != nil {
						uiCtx.Toast("永久删除失败：" + err.Error())
						return
					}
					st.app.RefreshDiskAndFDA()
					uiCtx.Toast(fmt.Sprintf("已永久删除“%s”（释放 %s）", t.Name, core.FormatBytes(res.Bytes)))
					st.openDir(uiCtx, st.currentDir.Peek(), true)
				},
			},
		)
	})
}

func renderAnalyzeEntryRow(st *analyzeViewState, uiCtx *myui.Context, entry analyzer.DirEntry, maxBytes int64) {
	ent := entry
	row := myui.Row().Style(selectableRowStyle(func() bool {
		return st.multiSelect.Get() && st.selectedPaths.Get()[ent.Path]
	})).Children(func() {
		if st.multiSelect.Get() && !ent.ProtectedTopDir && ent.State != analyzer.StateSystemProtected {
			checkToggleBox(func() checkVisualState {
				if st.selectedPaths.Get()[ent.Path] {
					return checkChecked
				}
				return checkUnchecked
			}, func() {
				cur := st.selectedPaths.Peek()
				next := make(map[string]bool, len(cur)+1)
				for k, v := range cur {
					next[k] = v
				}
				next[ent.Path] = !next[ent.Path]
				st.selectedPaths.Set(next)
			})
		}

		// Crisp vector icon by entry kind (replaces raw emoji)
		iconSVG, iconColor := analyzeEntryIcon(ent)
		myui.Icon(iconSVG).Style(s.Width(17), s.Height(17), s.NoShrink(true), s.TextColor(iconColor))

		// Name + Chinese Note / Unused tag
		myui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			myui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				myui.Text(ent.Name).Style(stRowTitle, s.FontWeight(s.Medium))
				if ent.UnusedOverYear {
					badgePill("一年未用", stPillReview)
				}
				if ent.ProtectedTopDir {
					badgePill("受保护", stPillManual)
				}
			})
			if ent.Note != "" {
				col := s.Palette.TextMuted
				if ent.Risk == "high" {
					col = colorReviewFg
				}
				myui.Text(ent.Note).Style(s.FontSize(11.5), s.TextColor(col))
			} else {
				sub := string(ent.Kind)
				if !ent.ModTime.IsZero() {
					sub += " · " + ent.ModTime.Format("2006-01-02")
				}
				myui.Text(sub).Style(stRowSub)
			}
		}).OnClick(func() {
			if st.multiSelect.Peek() && !ent.ProtectedTopDir && ent.State != analyzer.StateSystemProtected {
				cur := st.selectedPaths.Peek()
				next := make(map[string]bool, len(cur)+1)
				for k, v := range cur {
					next[k] = v
				}
				next[ent.Path] = !next[ent.Path]
				st.selectedPaths.Set(next)
				return
			}
			if ent.IsDir && ent.State != analyzer.StateSystemProtected {
				st.openDir(uiCtx, ent.Path, false)
			}
		})

		// Slim refined proportion bar (4px height, calm slate blue)
		ratio := float64(ent.Bytes) / float64(maxBytes)
		if ratio > 1 {
			ratio = 1
		}
		if ratio < 0 {
			ratio = 0
		}
		myui.Box().Style(s.Of(
			s.Width(72), s.Height(4), s.Radius(999), s.NoShrink(true),
			s.Background(colorDiskTrack),
		)).Children(func() {
			myui.Box().Style(s.Of(
				s.Width(s.Percent(float32(ratio * 100))), s.Height(4), s.Radius(999),
				s.Background(colorBrandBlue),
			))
		})

		// Size or special status text
		sizeText := core.FormatBytes(ent.Bytes)
		sizeColor := s.Palette.Text
		switch ent.State {
		case analyzer.StateCalculating:
			sizeText = "计算中…"
			sizeColor = s.Palette.TextMuted
		case analyzer.StatePartial:
			sizeText = "≥ " + core.FormatBytes(ent.Bytes)
			sizeColor = colorReviewFg
		case analyzer.StateNeedsFDA:
			sizeText = "需磁盘权限"
			sizeColor = colorReviewFg
		case analyzer.StateSystemProtected:
			sizeText = "受系统保护"
			sizeColor = s.Palette.TextMuted
		}
		myui.Text(sizeText).Style(stSizeCol, s.Width(96), s.TextColor(sizeColor))
	})

	row.ContextMenu(func(m *myui.Menu) {
		if ent.IsDir && ent.State != analyzer.StateSystemProtected {
			m.Item("进入目录").OnClick(func() {
				st.openDir(uiCtx, ent.Path, false)
			})
		}
		m.Item("在访达中显示").OnClick(func() {
			_ = macos.RevealInFinder(ent.Path)
		})
		if ent.IsDir {
			m.Item("在访达中打开").OnClick(func() {
				_ = macos.OpenInFinder(ent.Path)
			})
		}
		m.Item("复制路径").OnClick(func() {
			copyTextToClipboard(ent.Path)
			uiCtx.Toast("已复制路径")
		})
		m.Separator()
		if ent.InTrash {
			m.Item("永久删除…").OnClick(func() {
				st.permDelTarget.Set(ent)
				st.permDelOpen.Set(true)
			})
		} else {
			label := "移到废纸篓"
			if ent.ProtectedTopDir {
				label = "受保护顶层目录不可删除"
			}
			m.Item(label).Disabled(ent.ProtectedTopDir || ent.State == analyzer.StateSystemProtected).OnClick(func() {
				st.trashSingle(uiCtx, ent)
			})
		}
	})
}

func analyzeEntryIcon(ent analyzer.DirEntry) (*myui.SVG, s.Color) {
	if ent.IsDir {
		switch ent.Kind {
		case analyzer.KindApp:
			return svgAppPkg, s.Palette.Accent
		case analyzer.KindHiddenFolder:
			return svgHiddenFolder, s.Palette.TextMuted
		default:
			return svgFolder, s.LightDark(s.Hex("#3B82F6"), s.Hex("#60A5FA"))
		}
	}
	switch ent.Kind {
	case analyzer.KindArchive, analyzer.KindDiskImage:
		return svgArchive, colorReviewFg
	case analyzer.KindVideo, analyzer.KindAudio, analyzer.KindImage:
		return svgMedia, s.LightDark(s.Hex("#8B5CF6"), s.Hex("#A78BFA"))
	case analyzer.KindApp:
		return svgAppPkg, s.Palette.Accent
	default:
		return svgFile, s.Palette.TextMuted
	}
}
