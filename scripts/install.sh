#!/bin/sh
# install.sh -- install or update mdPress with one command:
#
#   curl -fsSL https://github.com/yeasy/mdPress/releases/latest/download/install.sh | sh
#
# On a Mac it installs the app in Applications and opens it. macOS shows no
# first-open warning, because only browsers and the like mark what they
# download as quarantined. On Linux it installs the mdpress command in
# ~/.local/bin, or in /usr/local/bin for root. Either way it takes the latest
# release for this computer's chip and checks it against the release's
# checksums.txt before touching what is installed.
#
# Write ${name} before anything but ASCII: in a UTF-8 terminal the bash of macOS
# takes the first byte of … or 。 for a part of the name.
#
# Env: MDPRESS_INSTALL_DIR replaces the folder; MDPRESS_NO_OPEN=1 leaves the
# Mac app closed.
set -eu

repo="https://github.com/yeasy/mdPress"

# say ENGLISH CHINESE -- in the language the computer is set to.
say() {
  case "$language" in zh*) printf '%s\n' "$2" ;; *) printf '%s\n' "$1" ;; esac
}
fail() {
  say "$1" "$2" >&2
  exit 1
}
fetch() {
  curl -fL --retry 3 --connect-timeout 20 "$@"
}

# Sets version. Both files then come from one release, even if another comes out
# in between.
find_latest() {
  latest="$(fetch -sS -o /dev/null -w '%{url_effective}' "$repo/releases/latest")" ||
    fail "Could not reach GitHub. Check the connection and try again." "无法连接 GitHub。请检查网络后重试。"
  version="${latest##*/v}"
  case "$version" in
    *[!0-9.]* | "") fail "Could not find the latest release at $repo/releases" "找不到最新版本，请打开 $repo/releases 查看" ;;
  esac
}

# download ARCHIVE -- into a new staging folder inside $folder, so that moving
# the result into place is instant and cannot stop halfway.
download() {
  staging="$(mktemp -d "$folder/.mdpress-install.XXXXXX")"
  trap 'rm -rf "${staging:?}"' EXIT
  trap 'exit 1' HUP INT TERM
  say "Downloading mdPress ${version}…" "正在下载 mdPress ${version}……"
  { fetch --progress-bar -o "$staging/$1" "$repo/releases/download/v$version/$1" &&
    fetch -sS -o "$staging/checksums.txt" "$repo/releases/download/v$version/checksums.txt"; } ||
    fail "The download failed. Check the connection and try again." "下载失败。请检查网络后重试。"
  if command -v sha256sum >/dev/null 2>&1; then sum=$(sha256sum "$staging/$1"); else sum=$(shasum -a 256 "$staging/$1"); fi
  grep -qxF "${sum%% *}  $1" "$staging/checksums.txt" ||
    fail "The download does not match its published checksum, so nothing was installed. Try again." \
      "下载的文件与公布的校验和不一致，没有安装。请重试。"
}

install_mac_app() {
  [ "$(sw_vers -productVersion | cut -d. -f1)" -ge 13 ] ||
    fail "mdPress needs macOS 13 or later." "mdPress 需要 macOS 13 或更高版本。"
  for prefix in "${HOMEBREW_PREFIX:-/opt/homebrew}" /usr/local; do
    [ ! -d "$prefix/Caskroom/mdpress-desktop" ] ||
      fail "Homebrew manages mdPress on this Mac. Update it with: brew update && brew upgrade --cask yeasy/tap/mdpress-desktop" \
        "这台 Mac 上的 mdPress 由 Homebrew 管理。请这样更新：brew update && brew upgrade --cask yeasy/tap/mdpress-desktop"
  done

  folder="${MDPRESS_INSTALL_DIR:-/Applications}"
  if [ -z "${MDPRESS_INSTALL_DIR:-}" ] && [ ! -w "$folder" ]; then
    folder="$HOME/Applications"
  fi
  mkdir -p "$folder"
  app="$folder/mdPress.app"
  # Unsaved writing is worth more than an update: never quit the app.
  # shellcheck disable=SC2009 # pgrep would take the path as a pattern
  if ps -axo comm= | grep -qF "$app/Contents/MacOS/"; then
    fail "mdPress is open. Quit it, then run this command again." "mdPress 正在运行。请先退出，再运行一次这条命令。"
  fi

  # uname says x86_64 in a terminal that runs under Rosetta.
  if [ "$(sysctl -n hw.optional.arm64 2>/dev/null || printf 0)" = 1 ]; then chip=arm64; else chip=x86_64; fi
  find_latest
  download "mdPress-macOS-$version-$chip.zip"
  { ditto -x -k "$staging/mdPress-macOS-$version-$chip.zip" "$staging/new" &&
    codesign --verify --deep --strict "$staging/new/mdPress.app" 2>/dev/null; } ||
    fail "The downloaded app is damaged, so nothing was installed. Try again." "下载的应用已损坏，没有安装。请重试。"

  if [ -e "$app" ]; then mv "$app" "$staging/old.app"; fi
  if ! mv "$staging/new/mdPress.app" "$app"; then
    [ ! -e "$staging/old.app" ] || mv "$staging/old.app" "$app"
    fail "Could not write to $folder." "无法写入 ${folder}。"
  fi
  say "Installed mdPress $version in $folder." "mdPress $version 已安装到 ${folder}。"
  [ -n "${MDPRESS_NO_OPEN:-}" ] || open "$app"
}

install_linux_command() {
  case "$(uname -m)" in
    x86_64 | amd64) chip=amd64 ;;
    aarch64 | arm64) chip=arm64 ;;
    *) fail "There is no mdPress download for this processor: $(uname -m)" "没有适合这种处理器的安装包：$(uname -m)" ;;
  esac
  if [ "$(id -u)" = 0 ]; then folder=/usr/local/bin; else folder="$HOME/.local/bin"; fi
  folder="${MDPRESS_INSTALL_DIR:-$folder}"
  mkdir -p "$folder"
  find_latest
  download "mdpress_${version}_linux_$chip.tar.gz"
  { tar -xzf "$staging/mdpress_${version}_linux_$chip.tar.gz" -C "$staging" mdpress && "$staging/mdpress" --version >/dev/null; } ||
    fail "The downloaded command does not run here, so nothing was installed." "下载的命令无法在这台电脑上运行，没有安装。"
  mv -f "$staging/mdpress" "$folder/mdpress"

  say "Installed mdPress $version in $folder." "mdPress $version 已安装到 ${folder}。"
  case ":$PATH:" in
    *":$folder:"*) say "Start with: mdpress quickstart my-book" "先试试：mdpress quickstart my-book" ;;
    *) say "Start with: $folder/mdpress quickstart my-book (add $folder to PATH to type just mdpress)" \
      "先试试：$folder/mdpress quickstart my-book（把 $folder 加入 PATH 后，只需输入 mdpress）" ;;
  esac
}

# The shell reads this file from a pipe. Everything runs from main, on the last
# line, so a download cut short runs nothing.
main() {
  case "$(uname -s)" in
    Darwin)
      # The first language in System Settings, such as "zh-Hans-CN".
      language="$(defaults read -g AppleLanguages 2>/dev/null | tr -d ' ",()' | sed '/^$/d;q' || true)"
      install_mac_app
      ;;
    Linux)
      language="${LC_ALL:-${LC_MESSAGES:-${LANG:-en}}}"
      install_linux_command
      ;;
    *)
      language=en
      fail "This installs mdPress on a Mac or on Linux. For Windows, see $repo#windows" ""
      ;;
  esac
}

main "$@"
