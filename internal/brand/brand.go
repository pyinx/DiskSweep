package brand

import _ "embed"

const (
	AppNameCN  = "清盘"
	AppNameEN  = "DiskSweep"
	AppTitle   = "清盘 · DiskSweep"
	AppVersion = "1.0.0"
	BundleID   = "com.yunsiweilai.disksweep"
)

//go:embed icon.png
var IconPNG []byte
