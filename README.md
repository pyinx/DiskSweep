# 清盘 · DiskSweep

[![macOS 构建](https://github.com/pyinx/DiskSweep/actions/workflows/macos.yml/badge.svg)](https://github.com/pyinx/DiskSweep/actions/workflows/macos.yml)

DiskSweep 是用 Go 和 MyGo 编写的 macOS 桌面工具。扫描后可以按路径查找占用空间的项目，在访达里检查内容，再决定保留哪些文件。支持浅色、深色和跟随系统。

## 下载安装

登录 GitHub，打开 [macOS 构建记录](https://github.com/pyinx/DiskSweep/actions/workflows/macos.yml?query=branch%3Amain)，选择最近一次成功的 `main` 构建，在 **Artifacts** 下载对应的压缩包。

| 关于本机 | 下载项 |
| --- | --- |
| Apple M 系列芯片 | `DiskSweep-arm64` |
| Intel 处理器 | `DiskSweep-x86_64` |

解压后可在该目录运行 `shasum -a 256 -c *.dmg.sha256` 校验文件。打开 DMG，将 DiskSweep 拖入「应用程序」。构建仅使用 ad hoc 签名，未经 Apple Developer ID 签名或公证。macOS 可能拦截下载的应用，请核实来源，也可从源码构建。

## 使用前请确认

- **垃圾清理会永久删除已确认的项目**。先点「开始扫描」查看明细。闲置项目、聊天媒体和 Time Machine 本地快照默认不勾选。项目闲置时间是估算值，请先核对构建目录中有无手工文件。聊天媒体可能无法重新下载，删除本地快照会失去对应恢复点。
- 空间分析支持逐层进入目录，通常移入废纸篓。在废纸篓中永久删除无法撤销。`≥` 表示只统计到部分内容，实际释放空间还受 APFS 共享数据块影响。
- 卸载时核对应用本体和关联文件，移到废纸篓后可尝试恢复。部分系统操作会申请管理员授权。未开启完全磁盘访问时，受保护目录的统计可能不完整。
- 白名单只作用于垃圾清理。配置位于 `~/.config/macos-diskclean/`。首次创建白名单时会尝试从 `~/.config/mole/whitelist` 导入有效规则，此后独立维护。

## 本地开发与打包

在 macOS 上安装 Xcode Command Line Tools 和 [go.mod](go.mod) 指定版本的 Go，进入项目目录执行以下命令。

```sh
go mod download
go mod verify
go vet ./...
go test -race -count=1 ./...
go run ./cmd/diskclean
```

退出应用后可在同一台 Mac 上构建两份镜像。

```sh
bash scripts/package-macos.sh arm64
bash scripts/package-macos.sh x86_64
```

产物和 SHA-256 校验文件位于 `dist/`。版本来自 `mygo.json`。[GitHub Actions](.github/workflows/macos.yml) 在推送、拉取请求和手动触发时运行测试，交叉编译并核对 Mach-O 架构、应用签名和镜像完整性。测试在宿主架构上运行。构建产物按运行记录保存，受 GitHub 保留期限限制。

## 与 Mole 的关系

感谢 [tw93/Mole CLI V1.9.7](https://github.com/tw93/Mole/tree/V1.9.7)。DiskSweep 由独立项目维护，运行不需要安装 Mole。以下部分参考或改编了上游规则，保留 [原始 MIT 版权及许可声明](LICENSES/Mole.txt)，同时随应用分发。

| 位置 | 借鉴和实现范围 |
| --- | --- |
| [清理规则](internal/rules/clean_rules.json) | 部分系统、浏览器、开发工具的缓存路径和匹配模式来自 CLI 清单，按应用、进程和风险分组 |
| [保护规则](internal/safety/guard.go) 与 [扫描引擎](internal/cleaner/cleaner.go) | 参考关键应用保护名单、残留目录及孤儿识别策略，用 Go 执行扫描、预览和复查 |
| [白名单](internal/safety/whitelist.go) 与 [卸载器](internal/uninstaller/uninstaller.go) | 兼容已有白名单，参考应用关联目录的覆盖范围 |

产品设计还参考了 Mole.app 1.26.2 的风险分级、目录说明和移入废纸篓的交互。桌面版与开源 CLI 的许可范围分开，仓库不分发 Mole.app 或其资源包。界面由 MyGo 绘制，系统调用见 [macOS 适配层](internal/macos)。

## 许可

DiskSweep 采用 [MIT](LICENSE)。各依赖保留自己的许可，打包时一并放入 `DiskSweep.app/Contents/Resources/Licenses/`。
