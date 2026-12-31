<p align="center"><img src="internal/brand/icon.png" width="84" alt="DiskSweep"></p>
<h1 align="center">DiskSweep</h1>
<p align="center"><strong>See what takes up space on your Mac. Review each item before you delete it.</strong></p>
<p align="center">
  <a href="https://github.com/pyinx/DiskSweep/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/pyinx/DiskSweep?color=2763b5"></a>
  <a href="https://github.com/pyinx/DiskSweep/actions/workflows/macos.yml"><img alt="macOS CI" src="https://github.com/pyinx/DiskSweep/actions/workflows/macos.yml/badge.svg?branch=main"></a>
  <a href="LICENSE"><img alt="MIT" src="https://img.shields.io/badge/license-MIT-31766e"></a>
</p>

[简体中文](README.md) · **English**　·　**[Download for macOS](https://github.com/pyinx/DiskSweep/releases/latest)**　·　[Issues](https://github.com/pyinx/DiskSweep/issues)

Native Go + MyGo app for Apple Silicon and Intel. The interface is currently in Simplified Chinese.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/storage-dark.png">
  <img src="docs/screenshots/storage-light.png" alt="Storage view with folder sizes and protected locations" width="100%">
</picture>

| Review caches | Inspect an app | Manage exclusions |
| --- | --- | --- |
| [![Review caches](docs/screenshots/cleanup-dark.png)](docs/screenshots/cleanup-dark.png) | [![Inspect an app](docs/screenshots/apps-light.png)](docs/screenshots/apps-light.png) | [![Manage exclusions](docs/screenshots/settings-dark.png)](docs/screenshots/settings-dark.png) |

*Select a thumbnail for the full view. These screenshots use the app’s UI with sample files, disk usage and permission settings.*

## Where to start

- **Find large folders.** Open 磁盘空间分析 and follow the largest entries. The app explains common locations such as `Library` and `.npm`. A `≥` prefix indicates a partial measurement. APFS can share blocks between files, so deleting a folder may free less space than its displayed size.
- **Review a cleanup.** Select 开始扫描, then search by path or expand a category. Reveal an item in Finder or use the shield to exclude it. Builds from inactive projects, WeChat and DingTalk media, and local Time Machine snapshots start unchecked.
- **Remove an app.** Open 应用彻底卸载 to review the app and its related files. Deselect preferences you want to keep for a future reinstall.

> [!WARNING]
> **Cleanup permanently deletes confirmed items.** The storage explorer and uninstaller use the Trash by default. Custom exclusions apply only to cleanup. Check build folders for hand-written files. Chat media may not be recoverable, and deleting a snapshot removes that restore point.

## Install

Open the [latest release](https://github.com/pyinx/DiskSweep/releases/latest). Under **Assets**, download one disk image and its matching `.dmg.sha256` file. Check Apple menu → About This Mac if you’re unsure which build to choose.

| Chip or processor | Disk image suffix |
| --- | --- |
| Apple M series | `-arm64.dmg` |
| Intel | `-x86_64.dmg` |

Put the two files in an empty folder. Open Terminal in that folder and run both checks.

```sh
shasum -a 256 -c DiskSweep-*.dmg.sha256
hdiutil verify DiskSweep-*.dmg
```

Look for `OK` and a successful disk image verification. Open the DMG, drag DiskSweep to Applications and launch it from there. Releases use **ad hoc signing** without Apple Developer ID or notarization. Checksums help detect corruption. An ad hoc signature cannot establish publisher identity.

## If macOS blocks the app

**“DiskSweep is damaged and can’t be opened”**

Stop and verify that the files came from [this repository’s releases](https://github.com/pyinx/DiskSweep/releases). If either check fails, discard the download and fetch the matching pair again. Quit any older copy, reinstall from the verified image, then check the installed app.

```sh
codesign --verify --deep --strict --verbose=2 /Applications/DiskSweep.app
```

Expect `valid on disk` and `satisfies its Designated Requirement`. If verification fails or the damage warning persists, stop using that copy. Build from source or [report the issue](https://github.com/pyinx/DiskSweep/issues) with your macOS version, processor, filename and verification results. Redact personal paths.

**Unidentified developer or Apple cannot check for malicious software**

If you trust the source, the checks passed and you understand the risk, try opening the app once. Go to System Settings → Privacy & Security and select **Open Anyway** for DiskSweep if offered. If macOS reports malware or warns that the app will damage your computer, do not open it. See [Apple’s guidance](https://support.apple.com/en-us/102445).

## Permissions and preferences

Some operations request administrator approval. Without Full Disk Access, results for protected locations may be incomplete. Preferences live in `~/.config/macos-diskclean/`. When no local exclusion list exists, DiskSweep attempts to import valid entries from `~/.config/mole/whitelist`. The lists are maintained independently. Choose 浅色 (light), 深色 (dark) or 自动 (system) in the sidebar.

## Build on macOS

Install Xcode Command Line Tools and the Go version in [go.mod](go.mod). Run these commands from the repository root.

```sh
go mod download
go mod verify
go vet ./...
go test -race -count=1 ./...
go run ./cmd/diskclean
```

After closing the app, build both disk images and checksums in `dist/`.

```sh
bash scripts/package-macos.sh arm64
bash scripts/package-macos.sh x86_64
```

[GitHub Actions](.github/workflows/macos.yml) runs tests on the host architecture, cross-compiles both builds and verifies the binaries, signatures and disk images. Pushes, pull requests and manual runs produce build artifacts. For releases, maintainers set `version` in `mygo.json` and `AppVersion` in `internal/brand/brand.go` to the same `X.Y.Z`, push the commit to `main`, then push a matching tag.

```sh
tag="v$(plutil -extract version raw mygo.json)"
git tag "$tag" && git push origin "$tag"
```

Only matching version tags publish a release with both images and their checksums. Existing releases are not overwritten.

## Acknowledgments and license

DiskSweep is independently maintained and runs without Mole. Thanks to [tw93/Mole CLI V1.9.7](https://github.com/tw93/Mole/tree/V1.9.7). Parts of the following rules draw on or adapt its work. The [original MIT notice](LICENSES/Mole.txt) ships with the app.

| Area | Upstream influence |
| --- | --- |
| [Cleanup rules](internal/rules/clean_rules.json) | Cache paths and matching patterns for macOS, browsers and development tools |
| [Guard](internal/safety/guard.go) and [scanner](internal/cleaner/cleaner.go) | Protected applications and heuristics for orphaned directories |
| [Exclusions](internal/safety/whitelist.go) and [uninstaller](internal/uninstaller/uninstaller.go) | List compatibility and locations of related app files |

Mole.app 1.26.2 also informed the risk categories, folder explanations and Trash interactions. Its licensing is separate from the open-source CLI. This repository does not distribute Mole.app or its resource bundle. DiskSweep uses MyGo for the UI and a [macOS integration layer](internal/macos) for system operations.

DiskSweep is [MIT licensed](LICENSE). Dependency licenses are included in `DiskSweep.app/Contents/Resources/Licenses/`.
