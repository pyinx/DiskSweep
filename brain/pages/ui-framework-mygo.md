---
id: ui-framework-mygo
title: 采用 MyGo 1.0 纯 Go Native UI（远程 v1.0.0-beta.10），零 WebView 与 cgo
category: decision
status: active
created: 2026-12-29T18:46
updated: 2026-12-29T18:46
---

<!-- compiled_truth -->

桌面 UI 选用 `github.com/egoist/mygo@v1.0.0-beta.10` 的纯 Go Native UI（`mygo/ui` + `mygo/style` + `mygo/plugins/sfsymbols`），由 MyGo 在 macOS Metal GPU 上直接绘制，不引入 WebView/Node/TypeScript 前端构建链，也不混用 Fyne/Gio 等其他互斥的 Go GUI 框架。
需要 macOS 原生能力（`NSFileManager` 废纸篓、`NSURL` 储存容量口径、`NSWorkspace` 运行中进程检测）时，复用 MyGo 已引入的 `ebitengine/purego` 轻量桥接与 macOS 标准命令，保持纯 Go 无 cgo、无实验性 Swift Native Module。
本机已验证环境为 Go 1.27.3 (`darwin/arm64`)，直接依赖远程 `v1.0.0-beta.10`。

## Timeline

- time: 2026-12-29T18:46
  kind: decision
  summary: 确认使用 MyGo 纯 Go Native UI 并直接拉取远程 v1.0.0-beta.10，不引入 WebView 或第三方 Go GUI 框架
  source: 技术方案对齐对话
