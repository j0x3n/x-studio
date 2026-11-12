param([switch]$Stop, [switch]$Supervise, [switch]$Wsl, [switch]$WatchStdin, [string]$Cli)

[Console]::OutputEncoding = [Text.Encoding]::UTF8
$ErrorActionPreference = 'Stop'
$projectRoot = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$stateDir = Join-Path $projectRoot '.cache/local-codex'
$exePath = Join-Path $stateDir 'codex-bridge.exe'
$pidPath = Join-Path $stateDir 'bridge.pid'
$relayPidPath = Join-Path $stateDir 'relay.pid'
$runtimeLog = Join-Path $stateDir 'runtime.log'
New-Item -ItemType Directory -Force $stateDir | Out-Null

# Read only the bridge settings. The token stays out of launch arguments and logs.
$envFile = Join-Path $projectRoot '.env'
if (Test-Path -LiteralPath $envFile) {
    foreach ($line in Get-Content -LiteralPath $envFile) {
        if ($line -match '^(LOCAL_CODEX_TOKEN|LOCAL_CODEX_MODEL|CODEX_BRIDGE_LISTEN|CODEX_BINARY|LOCAL_CODEX_WSL_DISTRO|LOCAL_CODEX_RELAY_LISTEN)=(.*)$') {
            [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2].Trim('"', "'"), 'Process')
        }
    }
}
$bridgeListen = $env:CODEX_BRIDGE_LISTEN
if (-not $bridgeListen) { $bridgeListen = '127.0.0.1:8766' }
$bridgeUrl = 'http://' + ($bridgeListen -replace '^(0\.0\.0\.0)?:', '127.0.0.1:')
$headers = @{Authorization = "Bearer $env:LOCAL_CODEX_TOKEN"}
$relayDistro = $env:LOCAL_CODEX_WSL_DISTRO
if (-not $relayDistro) { $relayDistro = 'Ubuntu-26.04' }
$relayListen = $env:LOCAL_CODEX_RELAY_LISTEN
if (-not $relayListen) { $relayListen = '172.17.0.1' }

function ConvertTo-WslPath([string]$path) {
    if ($path -notmatch '^([A-Za-z]):[\\/](.*)$') { throw 'WSL 桥接需要 Windows 盘符路径' }
    return '/mnt/' + $Matches[1].ToLowerInvariant() + '/' + $Matches[2].Replace('\', '/')
}

function Stop-LocalRelay {
    if (-not (Test-Path -LiteralPath $relayPidPath)) { return }
    & wsl.exe -d $relayDistro --exec python3 $relayScript --stop --pid-file $relayPidFile 2>> $runtimeLog
    if ($LASTEXITCODE -ne 0) { throw 'WSL 转发未能正常停止' }
}

function Get-LocalBridge {
    if (-not (Test-Path -LiteralPath $pidPath)) { return }
    $bridgeId = 0
    if ([int]::TryParse((Get-Content -LiteralPath $pidPath -Raw), [ref]$bridgeId)) {
        $process = Get-Process -Id $bridgeId -ErrorAction SilentlyContinue
        if ($process -and $process.Path -eq $exePath) { return $process }
    }
}

function Stop-LocalBridge {
    $process = Get-LocalBridge
    if ($process) {
        try { Invoke-RestMethod -Method Post -Uri "$bridgeUrl/shutdown" -Headers $headers -NoProxy -TimeoutSec 3 | Out-Null } catch { }
        if (-not $process.WaitForExit(15000)) {
            Stop-Process -InputObject $process
            if (-not $process.WaitForExit(5000)) { throw 'Windows 桥接未能正常停止' }
        }
    }
    if (Test-Path -LiteralPath $pidPath) { Remove-Item -LiteralPath $pidPath }
}

function Write-RuntimeLog([string]$message) {
    Add-Content -LiteralPath $runtimeLog -Value "$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss') $message"
}

$relayScript = ConvertTo-WslPath (Join-Path $PSScriptRoot 'codex-wsl-relay.py')
$relayPidFile = ConvertTo-WslPath $relayPidPath

if ($Supervise) {
    if ($env:LOCAL_CODEX_TOKEN.Length -lt 32) { throw '本机 Codex 桥接令牌缺失或无效' }
    $env:CODEX_BRIDGE_TOKEN = $env:LOCAL_CODEX_TOKEN
    if (-not $env:CODEX_BINARY) { $env:CODEX_BINARY = $Cli }
    if (-not (Test-Path -LiteralPath $env:CODEX_BINARY -PathType Leaf)) { throw '本机 Codex CLI 不可用，请检查 CODEX_BINARY' }
    $bridge = Get-LocalBridge
    $relay = $null
    $relayArguments = @('-d', $relayDistro, '--exec', 'python3', $relayScript, '--listen', $relayListen, '--port', '8767', '--binary', (ConvertTo-WslPath $exePath), '--target', $bridgeListen, '--pid-file', $relayPidFile)
    $relayArguments = $relayArguments | ForEach-Object { if ($_ -match '\s') { '"' + $_ + '"' } else { $_ } }
    Write-RuntimeLog '本机 Codex 桥接监护已启动'
    $stopSignal = $null
    if ($WatchStdin) {
        # WSL owns the pipe and closes it when Studio stops.
        $stopSignal = [Console]::OpenStandardInput().ReadAsync([byte[]]::new(1), 0, 1)
    }
    try {
        while (-not ($stopSignal -and $stopSignal.IsCompleted)) {
            try {
                if (-not $bridge -or $bridge.HasExited) {
                    if ($bridge) { Write-RuntimeLog "Windows 桥接已退出（$($bridge.ExitCode)）" }
                    $bridge = Start-Process -FilePath $exePath -WorkingDirectory $stateDir -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $stateDir 'stdout.log') -RedirectStandardError (Join-Path $stateDir 'stderr.log')
                    Set-Content -LiteralPath $pidPath -Value $bridge.Id
                }
                if ($Wsl -and (-not $relay -or $relay.HasExited)) {
                    if ($relay) { Write-RuntimeLog "WSL 转发已退出（$($relay.ExitCode)）" }
                    Stop-LocalRelay
                    $relay = Start-Process -FilePath 'wsl.exe' -ArgumentList $relayArguments -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $stateDir 'relay-stdout.log') -RedirectStandardError (Join-Path $stateDir 'relay-stderr.log')
                }
            } catch {
                Write-RuntimeLog $_.Exception.Message
            }
            if ($stopSignal) { $null = $stopSignal.Wait(5000) } else { Start-Sleep -Seconds 5 }
        }
    } finally {
        if ($WatchStdin) {
            try { Stop-LocalBridge } finally { Stop-LocalRelay }
            Write-RuntimeLog 'Studio 已停止，本机 Codex 桥接已停止'
        }
    }
    exit
}

$sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
$taskKey = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes("$sid/$($projectRoot.ToUpperInvariant())"))).Substring(0, 12)
$taskName = "X Studio Codex Bridge $taskKey"
$unitName = "x-studio-codex-$($taskKey.ToLowerInvariant()).service"
$unitFile = Join-Path $stateDir $unitName

function Stop-BridgeTask {
    if (Test-Path -LiteralPath $unitFile) {
        & wsl.exe -d $relayDistro -u root --exec systemctl disable $unitName
        if ($LASTEXITCODE -ne 0) { throw '未能禁用 Studio 的 Codex 桥接监护' }
        $state = & wsl.exe -d $relayDistro --exec systemctl show --property=ActiveState --value $unitName
        if ($state -in @('active', 'activating', 'deactivating', 'reloading')) {
            & wsl.exe -d $relayDistro -u root --exec systemctl stop $unitName
            if ($LASTEXITCODE -ne 0) { throw '未能停止 Studio 的 Codex 桥接监护' }
        }
    }
    $task = Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
    if ($task) {
        $task | Disable-ScheduledTask | Out-Null
        $task | Stop-ScheduledTask
        $task | Unregister-ScheduledTask -Confirm:$false
    }
    Stop-LocalBridge
    Stop-LocalRelay
}

function Quote-SystemdArgument([string]$value) {
    return '"' + $value.Replace('\', '\\').Replace('"', '\"').Replace('%', '%%').Replace('$', '$$') + '"'
}

function Start-WslLifecycle([string]$engine, [string]$nativeBinary) {
    $user = & wsl.exe -d $relayDistro --exec id -un
    if ($LASTEXITCODE -ne 0 -or $user -notmatch '^[a-zA-Z0-9_.-]+$') { throw '无法识别 WSL Docker 用户' }
    $directory = (ConvertTo-WslPath $projectRoot).Replace('%', '%%')
    $enginePath = Quote-SystemdArgument (ConvertTo-WslPath $engine)
    $scriptPath = Quote-SystemdArgument $PSCommandPath
    $cliPath = Quote-SystemdArgument $nativeBinary
    $unit = @"
[Unit]
Description=X Studio Codex bridge lifecycle
After=docker.service
PartOf=docker.service

[Service]
User=$user
WorkingDirectory=$directory
Environment=WSL_INTEROP=/run/WSL/1_interop
ExecStart=/usr/bin/python3 deploy/studio-codex-lifecycle.py $enginePath -NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File $scriptPath -Supervise -WatchStdin -Wsl -Cli $cliPath
Restart=on-failure
RestartSec=5s
KillMode=mixed
TimeoutStopSec=45s

[Install]
WantedBy=docker.service
"@
    [IO.File]::WriteAllText($unitFile, $unit.Replace("`r`n", "`n") + "`n")
    & wsl.exe -d $relayDistro -u root --exec install -m 0644 (ConvertTo-WslPath $unitFile) "/etc/systemd/system/$unitName"
    if ($LASTEXITCODE -ne 0) { throw '无法安装 Studio 的 Codex 桥接监护' }
    & wsl.exe -d $relayDistro -u root --exec systemctl enable --now $unitName
    if ($LASTEXITCODE -ne 0) { throw '无法启动 Studio 的 Codex 桥接监护' }
}

$lock = [IO.File]::Open((Join-Path $stateDir 'operation.lock'), 'OpenOrCreate', 'Write', 'None')
try {
    if ($Stop) {
        Stop-BridgeTask
        Write-Output '本机 Codex 桥接已停止'
        exit
    }
    if ($env:LOCAL_CODEX_TOKEN.Length -lt 32) { throw '请先在 .env 设置至少 32 字符的 LOCAL_CODEX_TOKEN' }
    $nativeBinary = $env:CODEX_BINARY
    if (-not $nativeBinary) {
        $shimDir = Get-Item -LiteralPath (Split-Path (Get-Command codex -ErrorAction Stop).Source)
        # fnm's per-shell junction may disappear at logoff. Keep its stable target.
        $cliRoot = $shimDir.Target ?? $shimDir.FullName
        $nativeBinary = Get-ChildItem (Join-Path $cliRoot 'node_modules/@openai') -Filter codex.exe -Recurse -ErrorAction SilentlyContinue |
            Select-Object -First 1 -ExpandProperty FullName
        if (-not $nativeBinary) { throw '找不到原生 codex.exe，请通过 CODEX_BINARY 指定完整路径' }
    }
    if (-not (Test-Path -LiteralPath $nativeBinary -PathType Leaf)) { throw 'CODEX_BINARY 不存在' }
    $docker = Get-Command docker -ErrorAction SilentlyContinue
    $usesWslDocker = $Wsl -or ($docker -and $docker.Source -like '*.cmd' -and ((Get-Content -LiteralPath $docker.Source -Raw) -match 'wsl'))

    $go = (Get-Command go -CommandType Application -ErrorAction Stop).Source
    $env:GOMODCACHE = Join-Path $projectRoot '.cache/go-mod'
    $env:GOCACHE = Join-Path $projectRoot '.cache/go-build'
    $env:GOPROXY = 'off'
    $buildPath = Join-Path $stateDir 'codex-bridge.new.exe'
    try {
        $build = Start-Process -FilePath $go -ArgumentList ('build -trimpath -o "{0}" ./cmd/codex-bridge' -f $buildPath) -WorkingDirectory $projectRoot -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $stateDir 'build-stdout.log') -RedirectStandardError (Join-Path $stateDir 'build-stderr.log')
        if (-not $build.WaitForExit(300000)) {
            $build.Kill($true)
            throw '桥接编译超时'
        }
        if ($build.ExitCode -ne 0) { throw '桥接编译失败，请查看 .cache/local-codex/build-stderr.log' }
        Stop-BridgeTask
        [IO.File]::Move($buildPath, $exePath, $true)
    } finally {
        if (Test-Path -LiteralPath $buildPath) { Remove-Item -LiteralPath $buildPath }
    }

    $engine = Join-Path $env:LOCALAPPDATA 'Microsoft/WindowsApps/pwsh.exe'
    if (-not (Test-Path -LiteralPath $engine)) { $engine = Join-Path $PSHOME 'pwsh.exe' }
    if ($usesWslDocker) {
        Start-WslLifecycle $engine $nativeBinary
    } else {
        $arguments = '-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File "{0}" -Supervise -Cli "{1}"' -f $PSCommandPath, $nativeBinary
        $action = New-ScheduledTaskAction -Execute $engine -Argument $arguments -WorkingDirectory $projectRoot
        $principal = New-ScheduledTaskPrincipal -UserId $sid -LogonType Interactive
        $settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
        Register-ScheduledTask -TaskName $taskName -Action $action -Principal $principal -Settings $settings -Force | Out-Null
        Start-ScheduledTask -TaskName $taskName
    }

    $deadline = [DateTime]::UtcNow.AddSeconds(25)
    do {
        try {
            $health = Invoke-RestMethod -Uri "$bridgeUrl/health" -Headers $headers -NoProxy -TimeoutSec 6
            if ($health.available -and (-not $usesWslDocker -or (Test-Path -LiteralPath $relayPidPath))) {
                Write-Output '本机 Codex 桥接已启动，已启用自动恢复'
                exit
            }
        } catch {
            if ([int]$_.Exception.Response.StatusCode -eq 503) { throw '本机 Codex 登录状态不可用，请检查 CLI 登录' }
        }
        Start-Sleep -Milliseconds 500
    } while ([DateTime]::UtcNow -lt $deadline)
    throw '本机 Codex 桥接启动检查失败，请查看 .cache/local-codex/ 下的日志'
} finally {
    $lock.Dispose()
}
