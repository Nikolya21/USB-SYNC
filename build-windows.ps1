# Windows x64, Visual Studio, Go 1.27, CMake 3.24+
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$previousCore = $env:SYNC_CORE_EXE
$previousCgo = $env:CGO_ENABLED
function Assert-BuildStep([string]$Step) {
    if ($LASTEXITCODE -ne 0) { throw "$Step failed with exit code $LASTEXITCODE" }
}
Push-Location $PSScriptRoot
try {
    if ($env:OS -ne 'Windows_NT') { throw 'Build on Windows x64.' }
    $env:CGO_ENABLED = '0'
    $build = Join-Path $PSScriptRoot 'build'
    $cmake = Join-Path $build 'native'
    $out = Join-Path $build 'USB-Sync-Windows-x64'
    New-Item -ItemType Directory -Force -Path $out | Out-Null
    cmake -S . -B $cmake -A x64 '-DCMAKE_MSVC_RUNTIME_LIBRARY=MultiThreaded'
    Assert-BuildStep 'CMake configure'
    cmake --build $cmake --config Release --parallel 2
    Assert-BuildStep 'C++ build'
    ctest --test-dir $cmake -C Release --output-on-failure --no-tests=error -E '^go_planner$'
    Assert-BuildStep 'C++ tests'
    $core = Join-Path $cmake 'sync_core\Release\sync-core.exe'
    $env:SYNC_CORE_EXE = (Resolve-Path $core).Path
    go vet ./...
    Assert-BuildStep 'go vet'
    go test -count=1 ./...
    Assert-BuildStep 'Go and C++ integration'
    $app = Join-Path $out 'USB-SYNC.exe'
    go build -trimpath -buildvcs=false -tags 'desktop,production' -ldflags '-s -w -H windowsgui' -o $app .
    Assert-BuildStep 'Desktop build'
    Copy-Item -LiteralPath $core -Destination $out -Force
    $names = @('USB-SYNC.exe','sync-core.exe','SelfTest.cmd','START.txt','THIRD_PARTY.txt')
    foreach ($name in $names[2..4]) {
        Copy-Item -LiteralPath (Join-Path 'packaging' $name) -Destination $out -Force
    }
    $test = Start-Process -FilePath $app -ArgumentList @('--self-test','--quiet') -PassThru -Wait
    if ($test.ExitCode -ne 0) { throw "Packaged application test failed with exit code $($test.ExitCode)" }
    $files = @($names | ForEach-Object { Join-Path $out $_ })
    $checksums = Join-Path $out 'SHA256SUMS.txt'
    $files | ForEach-Object {
        $hash = (Get-FileHash -LiteralPath $_ -Algorithm SHA256).Hash.ToLowerInvariant()
        "$hash  $(Split-Path -Leaf $_)"
    } | Set-Content -LiteralPath $checksums -Encoding Ascii
    $zip = Join-Path $build 'USB-Sync-Windows-x64.zip'
    Compress-Archive -LiteralPath ($files + $checksums) -DestinationPath $zip -Force
    Write-Output $zip
} finally {
    $env:SYNC_CORE_EXE = $previousCore
    $env:CGO_ENABLED = $previousCgo
    Pop-Location
}
