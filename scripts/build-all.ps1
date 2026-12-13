param(
    [switch]$AllPlatforms,
    [string]$LocalPyCharmPath = "D:/DevTools/PyCharm 2025.1.1.1"
)

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot

$env:PATH = "D:\DevTools\nvm\v20.19.0;D:\DevTools\Go\bin;D:\DevTools\Java\jdk-21\bin;" + $env:PATH
$env:GOPATH = "D:\DevTools\Go\gopath"

Write-Host "==> [1/4] Building shared React Web UI..." -ForegroundColor Cyan
Set-Location (Join-Path $Root "web-ui")
npm run build

Write-Host "==> [2/4] Building shande-core Go daemon..." -ForegroundColor Cyan
Set-Location (Join-Path $Root "core")
go test ./...

$targets = @(
    @{ GOOS = "windows"; GOARCH = "amd64"; Folder = "win32-x64"; Name = "shande-core.exe" }
)
if ($AllPlatforms) {
    $targets += @(
        @{ GOOS = "darwin"; GOARCH = "arm64"; Folder = "darwin-arm64"; Name = "shande-core" },
        @{ GOOS = "darwin"; GOARCH = "amd64"; Folder = "darwin-x64"; Name = "shande-core" },
        @{ GOOS = "linux"; GOARCH = "amd64"; Folder = "linux-x64"; Name = "shande-core" }
    )
}

foreach ($t in $targets) {
    $env:GOOS = $t.GOOS
    $env:GOARCH = $t.GOARCH
    $env:CGO_ENABLED = "0"
    $outDir = Join-Path $Root "vscode-ext\bin\$($t.Folder)"
    New-Item -ItemType Directory -Force -Path $outDir | Out-Null
    $outFile = Join-Path $outDir $t.Name
    Write-Host "    Building $($t.GOOS)/$($t.GOARCH) -> $outFile"
    go build -ldflags="-s -w" -o $outFile ./cmd/shande-core
    if ($t.GOOS -eq "windows" -and $t.GOARCH -eq "amd64") {
        Copy-Item $outFile (Join-Path $Root "core\shande-core.exe") -Force
    }
}
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue

Write-Host "==> [3/4] Compiling & packaging VS Code extension (.vsix)..." -ForegroundColor Cyan
Set-Location (Join-Path $Root "vscode-ext")
npm run typecheck
npm run compile
npx --yes @vscode/vsce package --allow-missing-repository --no-dependencies

Write-Host "==> [4/4] Building PyCharm / JetBrains plugin (.zip)..." -ForegroundColor Cyan
Set-Location (Join-Path $Root "jetbrains-plugin")
$env:JAVA_HOME = "D:\DevTools\Java\jdk-21"
if (Test-Path $LocalPyCharmPath) {
    & .\gradlew.bat buildPlugin "-PlocalIdePath=$LocalPyCharmPath" --no-daemon
} else {
    & .\gradlew.bat buildPlugin --no-daemon
}

Write-Host "`nAll artifacts built successfully!" -ForegroundColor Green
Write-Host "  Core Binary : $Root\core\shande-core.exe"
Write-Host "  VS Code     : $(Get-ChildItem (Join-Path $Root 'vscode-ext\*.vsix') | Select-Object -First 1 -ExpandProperty FullName)"
Write-Host "  PyCharm     : $(Get-ChildItem (Join-Path $Root 'jetbrains-plugin\build\distributions\*.zip') | Select-Object -First 1 -ExpandProperty FullName)"
