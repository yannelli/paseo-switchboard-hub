& {
    $ErrorActionPreference = 'Stop'
    # Binding errors on this nested block can leave pwsh -File with exit code 0.
    $Mode = switch ($args.Count) {
        0 { 'install' }
        1 { $args[0] }
        2 { if ($args[0] -eq '-Mode') { $args[1] } }
    }
    if ($Mode -notin 'install', 'upgrade', 'repair') {
        throw 'Choose install, upgrade or repair.'
    }
    $Mode = $Mode.ToLowerInvariant()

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
            & /bin/sh (Join-Path $Kit 'setup.sh') $Mode
            return
        }
        if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
            throw 'Extract the full setup ZIP first.'
        }
        & $exe $Mode $Kit
    }

    # Running the file uses the extracted kit. A pasted irm | iex has no script directory.
    if ($PSScriptRoot) {
        Start-Switchboard $PSScriptRoot
        exit $LASTEXITCODE
    }

    $ProgressPreference = 'SilentlyContinue'
    $base = 'https://github.com/yannelli/paseo-switchboard-hub/releases/latest/download'
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("switchboard-" + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    $protocol = [Net.ServicePointManager]::SecurityProtocol
    try {
        if ($PSVersionTable.PSVersion.Major -lt 6) {
            [Net.ServicePointManager]::SecurityProtocol = $protocol -bor [Net.SecurityProtocolType]::Tls12
        }
        Write-Host 'Downloading Switchboard setup...'
        $zip = Join-Path $tmp 'switchboard-setup.zip'
        $sums = Join-Path $tmp 'SHA256SUMS'
        Invoke-WebRequest "$base/SHA256SUMS" -UseBasicParsing -OutFile $sums
        $entry = @(Get-Content -LiteralPath $sums | Where-Object { $_ -match '^[0-9a-f]{64}  switchboard-setup\.zip$' })
        if ($entry.Count -ne 1) { throw 'Missing or invalid Switchboard checksum.' }

        Invoke-WebRequest "$base/switchboard-setup.zip" -UseBasicParsing -OutFile $zip
        if ((Get-FileHash -Algorithm SHA256 -LiteralPath $zip).Hash -ne $entry[0].Substring(0, 64)) {
            throw 'Switchboard checksum mismatch. Setup stopped.'
        }
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [IO.Compression.ZipFile]::ExtractToDirectory($zip, $tmp)
        $previous = $env:SWITCHBOARD_DOWNLOAD_SHA256
        try {
            $env:SWITCHBOARD_DOWNLOAD_SHA256 = $entry[0].Substring(0, 64).ToLowerInvariant()
            Start-Switchboard (Join-Path $tmp 'switchboard')
            if ($LASTEXITCODE -ne 0) { throw "Switchboard $Mode exited with code $LASTEXITCODE." }
        } finally {
            $env:SWITCHBOARD_DOWNLOAD_SHA256 = $previous
        }
    } finally {
        if ($PSVersionTable.PSVersion.Major -lt 6) {
            [Net.ServicePointManager]::SecurityProtocol = $protocol
        }
        Remove-Item -LiteralPath $tmp -Recurse -Force
    }
} @args
