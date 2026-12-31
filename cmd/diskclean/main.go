package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"

	"macos-diskclean/internal/brand"
	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	appui "macos-diskclean/internal/ui"
)

func main() {
	privManifest := flag.String("priv-exec", "", "internal: execute privileged cleanup/uninstall manifest")
	flag.Parse()

	// 受控提权一次性子命令模式（root 执行完即退出，不常驻）
	if *privManifest != "" {
		if err := macos.ExecuteManifest(*privManifest); err != nil {
			fmt.Fprintf(os.Stderr, "priv-exec failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// Apply saved appearance before App.Run so the first rendered frame matches without flash.
	savedPrefs := core.LoadPreferences(core.DefaultPreferencesPath(""))
	appui.ApplySystemTheme(savedPrefs.Theme)

	mygo.App.WhenReady(func() {
		_ = mygo.App.Dock.SetIcon(brand.IconPNG)
		model, err := appui.NewAppModel()
		if err != nil {
			log.Fatalf("初始化应用失败: %v", err)
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     brand.AppTitle,
			Width:     1040,
			Height:    680,
			MinWidth:  880,
			MinHeight: 560,
			Content:   myui.View(model.RootView()),
		})
		_ = win.SetIcon(brand.IconPNG)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
