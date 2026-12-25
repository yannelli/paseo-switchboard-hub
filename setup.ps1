$ErrorActionPreference = 'Stop'
$arch = [Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
switch ($arch) {
    'Arm64' { $target = 'arm64' }
    'X64' { $target = 'amd64' }
    default { throw 'Use an x64 or ARM64 computer.' }
}
$platform = 'windows'
$name = 'switchboard.exe'
if ($IsLinux -or $IsMacOS) {
    $platform = if ($IsLinux) { 'linux' } else { 'darwin' }
    $name = 'switchboard'
}
$exe = Join-Path $PSScriptRoot "dist/$platform-$target/$name"
if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw 'Extract the full setup ZIP first.'
}
& $exe install $PSScriptRoot
exit $LASTEXITCODE
