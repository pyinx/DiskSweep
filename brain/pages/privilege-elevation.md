---
id: privilege-elevation
title: 按需管理员提权采用一次性 Manifest 受控子命令，不常驻特权 Helper
category: decision
status: active
created: 2026-12-29T18:46
updated: 2026-12-29T18:46
---

<!-- compiled_truth -->

涉及 `/Library/*`、`/tmp`、`/var/tmp` 或系统级应用残留时，不安装常驻的 `SMJobBless`/LaunchDaemon 特权 Helper（规避 Apple Developer ID 付费签名门槛与常驻 root 进程维护成本）。
改用单二进制内置受控子命令（`--priv-exec <manifest.json>`）：仅当用户确认的待操作项包含系统级路径时，将精确操作清单写入 `0600` 临时文件，通过单次 macOS 原生管理员授权弹窗以 root 一次性执行、二次校验 [[safety-delete-contract]] 与 `lstat` 防符号链接逃逸，回传逐项 JSON 结果后立即退出。
用户取消授权时优雅降级：垃圾清理跳过系统级项并保留用户级结果；应用卸载在本体需提权时中止整应用卸载。

## Timeline

- time: 2026-12-29T18:46
  kind: decision
  summary: 确定个人自用场景采用一次性 Manifest 提权子命令方案，避免常驻特权 Helper
  source: 技术方案对齐对话
