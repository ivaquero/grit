# Grit installer for Windows.
# Downloads a release binary; the repository is not needed at runtime.
#
# -Bootstrap：装完顺手把 grit init 写进 rc，对应 oxidizer 安装脚本的行为。
# 只追加一行，不改动 rc 的既有内容；已有该行时不重复写。
# rc 位置默认取 $PROFILE，可用 -ProfilePath 或环境变量 GRIT_RC 覆盖——
# $PROFILE 在不同宿主（pwsh / Windows PowerShell / VS Code 内置终端）下指向
# 不同文件，脚本不能假设它就是你日常用的那一份。
# 依赖不会被自动安装——grit 只给体检入口（grit doctor），装什么由用户决定。
# 注意：param 必须是脚本的首个语句，$ErrorActionPreference 只能跟在它后面。
param(
    [switch]$Bootstrap,
    [string]$ProfilePath = $env:GRIT_RC
)

$ErrorActionPreference = 'Stop'

# 发布仓库地址，fork 或用镜像时可用 GRIT_REPO 覆盖。
$Repo = if ($env:GRIT_REPO) { $env:GRIT_REPO } else { 'ivaquero/grit' }
$BinDir = if ($env:GRIT_BINDIR) { $env:GRIT_BINDIR } else { Join-Path $HOME 'bin' }

# 判重用「子串」而不是整行：用户可能自己写过 grit init --shell pwsh 但转义写法不同，
# 整行比对会追加第二条，于是同一个 init 跑两遍、alias 表被覆盖一次。
$Marker = 'grit init --shell'

# Get-GritInitLine 按目标 rc 的家族挑语法。用 pwsh 装却往 ~/.bashrc 里写
# `... | Invoke-Expression` 的话，bash 会把整行当命令找不到。
function Get-GritInitLine {
    param([Parameter(Mandatory)][string]$Path)
    switch -Regex ([IO.Path]::GetFileName($Path)) {
        '^\.bashrc$|^\.bash_profile$|^\.bash_login$|^\.profile$' { return 'eval "$(grit init --shell bash)"' }
        '^\.zshrc$|^\.zshenv$|^\.zprofile$|^\.zlogin$' { return 'eval "$(grit init --shell zsh)"' }
        '^config\.fish$' { return 'grit init --shell fish | source' }
        default { return 'grit init --shell pwsh | Out-String | Invoke-Expression' }
    }
}

# Install-GritProfile 幂等地挂上 init 行，返回实际做了什么（created / appended / present）。
# 单独成函数是为了能被点源后直接测——安装脚本本体要联网下载二进制，
# 测试里跑它既慢又不可靠。
function Install-GritProfile {
    param(
        [Parameter(Mandatory)][string]$Path,
        [string]$Line
    )
    if (-not $Line) { $Line = Get-GritInitLine -Path $Path }

    $existed = Test-Path -LiteralPath $Path
    if (-not $existed) {
        $dir = Split-Path -Parent $Path
        if ($dir -and -not (Test-Path -LiteralPath $dir)) {
            New-Item -ItemType Directory -Path $dir -Force | Out-Null
        }
        # 空文件先建出来，后面的 AppendAllText 才不用区分两条路径。
        [IO.File]::WriteAllText($Path, '', (New-Object System.Text.UTF8Encoding($false)))
    }

    $raw = if ($existed) { [IO.File]::ReadAllText($Path) } else { '' }

    # 判重用子串而不是整行，见脚本顶部 $Marker 的注释。
    if ($raw -like "*$Marker*") {
        return [pscustomobject]@{ Path = $Path; Action = 'present'; Line = $null }
    }

    # 换行与编码都由这里定死：已有 CRLF 的 rc 保持 CRLF（不顺手改写用户文件的
    # 行尾），新建的一律 LF + UTF-8 无 BOM。5.1 的 Add-Content -Encoding utf8
    # 会写 BOM，而 rc 带 BOM 时 bash 会把第一行的字节当成命令名的一部分。
    $nl = if ($raw -match "\r\n") { "`r`n" } else { "`n" }
    # 空文件不加前导空行，非空的才空一行分段。
    $lead = if ($raw) { $nl } else { '' }
    [IO.File]::AppendAllText($Path, "$lead# grit$nl$Line$nl", (New-Object System.Text.UTF8Encoding($false)))
    return [pscustomobject]@{
        Path   = $Path
        Action = $(if ($existed) { 'appended' } else { 'created' })
        Line   = $Line
    }
}

# Add-PathEntry 是纯函数：把目录插到 PATH 最前面，已有则原样返回。
# 真正的注册表写入留给调用方，这样这段判断能在 CI 里跑。
function Add-PathEntry {
    param([AllowEmptyString()][string]$Current, [Parameter(Mandatory)][string]$Entry)
    $parts = @()
    if ($Current) { $parts = $Current -split ';' | Where-Object { $_ } }
    $norm = $Entry.TrimEnd('\')
    foreach ($p in $parts) { if ($p.TrimEnd('\') -eq $norm) { return $Current } }
    return (@($Entry) + $parts) -join ';'
}

function Install-GritBinary {
    param([string]$Repo, [string]$BinDir)

    $arch = switch ($env:PROCESSOR_ARCHITECTURE) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "grit: unsupported architecture '$env:PROCESSOR_ARCHITECTURE'" }
    }

    $version = $env:GRIT_VERSION
    if (-not $version) {
        $releases = Invoke-RestMethod "https://api.github.com/repos/$Repo/releases?per_page=30"
        $latest = $releases | Where-Object { $_.tag_name -match '^v[0-9]' } | Select-Object -First 1
        if (-not $latest) { throw 'grit: no release found; set GRIT_VERSION' }
        $version = $latest.tag_name -replace '^v', ''
    }

    $name = "grit_${version}_windows_${arch}"
    $url = "https://github.com/$Repo/releases/download/v$version/$name.zip"

    $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ([System.IO.Path]::GetRandomFileName())
    New-Item -ItemType Directory -Path $tmp -Force | Out-Null
    try {
        Write-Host "grit: downloading $version (windows/$arch)"
        $zip = Join-Path $tmp "$name.zip"
        Invoke-WebRequest -Uri $url -OutFile $zip -UseBasicParsing
        Expand-Archive -Path $zip -DestinationPath $tmp -Force

        New-Item -ItemType Directory -Path $BinDir -Force | Out-Null
        $target = Join-Path $BinDir 'grit.exe'
        Move-Item -Path (Join-Path $tmp 'grit.exe') -Destination $target -Force
        Write-Host "grit: installed $target"
    }
    finally {
        Remove-Item -Path $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}

function Invoke-GritMain {
    Install-GritBinary -Repo $Repo -BinDir $BinDir

    if ($env:PATH -notlike "*$BinDir*") {
        Write-Host "grit: $BinDir is not in PATH"
        Write-Host "  add it with: [Environment]::SetEnvironmentVariable('PATH', `"$BinDir;`$env:PATH`", 'User')"
    }

    if (-not $Bootstrap) {
        Write-Host ''
        Write-Host 'Next: add this line to $PROFILE:'
        Write-Host '  grit init --shell pwsh | Out-String | Invoke-Expression'
        Write-Host ''
        Write-Host 'Optional completion:'
        Write-Host '  grit completion --shell pwsh | Out-String | Invoke-Expression'
        Write-Host ''
        Write-Host 'Or let the installer do it:  ./install.ps1 -Bootstrap'
        return
    }

    $rc = if ($ProfilePath) { $ProfilePath } else { $PROFILE }
    $r = Install-GritProfile -Path $rc
    switch ($r.Action) {
        'present' { Write-Host "grit: $rc 已有 grit init 行，未重复写入" }
        'created' { Write-Host "grit: 创建了 $rc 并写入 init 行" }
        default { Write-Host "grit: 已写入 $rc" }
    }

    # BinDir 不在 PATH 时写进用户级环境变量，重开 shell 也找得到 grit。
    if ($env:PATH -notlike "*$BinDir*") {
        $userPath = [Environment]::GetEnvironmentVariable('PATH', 'User')
        $newPath = Add-PathEntry -Current $userPath -Entry $BinDir
        if ($newPath -ne $userPath) {
            [Environment]::SetEnvironmentVariable('PATH', $newPath, 'User')
            Write-Host "grit: 已把 $BinDir 加入用户 PATH"
        }
    }

    Write-Host ''
    Write-Host 'grit: 重新打开 shell，或执行  . ' $rc
    Write-Host 'grit: 体检缺失的工具：      grit doctor'
}

# 点源（. ./install.ps1）时只导出函数，不下载不写文件——测试就是这么用的。
if ($MyInvocation.InvocationName -ne '.') {
    Invoke-GritMain
}
