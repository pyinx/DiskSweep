---
id: rules-and-folder-notes
title: 清理规则借鉴开源 Mole 数据驱动实现，目录中文说明自建高信噪比精简库
category: decision
status: active
created: 2026-12-29T18:46
updated: 2026-12-29T21:10
---

<!-- compiled_truth -->

不把本地 `mole` CLI 当黑盒外壳直接执行（避免受限于其顺序直删、无法逐项勾选与不走废纸篓的约束）。
清理路径清单、安全分层与孤儿判定口径参考本地开源 Mole CLI v1.9.7 及 Mole.app v1.26.2 策略，沉淀为 `go:embed` 内嵌的 `clean_rules.json` 实现数据驱动。
P0 深度清理扩展覆盖三类高收益场景：① 闲置项目构建产物（扫描常见代码根目录，要求存在项目 manifest 且项目根超 14 天未修改，`review` 级）；② 微信 4.x/3.x 与钉钉大体积图片/视频/资源缓存（`review` 级，绝不触碰聊天数据库；微信接收文档 `msg/file` 归为 `manual` 仅提示）；③ Time Machine 本地快照（`tmutil` 解析与受控删除，`review` 级）及系统数据透视（iOS 备份、iCloud 副本、航拍壁纸、Purgeable 空间，均归为 `manual` 仅提示）。
空间分析的常见目录中文用途与删除风险说明（`folder_notes.json`）采用自建高信噪比精简库（约 80–120 条高频 macOS 系统、开发工具、AI 模型与常用国产/桌面应用目录），避免直接拷贝闭源 App 资源，后续按需扩展。
用户自定义白名单独立保存在 `~/.config/macos-diskclean/whitelist.json`（首次启动若存在 `~/.config/mole/whitelist` 可兼容导入为初始条目）。

## Timeline

- time: 2026-12-29T18:46
  kind: decision
  summary: 确定数据驱动规则库及自建精简中文目录说明库策略
  source: 技术方案对齐对话
- time: 2026-12-29T21:10
  kind: decision
  summary: 扩展 P0 三件套：闲置项目构建产物（>14天+manifest佐证）、微信/钉钉媒体缓存分级、Time Machine 本地快照与系统数据透视
  source: Mole 能力对比后用户确认先落地 P0 三件套
