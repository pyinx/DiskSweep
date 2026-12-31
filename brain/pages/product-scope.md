---
id: product-scope
title: 开源 macOS 磁盘管理工具，覆盖清理、空间分析、应用卸载与白名单
category: constraint
status: active
created: 2026-12-29T18:46
updated: 2026-12-31T17:12
---

<!-- compiled_truth -->

本产品为按需打开的简体中文 macOS 桌面工具。通过 GitHub 公开源码，持续构建 Intel 和 Apple Silicon 两套 DMG，避免分发开发机二进制。Mole 规则来源与许可按 [[rules-and-folder-notes]] 和 README 披露。
正式版以与项目版本一致的 vX.Y.Z 标签触发，GitHub Releases 分发 ad hoc 签名的两种镜像与校验文件。下载说明需区分文件损坏与开发者身份验证提示。
核心范围限定为四大模块：磁盘垃圾清理（含 60 天未访问孤儿应用残留）、磁盘空间占用分析、应用彻底卸载、白名单与完全磁盘访问权限（FDA）引导。
明确排除：系统优化/内存释放（`purge`）、常驻菜单栏监控、开机自启、定时自动清理、低空间告警弹窗。
详见 `docs/PRD.md`，安全与删除边界见 [[safety-delete-contract]]。

## Timeline

- time: 2026-12-29T18:46
  kind: decision
  summary: 确认首版四大模块范围、个人自用主窗口形态及本期不做清单
  source: 需求对齐对话及 docs/PRD.md v1.0-draft
- time: 2026-12-31T16:50
  kind: reversal
  summary: 从单人自用扩展为 GitHub 开源分发，要求双架构自动构建及上游归属说明
  source: 用户提出开源与 CI 需求并授权重新提交
- time: 2026-12-31T17:12
  kind: decision
  summary: 标签发布正式版，普通推送保留构建验证，采用临时签名并说明安全提示
  source: 用户要求配置 GitHub Releases 自动发布与安装排障说明
