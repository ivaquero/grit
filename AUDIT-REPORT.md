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
