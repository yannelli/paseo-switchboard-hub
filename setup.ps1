& {
    $ErrorActionPreference = 'Stop'

    function Get-WindowsTarget($Machine, $Native, $Process) {
        # A 32-bit shell or an emulated x64 shell can report the wrong CPU.
        $arch = if ($Machine) { $Machine } elseif ($Native) { $Native } else { $Process }
        switch ($arch) {
            'ARM64' { return 'arm64' }
            'AMD64' { return 'amd64' }
            'X64'   { return 'amd64' }
            default { throw "Unsupported Windows architecture '$arch'. Use x64 or ARM64." }
        }
    }

    function Start-Switchboard([string]$Kit) {
        if ([Environment]::OSVersion.Platform -eq 'Win32NT') {
            $cpu = [Environment]::GetEnvironmentVariable('PROCESSOR_ARCHITECTURE', 'Machine')
            $target = Get-WindowsTarget $cpu $env:PROCESSOR_ARCHITEW6432 $env:PROCESSOR_ARCHITECTURE
            $exe = Join-Path $Kit "dist/windows-$target/switchboard.exe"
        } else {
            & /bin/sh (Join-Path $Kit 'setup.sh')
            return
        }
        if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
            throw 'Extract the full setup ZIP first.'
        }
        & $exe install $Kit
    }

    Start-Switchboard $PSScriptRoot
    exit $LASTEXITCODE
}
