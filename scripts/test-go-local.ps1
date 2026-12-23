#Requires -Version 7.0

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$localGo = Join-Path $PSScriptRoot 'go-local.ps1'
$cache = Join-Path (Split-Path -Parent $PSScriptRoot) '.cache'
$saved = @{}

# Goを起動せず、呼び出し時に渡された引数と設定だけを調べる。
function go {
    Set-Variable -Scope 1 -Name LASTEXITCODE -Value $testExitCode
    [pscustomobject]@{
        Arguments = $args
        Build = $env:GOCACHE
        Modules = $env:GOMODCACHE
        Temp = $env:GOTMPDIR
    }
}

try {
    foreach ($name in 'GITHUB_ACTIONS', 'GOCACHE', 'GOMODCACHE', 'GOTMPDIR') {
        $saved[$name] = [Environment]::GetEnvironmentVariable($name) ?? [NullString]::Value
        [Environment]::SetEnvironmentVariable($name, [NullString]::Value)
    }
    foreach ($testExitCode in 0, 17) {
        $result = & $localGo list -f '{{.Dir}}' '空白 あり'
        if ($LASTEXITCODE -ne $testExitCode -or ($result.Arguments -join '|') -cne 'list|-f|{{.Dir}}|空白 あり') {
            throw 'Goの引数または終了コードが変わりました。'
        }
        if ($result.Build -cne (Join-Path $cache 'go-build') -or $result.Modules -cne (Join-Path $cache 'go-mod') -or
            $result.Temp -cne (Join-Path $cache 'go-tmp') -or -not [IO.Directory]::Exists($result.Temp)) {
            throw '作業領域内のGoキャッシュと一時ディレクトリを利用できません。'
        }
        if ((Test-Path Env:GOCACHE) -or (Test-Path Env:GOMODCACHE) -or (Test-Path Env:GOTMPDIR)) {
            throw 'Goの終了後も検査用の設定が残っています。'
        }
    }
    $testExitCode = 0
    $env:GOCACHE = Join-Path $cache '指定済み'
    $result = & $localGo env
    if ($result.Build -cne $env:GOCACHE -or $env:GOCACHE -cne (Join-Path $cache '指定済み')) {
        throw '指定済みのGoキャッシュを上書きしました。'
    }
    $env:GITHUB_ACTIONS = 'true'
    $result = & $localGo env
    if ($result.Build -cne $env:GOCACHE -or $null -ne $result.Modules -or $null -ne $result.Temp) {
        throw 'GitHub Actionsの設定を変更しました。'
    }
}
finally {
    foreach ($name in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($name, $saved[$name])
    }
}
