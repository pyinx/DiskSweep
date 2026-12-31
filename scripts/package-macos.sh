#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
arch=${1:-}
case "$arch" in
  arm64) target=arm64 ;;
  x86_64) target=amd64 ;;
  *) printf 'Usage: bash scripts/package-macos.sh arm64|x86_64\n' >&2; exit 2 ;;
esac
export GOOS=darwin GOARCH="$target" CGO_ENABLED=0
version=$(plutil -extract version raw mygo.json)
identifier=$(plutil -extract identifier raw mygo.json)
name=$(plutil -extract name raw mygo.json)
icon=$(plutil -extract icon raw mygo.json)
main=$(plutil -extract main raw mygo.json)
work=$(mktemp -d "${TMPDIR:-/tmp}/disksweep.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
stage="$work/image"
app="$stage/$name.app"
res="$app/Contents/Resources"
exe="$app/Contents/MacOS/$name"
setdir="$work/AppIcon.iconset"
mkdir -p "$res/Licenses" "$(dirname "$exe")" "$setdir" dist
go build -mod=readonly -trimpath -buildvcs=false -ldflags='-s -w' -o "$exe" "$main"
[[ $(lipo -archs "$exe") == "$arch" ]]
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" "$icon" --out "$setdir/icon_${size}x${size}.png" >/dev/null
  sips -z "$((size*2))" "$((size*2))" "$icon" --out "$setdir/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$setdir" -o "$res/AppIcon.icns"
plist="$app/Contents/Info.plist"
plutil -create xml1 "$plist"
put() { plutil -insert "$1" -string "$2" "$plist"; }
put CFBundleIdentifier "$identifier"
put CFBundleName "$name"
put CFBundleExecutable "$name"
put CFBundleIconFile AppIcon.icns
put CFBundlePackageType APPL
put CFBundleShortVersionString "$version"
put CFBundleVersion "${GITHUB_RUN_NUMBER:-1}"
put NSDesktopFolderUsageDescription '扫描桌面上的闲置项目构建产物。'
put NSDocumentsFolderUsageDescription '检查文稿目录中的开发项目占用。'
put NSDownloadsFolderUsageDescription '列出下载目录中的安装包供你确认。'
plutil -lint "$plist"
cp LICENSE LICENSES/Mole.txt "$res/Licenses/"
cp "$(go env GOROOT)/LICENSE" "$res/Licenses/Go.txt"
go list -mod=readonly -deps -f '{{if and .Module (not .Module.Main)}}{{.Module.Dir}}{{end}}' "$main" | sort -u > "$work/modules"
while IFS= read -r mod; do
  [[ -n "$mod" ]] || continue
  cp "$mod/LICENSE" "$res/Licenses/${mod##*/}.txt"
  if [[ -f "$mod/NOTICE" ]]; then cp "$mod/NOTICE" "$res/Licenses/${mod##*/}-NOTICE.txt"; fi
done < "$work/modules"
codesign --force --sign - --timestamp=none "$app"
codesign --verify --strict --deep "$app"
ln -s /Applications "$stage/Applications"
dmg="$name-$version-$arch.dmg"
hdiutil create -quiet -format UDZO -fs HFS+ -volname "$name" -srcfolder "$stage" "$work/$dmg"
hdiutil verify -quiet "$work/$dmg"
mv "$work/$dmg" dist/
cd dist
shasum -a 256 "$dmg" > "$dmg.sha256"
shasum -a 256 -c "$dmg.sha256"
