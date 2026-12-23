#Requires -Version 7.0

# Goの引数はそのまま渡す。検査中だけ、未指定のキャッシュと一時領域を作業ツリー内に置く。
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$previous = @{}
try {
    if (-not $env:GITHUB_ACTIONS) {
        $root = Join-Path (Split-Path -Parent $PSScriptRoot) '.cache'
        $paths = @{ GOCACHE = 'go-build'; GOMODCACHE = 'go-mod'; GOTMPDIR = 'go-tmp' }
        foreach ($name in $paths.Keys) {
            $value = [Environment]::GetEnvironmentVariable($name)
            if ($value) { continue }
            $path = Join-Path $root $paths[$name]
            if ($name -eq 'GOTMPDIR') { [void][IO.Directory]::CreateDirectory($path) }
            # PowerShellが未定義の $null を空文字列に変換しないようにする。
            $previous[$name] = $value ?? [NullString]::Value
            [Environment]::SetEnvironmentVariable($name, $path)
        }
    }
    & go @args
    $code = $LASTEXITCODE
}
finally {
    foreach ($name in $previous.Keys) {
        [Environment]::SetEnvironmentVariable($name, $previous[$name])
    }
}
exit $code
