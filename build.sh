#!/usr/bin/env bash
# 全球网测 · Go 版 CLI 构建脚本
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"

export CGO_ENABLED=0
LDFLAGS="-s -w"

build() {
  local out="$1" goos="$2" goarch="$3"
  GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags "$LDFLAGS" -o "$out" .
  echo "built $out ($goos/$goarch, $(du -h "$out" | cut -f1))"
}

# 默认：当前主机平台（本机 → gnt-go）
out="gnt-go"
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) out="gnt-go.exe" ;;
esac
build "$out" "$(go env GOOS)" "$(go env GOARCH)"

# 交叉编译示例（取消注释并按需运行）：
# build gnt-go-linux-arm64  linux  arm64
# build gnt-go-linux-armv7  linux  arm   # 需在构建命令中加 GOARM=7
# build gnt-go.exe          windows amd64
# build gnt-go-darwin-arm64 darwin  arm64
