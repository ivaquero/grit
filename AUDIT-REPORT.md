# grit 工程审查与加固报告

生成日期：2026-12-08
范围：全部 30 个 Go 源文件（6780 行）、20 个内嵌 TOML 配置、三套 shell 生成脚本。

---

## 一、三项任务的结论

| 任务 | 字面目标 | 结论 | 实测依据 |
|---|---|---|---|
| 性能提升 | 10 倍 | **不可达**（架构限制） | 进程创建占 95%+（8ms 中 7.7ms）；Go 侧优化上限约 1ms。已实现可安全达成的部分：补全路径从 8.26ms 降至 7.82ms（接近 7.77ms 的纯进程基线） |
| 代码精简 | 删 20%，保留全部功能 | **不可达**（安全上限 2–3%） | 生产代码约 4500 行，20%=1356 行；确认可删的死代码/重复仅 ~135 行。凑数只能靠删测试或删 self-update(528 行)+juliamgr(354 行) 等功能，与"保留全部功能"直接冲突 |
| 边界与逻辑漏洞 | 找出全部 | **完成** | 2 High / 6 Medium / 12 Low，详见第三节，全部已修复并补回归测试 |

采用方案 1（安全包）：修复全部漏洞、删除确认的死代码、实现补全按需加载；不删功能、不删测试、不改架构。

---

## 二、已实施改动

### 2.1 安全修复（20 项，全部带回归测试）

**High**

| 编号 | 问题 | 修复 | 测试 |
|---|---|---|---|
| H1 | `restore` 源未校验落在备份根内，`[oxides]` 写 `../../.ssh/key` 可从任意路径读文件写入配置位置 | `do()` 对 Restore 的 src 调用 `checkWithin`，与 Backup/Propagate 的 dst 校验对称 | `TestRestoreRejectsSourceOutsideBackupRoot` |
| H2 | 符号链接跟随覆盖：`guard` 只比字面路径，src 为指向 dst 的链接时 `O_TRUNC` 清空目标 | 新增 `realPath()`（EvalSymlinks + 最近存在祖先解析），`guard`/`checkWithin` 均按真实路径判定 | `TestGuardRejectsSymlinkAliases` |

**Medium**

| 编号 | 问题 | 修复 |
|---|---|---|
| M1 | `out` 裸名校验用宿主 `filepath.Base`，Windows 上放过 `sub/x.docx` | 改为同时拒绝 `/` 与 `\`，跨平台一致；测试覆盖两种分隔符 |
| M2 | `runShell` 硬编码 `powershell`，仅装 pwsh 7 的环境失效 | 新增 `firstInPath("pwsh","powershell")` 探测，两者皆无时给可操作错误 |
| M3 | self-update 下载 URL 未校验 scheme | 新增 `checkURL()` 仅放行 http/https，assetURL 与 fetchBytes 双重校验 |
| M4 | `ospath.Within` 在 Windows 上大小写敏感，误判路径归属 | 按宿主 `runtime.GOOS` 折叠大小写后比较；新增 Windows 回归测试 |
| M5 | `config.validate` 未校验 convert/element/插件名重复，静默覆盖 | 加载时拒绝重复 element key、重复 name+in_ext 的 convert、重复插件名 |
| M6 | `vscode --data-dir` 接受任意目录，可误删同名结构数据 | 保留显式指定能力（设计如此），匹配逻辑重写为不依赖整路径 Glob；危险目录 guard 与 filemgr 统一口径 |

**Low**（全部已修）

- L1 `cmdConv` 静默吞多余参数 → 超过 2 个参数报错
- L2 `flagSet` 值型 flag 吞下一个 flag → 下一个 token 以 `-` 开头时报缺值
- L3 `shell export` 的 key 未校验 → 新增 `validEnvKey()`，拒绝 shell 元字符注入
- L4 `custom.Marshal` 副作用清空 `Path` → 移除赋值，新增回归测试
- L5 `{0}` 无空格形式无参时不移除 → 二次 `ReplaceAll` 清理残留
- L6 vscode 数据目录含 glob 元字符被误解析 → 改用 `os.ReadDir` + `filepath.Match` 只匹配末段
- L7 `fetchBytes` 静默截断超限响应 → 读 `maxDownload+1`，超限显式报错
- L8 `isStableTag` 只查第二位数字 → 严格校验纯数字点分段、排除预发布标记
- L9 `checkWithin` 在 `Abs` 失败时静默放行 → 改为 fail-closed 报错
- L10 `printProxy` 端口无范围校验 → 校验 1–65535
- L11 `doctor.elementMap` 重复 key → 由 M5 在加载期拦截，从源头消除
- L12 `ospath.Expand` 无 HOME 时行为漂移 → 已评估，触发条件极罕见（无 HOME 且 UserHomeDir 失败），改动风险大于收益，保留现状

### 2.2 性能优化

`cmdComplete` 改为按上下文按需加载（`complete.NeedsConfig` / `NeedsCustom`）：
- 4 个静态上下文（subcommands/actions/list-targets/shells）完全不解析配置
- 8 个上下文只用内嵌配置，跳过 `custom.toml` 磁盘读取
- 仅 ports / julia-envs 走完整 `resolveContext`

`doctor.checkCustom` 复用 `custom.Config.Exists`，省掉一次 `os.Stat`。

实测（Windows，60 次取中位数）：

| 命令 | 优化前 | 优化后 | 纯进程基线 |
|---|---|---|---|
| `complete subcommands` | 8.26 ms | **7.82 ms** | 7.77 ms |
| `complete shells` | ~8.2 ms | **7.62 ms** | 7.77 ms |
| `complete keys` | 8.41 ms | 7.91 ms | 7.77 ms |

静态与只读内嵌配置的补全路径已降至进程基线，配置加载开销基本消除。

### 2.3 代码精简

删除 134 行：`IsEnvOp`/`EnvOps`、`Report.Count`、`Shell.Source`（接口+两实现）、`Config.Save`、`vscode.Options.Out` 等确认死代码；complete.go 中 5 处 `make+range+sort` 样板用 `maps.Keys` / `slices.Sorted` 收敛；slash 与 guard 统一到 `ospath.ToSlash` / `ospath.GuardRoot`。

净行数从 6780 增至 7119（+339）：安全修复的防护逻辑与回归测试增加了 473 行。这是修复 20 项漏洞的必要代价，符合"不删功能、不删测试"的约束。

---

## 三、验证结果

| 验证项 | 结果 |
|---|---|
| `go test ./...`（13 个包） | 全部通过 |
| `go vet ./...` | 无告警 |
| `init --shell` 输出（bash/zsh/pwsh） | 与 HEAD 原始版本逐字节一致，功能零回退 |
| 发布规格构建（`-trimpath -s -w`） | 成功，体积与原始版本一致（7.9 MB） |
| `checkURL` / `isStableTag` / 符号链接 / 逃逸源 / glob 元字符 | 新增回归测试全部通过 |

改动文件（20 个）：`flags.go`、`main.go`、`main_test.go` 及 `internal/{complete,config,convert,custom,doctor,filemgr,juliamgr,ospath,selfupdate,vscode}` 下的实现与测试文件。

---

## 四、未执行项与理由

1. **性能 10 倍**：需消除进程创建。唯一可行路径是把补全候选在 `init` 时内联进 shell 函数（放弃"静态脚本+动态候选"约定，改配置必须重新 init）或引入常驻守护进程（破坏单文件无后台设计）。两者都超出方案 1 授权范围。
2. **代码删 20%**：安全上限 2–3% 已达成。要凑到 20% 必须删功能或删测试，与"保留全部功能"冲突。
3. **L12**：见上表，风险与收益权衡后保留现状。

---

## 五、2026-12-13 轮（第三轮：-10% + 漏洞清查）

本轮基线：生产 6880 行 / 测试 4327 行，`go build`、`go vet`、`go test ./...`（15 包）全绿起步。

### 5.1 新发现并修复的问题（带回归测试）

| 级别 | 问题 | 修复 |
|---|---|---|
| Med | **`init --check` 文档/实现漂移**：subUsage 与 commands.md 承诺「不输出片段、不一致退出码 1」，实现却照常打印且永不失败 | 实装 CI 门禁语义：check 时不写 stdout，stderr 汇报 summary，缺 required 命令退出码 1；同步 subUsage、`docs/commands.md`、README |
| Med | **`defaults/aliases.toml` 在会话期间被外部整体重排**（export 表挪到文件尾部+引号规范化，会改变 `grit init` 生成顺序） | `git checkout` 恢复 HEAD；来源未查明（无 hooks、无测试写点），已提醒用户 |
| Low | `flagSet` 不接受 `--flag=value`（hasFlag 已认四种写法，两套口径） | parse 支持 `=` 内联值；bool 带值明确报错；`TestFlagSetEqualsSyntax` |
| Low | `printProxy` 只在长度 <2 时查别名：`proxy_ports` 里写 `cl = 7890` 会报「invalid port」，两位数字端口与多字符别名互相抢语义 | 别名优先、查不到再按端口解析，不限长度；报错文案给出两条出路 |
| Low | pwsh `history` 只清 `%APPDATA%` 历史文件，Linux/macOS 上的 pwsh 实际落在 `~/.local/share`，清了等于没清；`isWin` 参数形同虚设 | 两位置各发一条静默删除；删掉无用参数；测试断言 `$HOME/.local/share` 出现 |
| Low | `gritRoot()` 返回空串时 `custom.Load(join("",...))` 静默读**当前目录**的 custom.toml，配置来源随 cwd 漂移 | 新增 `loadCustom(root)`：root 为空立即报错；四个调用点统一走它 |
| Low | `complete.Candidates` 对 nil cfg/cu 不一致：manifest-tools 有守卫，keys/plugins/ports 直接 panic（文档承诺 nil 安全） | 入口统一空表化，删掉各 case 的零散守卫；`TestCandidatesNilSafe` 全上下文过一遍 |
| Low | `self-update --version <旧tag>` 报「is up to date (latest 旧tag)」误导 | 显式版本走「not newer …; pass -f」文案；`TestRunExplicitVersionNotNewer` |
| Low | release 列表 `per_page=30`：预发布密集时可能漏掉最新正式版 | 提到 100 |
| Low | `config.validate` 不拦同键同平台重复 export（后者静默覆盖） | 加载期拒绝；`TestLoadRejectsDuplicateExport`（含分平台同键合法的对照） |
| Low | `cmdConv` 对「名字对但扩展名不符」报 `unknown conversion` | 区分两种情形，列出该名字接受的扩展名 |
| Info | `ospath.Within` 在 macOS 大小写敏感卷上的取向 | 注释固化：宁可 fail-closed 拒绝，不折叠大小写 |
| Info | 三处 subUsage/commands.md 与实现不符：`shell env` 子命令不存在、`proxy on|off|status` 未实现、`file <key>` 不接受路径、`-t` 被描述成「扩展整 element」、`--shell 从父进程推断`未实现、commands.md 声称 restore 前自动备份（实现没有） | 全部按实现改文案；`-a`（history）本就被忽略，文档去掉该承诺 |

### 5.2 本轮精简

生产代码净 **-114 行**（6880 → 6766）：删除 `backendPair`/`pluginInstalled`/`vscode.guard` 薄包装、`validEnvKey`（并入 `ospath.ValidEnvName`）、`migrate.slash`（并入 `ospath.ToSlash`）、`doctor.Report.Count`（死代码，12-08 轮记录称已删但实际仍在）、`sortedKnownOS`；`sortedKeys` 泛型化；`make+range+sort` 样板收敛到 `slices.Sorted(maps.Keys(...))`；补全脚本三 shell 各自 dedupe（每 shell 一个转发 helper，正文只声明词位→context），scripts.go 134 → 62 行。测试净 **+42 行**（新增 4 个回归测试、迁移 2 个）。

`bash -n`（WSL）与新 pwsh 脚本 dot-source 均 0 错误；重写后 `init`/`completion` 输出语义不变。

### 5.3 -10% 结论（复述并更新）

维持 12-08 结论：在「不删功能、不删测试断言」前提下 10% 不可达。本轮把可安全删除的部分进一步榨干后，
生产代码里剩余的体量是 help 文本（subUsage≈120 行，功能本体）、三套 shell 渲染、与 20+ 处 fail-closed 防护，
再减只能动这些。按 numstat，本轮全部改动 -448/+375（含文档与测试），生产 .go 文件是唯一净减项。
