# 系统能力：清单、转换、摘要、计时、自更新

oxidizer 的 `docs/systems.md` 只有三行清单（`update` / `clean log|volume|container|chrome` /
macOS `allow`），`docs/utilities.md` 只列了 pandoc / ffmpeg 六个转换名。
grit 把这一层真正做成了可扩展的东西，本文按能力域展开，并在末尾标出**没有对应实现**的部分。

## 软件清单：grit manifest

定义在 `defaults/manifest.toml`，7 个工具。三个动作：

```bash
grit manifest backup <tool> [slot]   # 导出安装列表到备份区
grit manifest apply  <tool> [slot]   # 按清单装回来
grit manifest clean  <tool>          # 清该工具的缓存
```

| tool | stem | 备份文件 | 导出方式 | 特殊字段 |
| --- | --- | --- | --- | --- |
| scoop | scoop | `bks` | `scoop export --config` | `verbatim`——原样存文件，不做行解析 |
| conda | conda | `bkce{slot}` | `conda-tree -n {env} leaves` | `slot`（多份命名清单）、`clean`、`remove` |
| julia | julia | `bkjl{slot}` | Go 侧调用 julia（`runner = "julia"`） | `slot`、`clean` |
| npm | node | `bknjx` | `npm ls -g --depth 0 --json` | `format = "json-deps"`——从 JSON 提依赖名 |
| tlmgr | texlive | `bktlx` | `tlmgr list --only-installed` | `filter = "(collection-[0-9A-Za-z]+)"`、`drop = "basic\|rds"` |
| vscode | vscode | `bkvsx` | `code --list-extensions` | `apply` 逐包装（`--install-extension {pkg}`） |
| winget | winget | `bkwx` | `winget export -s winget -o {file}` | 原生 json，`import` 直接吃 |

设计要点：

- **`{slot}` 让一个工具存多份清单**（conda 的 `bkcework` / `bkceresearch`），
  对应 oxidizer 里靠全局变量拼文件名的做法。
- **`filter` / `drop` 是解析期的**：tlmgr 的输出混着集合包与提示行，
  正则收 collection 包、丢掉 `basic` 与 `rds`，不需要外部 `grep`。
- **`grit doctor` 会查备份归属**（`manifestOwner`）：同一个文件若被两个工具声明，
  立刻报出来——这是 oxidizer 用文件名约定隐式承担的风险。
- `-n` 是 dry-run，`apply` 尤其建议先跑一遍看清单。

## 文档转换：grit conv

声明在 `defaults/convert.toml`，13 个转换器，全部走 `pandoc` / `ffmpeg` / `typst`：

```
文本 / 版面   todocx  tohtml  topdf  totyp  tomd  toipynb  ipynb2py  py2html
图片         tojpg   topng
音视频       tomp3   tomp4
辅助         pdref
```

`grit conv <name> [file]`：给了 file 就转它，不给则按各转换器声明的约定名处理
（`grit list conv` 打印名字与输入输出）。加一个新转换器是往 TOML 里写一条，
不改 Go 代码——这是 oxidizer 的 `toxxx` 系列函数做不到的扩展方式。

## 摘要与计时

`grit hash <md5|sha1|sha256|sha512> [file...]`（别名 `md5 / sha1 / sha2 / sha5`）
输出与 coreutils 逐字节一致的 `<hex>  <name>`，三平台三 shell 同一格式；
oxidizer 那版直接转发 `md5sum.exe` / `sha256sum.exe`，在 Windows 上要求额外装 coreutils。

`grit bench`（别名 `tt`）用 hyperfine 计当前 shell 加载 rc 的耗时。两个已知语义：
用户的 hyperfine 参数优先（grit 的 `--warmup 3` 自动让位，否则重复开关会让 hyperfine
直接报错）；Windows 宿主上传的是 `. ~/.bashrc` 形式，让实际执行的那个 bash
自己解析主目录——WSL 的 bash 看不见 `C:/...`。

## 自更新与迁移

`grit self-update [-f] [--version <tag>] [-n]` 从 GitHub Release 下载对应平台二进制替换自身。
oxidizer 的 `upox` 是 `git pull` + 重跑安装脚本，要求用户机器上有 git 与源码树；
换成纯 Release 下载是有意的架构演进，代价是必须真的发 Release。

`grit migrate [--from <json>] [--to <toml>] [-n] [-f]` 把 oxidizer 的 `config.json`
转成 `custom.toml`（`plugins_load` / `plugins_plus` 这些运行期不再使用的字段会被读进来但不再生效，
见 [plugins.md](plugins.md#用户级扩展通道)）。

## 平台与前置工具

| 能力 | 需要的可执行文件 | 平台 |
| --- | --- | --- |
| `manifest backup/apply` | 对应 tool 本身 | 见上表；scoop / winget 仅 windows |
| `manifest backup conda` | `conda-tree`（第三方） | 全平台 |
| `conv` | `pandoc` / `ffmpeg` / `typst` | 全平台 |
| `bench` | `hyperfine` | 全平台 |
| `hash` | —— | 全平台（Go 标准库） |
| `self-update` | —— | 全平台，需能访问 GitHub Release |

## oxidizer 系统面里 grit 没有的部分

| oxidizer | grit 现状 |
| --- | --- |
| `update`（系统级统一升级） | **没有统一入口**，只有各工具自己的升级别名：`aups`（apt）、`sups`（scoop `update *`）、`wup`（winget）、`bup`（brew）、`cup`（conda）、`rsup`（rustup）、`tlups`（tlmgr）、`nup`（npm） |
| `clean`（回收站 / 日志 / Volumes / Containers / Chrome 缓存） | 仅 Windows 有一条磁盘清理别名 `clean`；其余按 `grit manifest clean <tool>` 分工具清理。**没有 macOS / linux 的系统级 clean** |
| macOS `allow`（放行未签名应用） | **没有**——这是需要 `sudo spctl` 的破坏性操作，grit 刻意不封装 |
| `test_oxpath` 等内部自检函数 | 转成 Go 单元测试（15 个包 / 190 个测试函数），不再暴露给用户 |
| 关机 / 重启别名 | **刻意不做**（见 PARITY-AUDIT 第七节：安全层连续拦截，且封装它们对配置工具没有价值） |
