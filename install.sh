#!/bin/sh
# Grit installer for macOS / Linux.
# Downloads a release binary; the repository is not needed at runtime.
set -eu

# 发布仓库地址，fork 或用镜像时可用 GRIT_REPO 覆盖。
REPO="${GRIT_REPO:-ivaquero/grit}"
BINDIR="${GRIT_BINDIR:-$HOME/.local/bin}"

# --bootstrap：装完顺手把 grit init 写进 rc，对应 oxidizer 安装脚本的行为。
# 只追加一行 eval，不动 rc 里的既有内容；已有该行时不重复写。
# 依赖不会被自动安装——那是包管理器的事，grit 只给出 grit doctor 的体检入口。
bootstrap=0
for arg in "$@"; do
    case "$arg" in
    --bootstrap) bootstrap=1 ;;
    *)
        echo "grit: unknown option '$arg' (supported: --bootstrap)" >&2
        exit 1
        ;;
    esac
done

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
darwin | linux) ;;
*)
    echo "grit: unsupported OS '$os' (use install.ps1 on Windows)" >&2
    exit 1
    ;;
esac

arch=$(uname -m)
case "$arch" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*)
    echo "grit: unsupported architecture '$arch'" >&2
    exit 1
    ;;
esac

version="${GRIT_VERSION:-}"
if [ -z "$version" ]; then
        version=$(curl -fsSL "https://api.github.com/repos/${REPO}/releases?per_page=30" |
        grep '"tag_name"' | cut -d'"' -f4 | grep -E '^v[0-9]' | head -n1 | sed 's/^v//') || true
fi
if [ -z "${version:-}" ]; then
    echo "grit: cannot determine the latest release; set GRIT_VERSION" >&2
    exit 1
fi

name="grit_${version}_${os}_${arch}"
url="https://github.com/${REPO}/releases/download/v${version}/${name}.tar.gz"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

echo "grit: downloading ${version} (${os}/${arch})"
curl -fsSL "$url" -o "${tmp}/${name}.tar.gz"
tar -xzf "${tmp}/${name}.tar.gz" -C "$tmp"

mkdir -p "$BINDIR"
install -m 755 "${tmp}/grit" "${BINDIR}/grit"
echo "grit: installed ${BINDIR}/grit"

case ":${PATH}:" in
*":${BINDIR}:"*) ;;
*) echo "grit: ${BINDIR} is not in PATH" ;;
esac

shell_name=${SHELL##*/}
init_line="eval \"\$(grit init --shell ${shell_name})\""

if [ "$bootstrap" = 1 ]; then
    # 只认 bash / zsh：fish 的启动语法不同（不是 eval "$(...)"），
    # 往 config.fish 里写一行 POSIX 语法等于埋一个每次开 shell 的报错。
    case "$shell_name" in
    bash | zsh) rc="$HOME/.${shell_name}rc" ;;
    *)
        echo "grit: 无法为 shell '$shell_name' 自动写入配置，请手工加这一行：" >&2
        echo "  ${init_line}" >&2
        exit 1
        ;;
    esac

    touch "$rc"
    if grep -qF 'grit init --shell' "$rc"; then
        echo "grit: ${rc} 已有 grit init 行，未重复写入"
    else
        printf '\n# grit\n%s\n' "${init_line}" >>"$rc"
        echo "grit: 已写入 ${rc}"
    fi

    # BINDIR 不在 PATH 时一并持久化，否则下次开 shell 依然找不到 grit。
    case ":${PATH}:" in
    *":${BINDIR}:"*) ;;
    *)
        if ! grep -qF "export PATH=\"${BINDIR}" "$rc"; then
            printf 'export PATH="%s${PATH:+:$PATH}"\n' "${BINDIR}" >>"$rc"
            echo "grit: 已把 ${BINDIR} 追加进 PATH（写在 ${rc}）"
        fi
        ;;
    esac

    echo
    echo "grit: 重新打开 shell，或执行  source ${rc}"
    echo "grit: 体检缺失的工具：      grit doctor"
    exit 0
fi

cat <<'EOF'

Next: add this line to your shell rc (~/.zshrc or ~/.bashrc):

  eval "$(grit init --shell ${SHELL##*/})"

Then reload the shell. Completion is optional:

  eval "$(grit completion --shell ${SHELL##*/})"

Or let the installer do both:  sh install.sh --bootstrap
EOF
