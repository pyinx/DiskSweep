<p align="center"><img src="internal/brand/icon.png" width="84" alt="DiskSweep"></p>
<h1 align="center">清盘 · DiskSweep</h1>
<p align="center"><strong>看清 Mac 的空间花在哪，再决定删什么。</strong></p>
<p align="center">
  <a href="https://github.com/pyinx/DiskSweep/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/pyinx/DiskSweep?color=2763b5"></a>
  <a href="https://github.com/pyinx/DiskSweep/actions/workflows/macos.yml"><img alt="macOS CI" src="https://github.com/pyinx/DiskSweep/actions/workflows/macos.yml/badge.svg?branch=main"></a>
  <a href="LICENSE"><img alt="MIT" src="https://img.shields.io/badge/license-MIT-31766e"></a>
</p>

**简体中文** · [English](README.en.md)　·　**[下载 macOS 版](https://github.com/pyinx/DiskSweep/releases/latest)**　·　[Issues](https://github.com/pyinx/DiskSweep/issues)

基于 Go 和 MyGo 的原生 macOS 工具，支持 Apple Silicon 和 Intel。界面为简体中文。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/storage-dark.png">
  <img src="docs/screenshots/storage-light.png" alt="空间分析按大小排列目录，标出受保护位置并解释目录用途" width="100%">
</picture>

| 按风险勾选缓存 | 核对应用与残留 | 设置白名单与外观 |
| --- | --- | --- |
| [![按风险勾选缓存](docs/screenshots/cleanup-dark.png)](docs/screenshots/cleanup-dark.png) | [![核对应用与残留](docs/screenshots/apps-light.png)](docs/screenshots/apps-light.png) | [![设置白名单与外观](docs/screenshots/settings-dark.png)](docs/screenshots/settings-dark.png) |

*点击缩略图查看大图。截图由应用界面渲染，文件、容量和权限状态均为演示数据。*

## 从哪里开始

- **磁盘快满了**　打开「磁盘空间分析」，从最大的目录往下找。目录说明会告诉你 `Library`、`.npm` 等位置存了什么。看到 `≥` 时，数字只代表已统计的部分。
- **准备清缓存**　点「开始扫描」，按路径搜索或展开分类。在访达里检查文件，用盾牌按钮排除需要保留的路径。闲置项目的构建目录、微信和钉钉媒体、Time Machine 本地快照默认不勾选。
- **准备卸载应用**　先看应用本体和关联文件各占多少空间。打算以后重装时，可以取消勾选要保留的配置。

> [!WARNING]
> **垃圾清理会永久删除确认的项目。** 空间分析和应用卸载默认移入废纸篓。自定义白名单只作用于垃圾清理。

## 下载安装

打开 [最新正式版](https://github.com/pyinx/DiskSweep/releases/latest)，无需登录。在苹果菜单 →「关于本机」查看芯片或处理器，从 **Assets** 下载对应的 `.dmg` 和同名的 `.dmg.sha256` 文件。

| 关于本机 | 文件名结尾 |
| --- | --- |
| Apple M 系列芯片 | `-arm64.dmg` |
| Intel 处理器 | `-x86_64.dmg` |

把同一版本、同一架构的两个文件放在一个空文件夹中，在这个文件夹打开终端，执行以下命令。

```sh
shasum -a 256 -c DiskSweep-*.dmg.sha256
hdiutil verify DiskSweep-*.dmg
```

确认第一条显示 `OK`、第二条校验成功后，打开 DMG，把 DiskSweep 拖入「应用程序」，再从那里启动。应用使用 **ad hoc 临时签名**，未经 Apple Developer ID 签名或公证。校验和可用于检查下载是否完整，临时签名不能证明开发者身份。

## 首次打开遇到安全提示

**“DiskSweep 已损坏，无法打开”**

1. 先停止打开。确认安装包来自本仓库的 [Releases](https://github.com/pyinx/DiskSweep/releases)，按上面的步骤校验。如果校验失败，请丢弃这次下载，重新下载同版本的镜像和校验文件。
2. 退出旧版，从验证通过的镜像重新拷贝应用。检查安装后的签名，成功时会显示 `valid on disk` 和 `satisfies its Designated Requirement`。

   ```sh
   codesign --verify --deep --strict --verbose=2 /Applications/DiskSweep.app
   ```

3. 如果签名校验失败或仍提示损坏，请停止使用这份应用。可以按下文从源码构建，或在 [Issues](https://github.com/pyinx/DiskSweep/issues) 提供 macOS 版本、芯片型号、下载文件名和校验结果。请隐藏个人路径。

**“无法验证开发者”或“Apple 无法检查是否包含恶意软件”**

仅在确认来源可信、上述校验通过并了解风险后，尝试打开一次，前往「系统设置 → 隐私与安全性」，找到 DiskSweep 对应的「仍要打开」，按系统提示确认。如果没有该选项，可从源码构建。

如果系统明确提示“将损坏你的电脑”或检测到恶意软件，请勿继续打开。无需关闭 Gatekeeper 或批量移除下载隔离属性。详见 [Apple 官方说明](https://support.apple.com/zh-cn/102445)。

## 使用前请确认

- 项目闲置时间是估算值，请先核对构建目录中有无手工文件。聊天媒体可能无法重新下载，删除本地快照会失去对应恢复点。
- 清空废纸篓后无法撤销。实际释放空间还受 APFS 共享数据块影响。
- 部分系统操作会申请管理员授权。未开启完全磁盘访问时，受保护目录的统计可能不完整。
- 配置位于 `~/.config/macos-diskclean/`。首次创建白名单时会尝试从 `~/.config/mole/whitelist` 导入有效规则，此后独立维护。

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

## 发布新版本

维护者将 `mygo.json` 中的 `version` 与 `internal/brand/brand.go` 的 `AppVersion` 同步为 `X.Y.Z`，提交并推送到 `main`，再从该提交执行以下命令。

```sh
tag="v$(plutil -extract version raw mygo.json)"
git tag "$tag" && git push origin "$tag"
```

只有推送与上述版本一致的 `vX.Y.Z` 标签才会发布。测试和双架构打包通过后，发布任务再次核对两份镜像的 SHA-256，创建 GitHub Release 并附上两个 DMG 和两个校验文件。已有版本不会被覆盖。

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
