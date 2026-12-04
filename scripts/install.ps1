# Installs inaba on the Windows machine you code on, from this repo's GitHub releases:
#
#   irm <your server>/install.ps1 | iex      (what the web UI's Add host shows, with the server filled in)
#   irm https://raw.githubusercontent.com/Alex4386/inaba/main/scripts/install.ps1 | iex   (asks for the server)
#
# Puts inaba.exe in $env:INABA_BIN_DIR (%LOCALAPPDATA%\Programs\inaba), adds that to your Path, signs it
# in to the server and runs it in the background with `inaba ezmode install`. Run it again to update in place.
# Piped into iex it takes its options from the environment; saved as a file, also as parameters:
#   -Server URL     the inaba-server to sign in to (or $env:INABA_SERVER)
#   -PreRelease     newest prerelease too (or $env:INABA_CHANNEL = 'pre-release')
#   -Release        published releases only, stopping if there is none (or $env:INABA_CHANNEL = 'release');
#                   otherwise the newest prerelease is taken when no release is out yet
#   -NoHttpsUpgrade stay on the http the server guessed, without trying https (or $env:INABA_NO_HTTPS_UPGRADE = '1')
# Kept to ASCII: Windows PowerShell 5.1 reads a saved script with no byte order mark as the ANSI code page.
param([string]$Server = $env:INABA_SERVER, [switch]$PreRelease, [switch]$Release, [switch]$NoHttpsUpgrade)

# inaba-server serves this script with its own address here, and a prerelease server its channel.
$defaultServer = ''
$defaultChannel = 'release'
# Set when the server only guessed the http: fetched over plain http, with no proxy it trusts saying how.
$guessedHttp = ''

# In a script block of its own, so under iex its settings do not stay in your session, and an error ends
# the install, not your PowerShell window.
& {
	Set-StrictMode -Version 3
	$ErrorActionPreference = 'Stop'
	# Invoke-WebRequest's progress bar slows Windows PowerShell's downloads many times over.
	$ProgressPreference = 'SilentlyContinue'
	# Windows PowerShell 5.1 may not offer TLS 1.2 by itself, and GitHub takes nothing older.
	[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

	$repo = 'Alex4386/inaba'
	function die([string]$message) { throw "inaba: $message" }
	function fetch([string]$url, [string]$out) { Invoke-WebRequest -UseBasicParsing -UserAgent inaba-install -Uri $url -OutFile $out }

	if (-not $Server) { $Server = $defaultServer }
	# The server guessed http: if it answers over https too, that is offered instead, yes unless told no.
	# One that does not stays on http.
	if ($guessedHttp -and -not ($NoHttpsUpgrade -or $env:INABA_NO_HTTPS_UPGRADE) -and $Server -eq $defaultServer -and $Server.StartsWith('http://')) {
		$secure = 'https://' + $Server.Substring(7)
		$answers = $true
		try { $null = Invoke-WebRequest -UseBasicParsing -UserAgent inaba-install -Uri "$secure/v1/config" -TimeoutSec 5 } catch { $answers = $false }
		if ($answers) {
			$answer = if ([Environment]::UserInteractive) { "$(Read-Host "$Server answers over HTTPS too. Use $secure? [Y/n]")" } else { 'y' }
			if ($answer -notmatch '^[nN]') { $Server = $secure }
		}
	}
	# Asked for by name: no falling back to a prerelease.
	$chosen = $PreRelease -or $Release -or [bool]$env:INABA_CHANNEL
	$channel = if ($PreRelease) { 'pre-release' } elseif ($Release) { 'release' } elseif ($env:INABA_CHANNEL) { $env:INABA_CHANNEL } else { $defaultChannel }
	if ($channel -notin 'release', 'pre-release') { die "INABA_CHANNEL is release or pre-release, not $channel" }
	$binDir = if ($env:INABA_BIN_DIR) { $env:INABA_BIN_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\inaba' }

	$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
		'AMD64' { 'amd64' }
		'ARM64' { 'arm64' }
		default { die "there is no build for $($env:PROCESSOR_ARCHITECTURE); see https://github.com/$repo/releases" }
	}

	# The newest published release (prereleases too on pre-release), as internal/selfupdate picks it; a
	# draft has no published_at. Assigned first: Windows PowerShell passes a JSON array down a pipe as one object.
	$releases = Invoke-RestMethod -UseBasicParsing -UserAgent inaba-install -Uri "https://api.github.com/repos/$repo/releases?per_page=50"
	function newest([bool]$pre) {
		$releases | Where-Object { $_.published_at -and ($pre -or -not $_.prerelease) } |
			Sort-Object published_at -Descending | ForEach-Object { $_.tag_name } | Select-Object -First 1
	}
	$tag = newest ($channel -eq 'pre-release')
	if (-not $tag -and -not $chosen) {
		$tag = newest $true
		if ($tag) { Write-Host "No release is out yet: installing the newest prerelease, $tag." }
	}
	$hint = if ($channel -ne 'pre-release' -and $chosen) { ' (only prereleases? pass -PreRelease)' } else { '' }
	if (-not $tag) { die "found no $channel on https://github.com/$repo/releases$hint" }

	$tmp = Join-Path ([IO.Path]::GetTempPath()) "inaba-install-$([guid]::NewGuid())"
	New-Item -ItemType Directory -Path $tmp | Out-Null
	try {
		$zip = "inaba_${tag}_windows_$arch.zip"
		$base = "https://github.com/$repo/releases/download/$tag"
		fetch "$base/SHA256SUMS" "$tmp\SHA256SUMS"
		$want = foreach ($line in Get-Content "$tmp\SHA256SUMS") {
			$sum, $name = -split $line
			if ($name -eq $zip -or $name -eq "*$zip") { $sum }
		}
		if (-not $want) { die "SHA256SUMS of $tag does not list $zip" }
		Write-Host "Downloading $zip"
		fetch "$base/$zip" "$tmp\$zip"
		if ((Get-FileHash -Algorithm SHA256 "$tmp\$zip").Hash -ne $want) { die "$zip does not match its SHA256SUMS entry; nothing was changed" }
		Expand-Archive -Path "$tmp\$zip" -DestinationPath $tmp

		New-Item -ItemType Directory -Force -Path $binDir | Out-Null
		$exe = Join-Path $binDir 'inaba.exe'
		$had = Test-Path $exe
		Copy-Item "$tmp\inaba_${tag}_windows_$arch\inaba.exe" "$binDir\.inaba.exe.new" -Force
		if ($had) {
			# A running host's exe cannot be replaced, only renamed: it goes aside as inaba.exe.old, which
			# inaba update clears too, and the host keeps it until it restarts.
			Remove-Item "$exe.old" -Force -ErrorAction SilentlyContinue
			Move-Item $exe "$exe.old"
		}
		Move-Item "$binDir\.inaba.exe.new" $exe
	} finally {
		Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
	}
	Write-Host "Installed inaba $tag in $binDir."

	$onPath = { param($path) @($path -split ';' | Where-Object { $_.TrimEnd('\') -eq $binDir.TrimEnd('\') }).Count -gt 0 }
	# shortcut: entries of the user Path written as %VARIABLE% are saved expanded; read and write the registry if that matters to someone.
	$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
	if (-not (& $onPath $userPath)) {
		[Environment]::SetEnvironmentVariable('Path', ((@($userPath, $binDir) | Where-Object { $_ }) -join ';'), 'User')
		Write-Host "Added $binDir to your Path; terminals opened from now on find inaba."
	}
	if (-not (& $onPath $env:Path)) { $env:Path = "$binDir;$env:Path" }

	if ($had) {
		# An update: the host, if it runs, restarts into the new build (it asks first if a turn would end).
		# shortcut: a machine installed before but never signed in is not signed in now; run the commands below then.
		& $exe restart
		if ($LASTEXITCODE) { Write-Host 'Restart it later with inaba restart. Never signed in here? inaba login --server URL, then inaba ezmode install.' }
		return
	}
	# Taken straight from GitHub, it was not told the server: it asks, when there is someone to answer.
	if (-not $Server -and [Environment]::UserInteractive) {
		$Server = "$(Read-Host 'The address you open inaba at, to sign this machine in to (Enter to skip)')".Trim()
	}
	if (-not $Server) {
		Write-Host "Next, sign it in and run it in the background:`n"
		Write-Host '    inaba login --server URL   # URL: the address you open inaba at'
		Write-Host '    inaba ezmode install'
		return
	}
	& $exe login --server $Server
	if ($LASTEXITCODE) { die 'inaba login did not sign in; run it again, then inaba ezmode install' }
	& $exe ezmode install
	if ($LASTEXITCODE) { die 'inaba ezmode install failed; start the host with inaba connect' }
}
