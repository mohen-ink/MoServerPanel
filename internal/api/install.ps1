function Install-MoAgent {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory)][string]$Hub,
        [Parameter(Mandatory)][string]$Token,
        [string]$Name,
        [switch]$ManagedOnly,
        [string]$GhProxy,
        [string]$DataDir = "$env:ProgramData\MoServerPanel",
        [string]$InstallDir = "$env:ProgramFiles\MoServerPanel"
    )
    $ErrorActionPreference = 'Stop'
    $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw '请使用管理员 PowerShell 运行'
    }
    $InstallDir = [IO.Path]::GetFullPath($InstallDir)
    $DataDir = [IO.Path]::GetFullPath($DataDir).TrimEnd('\')
    $exe = Join-Path $InstallDir 'mo-server-panel.exe'
    $service = Get-CimInstance Win32_Service -Filter "Name='MoServerPanel'"
    if ($service) {
        $path = [regex]::Escape($exe)
        $data = [regex]::Escape($DataDir)
        if ($service.PathName -notmatch "^`"?$path`"?( --port \d+)? --data-dir `"?$data`"?$") {
            throw '现有服务路径不匹配，请核对 -InstallDir 和 -DataDir'
        }
    }

    if (!(Test-Path -LiteralPath $exe) -or !(& $exe --help | Select-String -SimpleMatch 'fleet join ')) {
        $base = 'https://github.com/mohen-ink/MoServerPanel/releases/latest/download'
        if ($GhProxy) { $base = $GhProxy.TrimEnd('/') + '/' + $base }
        if ($base -notlike 'https://*') { throw '下载加速前缀需使用 HTTPS' }
        [IO.Directory]::CreateDirectory($InstallDir) | Out-Null
        $tmp = Join-Path $InstallDir ("mo-" + [guid]::NewGuid() + ".exe")
        try {
            [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
            Invoke-WebRequest -UseBasicParsing -Uri "$base/mo-server-panel.exe" -OutFile $tmp
            Invoke-WebRequest -UseBasicParsing -Uri "$base/SHA256SUMS.txt" -OutFile "$tmp.sha256"
            $sum = (Get-FileHash -Algorithm SHA256 -LiteralPath $tmp).Hash
            if (!(Select-String -LiteralPath "$tmp.sha256" -Pattern "^$sum\s+\*?mo-server-panel\.exe$")) {
                throw 'SHA-256 校验失败'
            }
            if (!(& $tmp --help | Select-String -SimpleMatch 'fleet join ')) {
                throw '最新发布版尚不支持 Fleet'
            }
            if ($service) { Stop-Service -Name MoServerPanel }
            Move-Item -LiteralPath $tmp -Destination $exe -Force
        } finally {
            Remove-Item -LiteralPath $tmp, "$tmp.sha256" -Force -ErrorAction SilentlyContinue
        }
    }

    $joinArgs = @('--hub', $Hub, '--token', $Token, '--data-dir', $DataDir)
    if ($Name) {
        if ($PSVersionTable.PSVersion -lt [version]'7.3' -or $PSNativeCommandArgumentPassing -eq 'Legacy') {
            $Name = $Name -replace '(\\*)"', '$1$1\"'
        }
        $joinArgs += @('--name', $Name)
    }
    if ($ManagedOnly) { $joinArgs += '--managed-only' }
    & $exe fleet join @joinArgs
    if ($LASTEXITCODE -ne 0) { throw '节点接入失败' }

    if (!$service) {
        & $exe service install --data-dir $DataDir
    } elseif ((Get-Service MoServerPanel).Status -eq 'Stopped') {
        & $exe service start
    } else {
        & $exe service restart
    }
    if ($LASTEXITCODE -ne 0) { throw '服务启动失败' }
    Start-Sleep -Seconds 3
    if ((Get-Service MoServerPanel).Status -ne 'Running') { throw '服务未运行' }
    Write-Host '已接入主控，MoServerPanel 服务正在运行。' -ForegroundColor Green
}
