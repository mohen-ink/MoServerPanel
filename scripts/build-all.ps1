param(
    [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9a-zA-Z.-]+)?$')][string]$Version = "0.1.9-dev",
    [string]$OutputDir = "$PSScriptRoot\..\release",
    [switch]$SkipFrontend
)

$ErrorActionPreference = "Stop"
$root = Resolve-Path "$PSScriptRoot\.."
$output = [System.IO.Path]::GetFullPath($OutputDir)
New-Item -ItemType Directory -Path $output -Force | Out-Null
Push-Location $root
try {
    if (-not $SkipFrontend) {
        Push-Location "$root\web"
        try {
            if (-not (Test-Path node_modules)) {
                npm ci
                if ($LASTEXITCODE -ne 0) { throw "npm ci failed" }
            }
            npm run build
            if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
        } finally { Pop-Location }
    }

    if (-not (Test-Path "internal\nginx\embed\nginx.zip")) {
        & "$PSScriptRoot\fetch-nginx.ps1"
        if ($LASTEXITCODE -ne 0) { throw "Fetching Windows Nginx failed" }
    }

    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    go build -trimpath -ldflags "-s -w -X main.Version=$Version" -o (Join-Path $output "mo-server-panel.exe") ./cmd/panel
    if ($LASTEXITCODE -ne 0) { throw "Windows amd64 build failed" }

    foreach ($arch in @("amd64", "arm64")) {
        $env:GOOS = "linux"
        $env:GOARCH = $arch
        go build -trimpath -ldflags "-s -w -X main.Version=$Version" -o (Join-Path $output "mo-server-panel-linux-$arch") ./cmd/panel
        if ($LASTEXITCODE -ne 0) { throw "Linux $arch build failed" }
    }

    $assets = @("mo-server-panel.exe", "mo-server-panel-linux-amd64", "mo-server-panel-linux-arm64", "install-linux.sh", "uninstall-linux.sh")
    foreach ($script in @("install-linux.sh", "uninstall-linux.sh")) {
        $content = [IO.File]::ReadAllText((Join-Path $PSScriptRoot $script)).Replace("`r`n", "`n")
        [IO.File]::WriteAllText((Join-Path $output $script), $content, [Text.UTF8Encoding]::new($false))
    }
    $lines = foreach ($asset in $assets) {
        $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $output $asset)).Hash.ToLowerInvariant()
        "$hash  $asset"
    }
    [IO.File]::WriteAllText((Join-Path $output 'SHA256SUMS.txt'), ($lines -join "`n") + "`n", [Text.Encoding]::ASCII)
    Write-Host "Built Windows amd64, Linux amd64, and Linux arm64 assets in $output"
} finally {
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}
