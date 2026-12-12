# Grit installer for Windows.
# Downloads a release binary; the repository is not needed at runtime.
#
# -Bootstrap：装完顺手把 grit init 写进 $PROFILE，对应 oxidizer 安装脚本的行为。
# 只追加一行，不改动 $PROFILE 的既有内容；已有该行时不重复写。
# 依赖不会被自动安装——grit 只给体检入口（grit doctor），装什么由用户决定。
# 注意：param 必须是脚本的首个语句，$ErrorActionPreference 只能跟在它后面。
param(
    [switch]$Bootstrap
)

$ErrorActionPreference = 'Stop'

# 发布仓库地址，fork 或用镜像时可用 GRIT_REPO 覆盖。
$Repo = if ($env:GRIT_REPO) { $env:GRIT_REPO } else { 'ivaquero/grit' }
$BinDir = if ($env:GRIT_BINDIR) { $env:GRIT_BINDIR } else { Join-Path $HOME 'bin' }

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

if ($env:PATH -notlike "*$BinDir*") {
    Write-Host "grit: $BinDir is not in PATH"
    Write-Host "  add it with: [Environment]::SetEnvironmentVariable('PATH', `"$BinDir;`$env:PATH`", 'User')"
}

if ($Bootstrap) {
    # $PROFILE 在新机器上常常根本不存在，先幂等补上再写。
    if (-not (Test-Path $PROFILE)) {
        $dir = Split-Path -Parent $PROFILE
        if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
        New-Item -ItemType File -Path $PROFILE -Force | Out-Null
        Write-Host "grit: 创建了 $PROFILE"
    }

    if (Select-String -Path $PROFILE -SimpleMatch -Pattern 'grit init --shell' -Quiet) {
        Write-Host 'grit: $PROFILE 已有 grit init 行，未重复写入'
    }
    else {
        Add-Content -Path $PROFILE -Encoding utf8 -Value "`ngrit init --shell pwsh | Out-String | Invoke-Expression"
        Write-Host "grit: 已写入 $PROFILE"
    }

    # BinDir 不在 PATH 时写进用户级环境变量，重开 shell 也找得到 grit。
    if ($env:PATH -notlike "*$BinDir*") {
        $userPath = [Environment]::GetEnvironmentVariable('PATH', 'User')
        if ($userPath -notlike "*$BinDir*") {
            [Environment]::SetEnvironmentVariable('PATH', "$BinDir;$userPath", 'User')
            Write-Host "grit: 已把 $BinDir 加入用户 PATH"
        }
    }

    Write-Host ''
    Write-Host 'grit: 重新打开 shell，或执行  . $PROFILE'
    Write-Host 'grit: 体检缺失的工具：      grit doctor'
    return
}

Write-Host ''
Write-Host 'Next: add this line to $PROFILE:'
Write-Host '  grit init --shell pwsh | Out-String | Invoke-Expression'
Write-Host ''
Write-Host 'Optional completion:'
Write-Host '  grit completion --shell pwsh | Out-String | Invoke-Expression'
Write-Host ''
Write-Host 'Or let the installer do it:  ./install.ps1 -Bootstrap'
