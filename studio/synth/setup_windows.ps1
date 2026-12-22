param(
    [switch]$SkipSFZ,
    [switch]$CoreSFZOnly,
    [switch]$SkipModels
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $Root

$BinDir = Join-Path $Root "bin"
$SoundsDir = Join-Path $Root "sounds"
$SfzDir = Join-Path $SoundsDir "sfz"
$SfDir = Join-Path $SoundsDir "soundfonts"
$JobsDir = Join-Path $Root "jobs"
$ModelsDir = Join-Path $Root "models"
$TmpDir = Join-Path $Root "_setup_tmp"

foreach ($d in @($BinDir, $SoundsDir, $SfzDir, $SfDir, $JobsDir, $ModelsDir, $TmpDir)) {
    New-Item -ItemType Directory -Force -Path $d | Out-Null
}

function Get-GitHubReleaseAssetUrl {
    param(
        [string]$Repo,
        [string]$Pattern
    )
    $headers = @{ "User-Agent" = "VideoCreator-ABCSynth-Setup" }
    $rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers $headers
    $asset = $rel.assets | Where-Object { $_.name -match $Pattern } | Select-Object -First 1
    if (-not $asset) {
        $releases = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases?per_page=10" -Headers $headers
        foreach ($r in $releases) {
            $asset = $r.assets | Where-Object { $_.name -match $Pattern } | Select-Object -First 1
            if ($asset) { break }
        }
    }
    if (-not $asset) {
        throw "No release asset matching '$Pattern' found in $Repo"
    }
    return @{ Url = $asset.browser_download_url; Name = $asset.name }
}

Write-Host "`n=== 1. Python Virtual Environment & Packages ===" -ForegroundColor Cyan
$VenvDir = Join-Path $Root ".venv"
$VenvPython = Join-Path $VenvDir "Scripts\python.exe"
if (-not (Test-Path $VenvPython)) {
    python -m venv $VenvDir
}
& $VenvPython -m pip install --upgrade pip
& $VenvPython -m pip install -r (Join-Path $Root "requirements.txt")

Write-Host "`n=== 2. Portable Windows Binaries (./bin) ===" -ForegroundColor Cyan

# 2a. sfizz_render.exe (+ companion DLLs)
$sfizzExe = Join-Path $BinDir "sfizz_render.exe"
if (-not (Test-Path $sfizzExe)) {
    Write-Host "Fetching latest sfizz Windows x64 release..."
    $asset = Get-GitHubReleaseAssetUrl -Repo "sfztools/sfizz" -Pattern "win64.*\.zip$|windows.*x64.*\.zip$|win64.*\.7z$"
    if ($asset.Name -notmatch "\.zip$") {
        # Search for any .zip asset in recent releases
        $headers = @{ "User-Agent" = "VideoCreator-ABCSynth-Setup" }
        $releases = Invoke-RestMethod -Uri "https://api.github.com/repos/sfztools/sfizz/releases?per_page=10" -Headers $headers
        foreach ($r in $releases) {
            $a = $r.assets | Where-Object { $_.name -match "(win64|windows).*\.zip$" } | Select-Object -First 1
            if ($a) { $asset = @{ Url = $a.browser_download_url; Name = $a.name }; break }
        }
    }
    $zipPath = Join-Path $TmpDir $asset.Name
    $extractDir = Join-Path $TmpDir "sfizz"
    Invoke-WebRequest -Uri $asset.Url -OutFile $zipPath -UseBasicParsing
    if (Test-Path $extractDir) { Remove-Item -Recurse -Force $extractDir }
    Expand-Archive -Path $zipPath -DestinationPath $extractDir -Force
    $foundExe = Get-ChildItem -Path $extractDir -Recurse -Filter "sfizz_render.exe" | Select-Object -First 1
    if (-not $foundExe) { throw "sfizz_render.exe not found inside $($asset.Name)" }
    Copy-Item -Path (Join-Path $foundExe.DirectoryName "*") -Destination $BinDir -Force -ErrorAction SilentlyContinue
    # Also copy any DLLs from sibling bin/ directories
    Get-ChildItem -Path $extractDir -Recurse -Filter "*.dll" | ForEach-Object {
        Copy-Item -Path $_.FullName -Destination $BinDir -Force
    }
    Write-Host "Installed sfizz_render.exe into $BinDir"
} else {
    Write-Host "sfizz_render.exe already present."
}

# 2b. fluidsynth.exe (+ ALL DLLs)
$fluidExe = Join-Path $BinDir "fluidsynth.exe"
if (-not (Test-Path $fluidExe)) {
    Write-Host "Fetching latest FluidSynth Windows x64 release..."
    $asset = Get-GitHubReleaseAssetUrl -Repo "FluidSynth/fluidsynth" -Pattern "win10-x64.*\.zip$|win64.*\.zip$|windows.*x64.*\.zip$"
    $zipPath = Join-Path $TmpDir $asset.Name
    $extractDir = Join-Path $TmpDir "fluidsynth"
    Invoke-WebRequest -Uri $asset.Url -OutFile $zipPath -UseBasicParsing
    if (Test-Path $extractDir) { Remove-Item -Recurse -Force $extractDir }
    Expand-Archive -Path $zipPath -DestinationPath $extractDir -Force
    $foundExe = Get-ChildItem -Path $extractDir -Recurse -Filter "fluidsynth.exe" | Select-Object -First 1
    if (-not $foundExe) { throw "fluidsynth.exe not found inside $($asset.Name)" }
    Get-ChildItem -Path $foundExe.DirectoryName -File | ForEach-Object {
        Copy-Item -Path $_.FullName -Destination $BinDir -Force
    }
    Write-Host "Installed fluidsynth.exe + DLLs into $BinDir"
} else {
    Write-Host "fluidsynth.exe already present."
}

# 2c. abc2midi.exe
$abcExe = Join-Path $BinDir "abc2midi.exe"
if (-not (Test-Path $abcExe)) {
    Write-Host "Fetching Windows abcMIDI (abc2midi.exe)..."
    $downloaded = $false
    foreach ($candidateUrl in @(
        "https://ifdo.ca/~seymour/runabc/abcmidiExecutablesMsys2.zip",
        "https://ifdo.ca/~seymour/runabc/abcMIDI_win64.zip"
    )) {
        try {
            $zipPath = Join-Path $TmpDir "abcmidi.zip"
            $extractDir = Join-Path $TmpDir "abcmidi"
            Invoke-WebRequest -Uri $candidateUrl -OutFile $zipPath -UseBasicParsing
            if (Test-Path $extractDir) { Remove-Item -Recurse -Force $extractDir }
            Expand-Archive -Path $zipPath -DestinationPath $extractDir -Force
            $foundExe = Get-ChildItem -Path $extractDir -Recurse -Filter "abc2midi.exe" | Select-Object -First 1
            if ($foundExe) {
                Copy-Item -Path $foundExe.FullName -Destination $abcExe -Force
                Get-ChildItem -Path $foundExe.DirectoryName -Filter "*.dll" | ForEach-Object {
                    Copy-Item -Path $_.FullName -Destination $BinDir -Force
                }
                $downloaded = $true
                Write-Host "Installed abc2midi.exe from $candidateUrl"
                break
            }
        } catch {
            Write-Warning "abcMIDI candidate $candidateUrl failed: $_"
        }
    }

    if (-not $downloaded) {
        $page = Invoke-WebRequest -Uri "https://ifdo.ca/~seymour/runabc/" -UseBasicParsing
        $match = [regex]::Match($page.Content, 'href=["'']([^"'']*abcmidi[^"'']*\.zip)["'']', 'IgnoreCase')
        if (-not $match.Success) { throw "Could not find Windows abcMIDI zip on https://ifdo.ca/~seymour/runabc/" }
        $relUrl = $match.Groups[1].Value
        if ($relUrl -notmatch "^https?://") {
            $relUrl = "https://ifdo.ca/~seymour/runabc/" + $relUrl.TrimStart("./")
        }
        $zipPath = Join-Path $TmpDir "abcmidi_fallback.zip"
        $extractDir = Join-Path $TmpDir "abcmidi_fallback"
        Invoke-WebRequest -Uri $relUrl -OutFile $zipPath -UseBasicParsing
        if (Test-Path $extractDir) { Remove-Item -Recurse -Force $extractDir }
        Expand-Archive -Path $zipPath -DestinationPath $extractDir -Force
        $foundExe = Get-ChildItem -Path $extractDir -Recurse -Filter "abc2midi.exe" | Select-Object -First 1
        if (-not $foundExe) { throw "abc2midi.exe not found inside $relUrl" }
        Copy-Item -Path $foundExe.FullName -Destination $abcExe -Force
        Write-Host "Installed abc2midi.exe from $relUrl"
    }
} else {
    Write-Host "abc2midi.exe already present."
}

Write-Host "`n=== 3. Fallback SoundFonts (./sounds/soundfonts) ===" -ForegroundColor Cyan
$msSf3 = Join-Path $SfDir "MuseScore_General.sf3"
if (-not (Test-Path $msSf3)) {
    Write-Host "Downloading MuseScore_General.sf3 (~38 MB)..."
    Invoke-WebRequest -Uri "https://ftp.osuosl.org/pub/musescore/soundfont/MuseScore_General/MuseScore_General.sf3" -OutFile $msSf3 -UseBasicParsing
    Write-Host "Downloaded MuseScore_General.sf3"
} else {
    Write-Host "MuseScore_General.sf3 already present."
}

$guSf2 = Join-Path $SfDir "GeneralUser-GS.sf2"
if (-not (Test-Path $guSf2)) {
    try {
        Write-Host "Checking GeneralUser-GS v2 download..."
        $guPage = Invoke-WebRequest -Uri "https://schristiancollins.com/generaluser.php" -UseBasicParsing -TimeoutSec 15
        $guMatch = [regex]::Match($guPage.Content, 'href=["'']([^"'']*GeneralUser[^"'']*\.zip)["'']', 'IgnoreCase')
        if ($guMatch.Success) {
            $guUrl = $guMatch.Groups[1].Value
            if ($guUrl -notmatch "^https?://") {
                $guUrl = "https://schristiancollins.com/" + $guUrl.TrimStart("./")
            }
            $guZip = Join-Path $TmpDir "generaluser.zip"
            $guExt = Join-Path $TmpDir "generaluser"
            Invoke-WebRequest -Uri $guUrl -OutFile $guZip -UseBasicParsing
            if (Test-Path $guExt) { Remove-Item -Recurse -Force $guExt }
            Expand-Archive -Path $guZip -DestinationPath $guExt -Force
            $foundSf2 = Get-ChildItem -Path $guExt -Recurse -Filter "*.sf2" | Select-Object -First 1
            if ($foundSf2) {
                Copy-Item -Path $foundSf2.FullName -Destination $guSf2 -Force
                Write-Host "Installed GeneralUser-GS.sf2"
            }
        }
    } catch {
        Write-Host "GeneralUser-GS auto-download skipped ($($_.Exception.Message)); MuseScore_General.sf3 is installed as fallback."
    }
}

if (-not $SkipSFZ) {
    Write-Host "`n=== 4. Cloning Hero CC0 / Open-Source SFZ Libraries (./sounds/sfz) ===" -ForegroundColor Cyan
    $repos = @(
        @{ Name = "jRhodes3d"; Url = "https://github.com/sfzinstruments/jlearman.jRhodes3d.git" },
        @{ Name = "SalamanderGrandPiano"; Url = "https://github.com/sfzinstruments/SalamanderGrandPiano.git" },
        @{ Name = "sneakybass"; Url = "https://github.com/sfzinstruments/karoryfer.sneakybass.git" },
        @{ Name = "black-and-green-guitars"; Url = "https://github.com/sfzinstruments/karoryfer.black-and-green-guitars.git" }
    )
    if (-not $CoreSFZOnly) {
        $repos += @(
            @{ Name = "weresax"; Url = "https://github.com/sfzinstruments/karoryfer.weresax.git" },
            @{ Name = "virtuosity_drums"; Url = "https://github.com/sfzinstruments/virtuosity_drums.git" },
            @{ Name = "vsco2-ce"; Url = "https://github.com/sgossner/VSCO-2-CE.git" }
        )
    }
    foreach ($r in $repos) {
        $dest = Join-Path $SfzDir $r.Name
        if (-not (Test-Path $dest)) {
            Write-Host "Cloning $($r.Name) from $($r.Url)..."
            git clone -c core.autocrlf=false --depth 1 $r.Url $dest
        } else {
            Write-Host "$($r.Name) already present."
        }
        # Protect binary audio samples against upstream .gitattributes (* text eol=crlf) corruption on Windows
        $infoDir = Join-Path $dest ".git\info"
        if (Test-Path $infoDir) {
            git -C $dest config core.autocrlf false
            $attrFile = Join-Path $infoDir "attributes"
            $wantAttr = "*.wav binary -text -eol`n*.flac binary -text -eol`n*.ogg binary -text -eol"
            if (-not (Test-Path $attrFile) -or ((Get-Content $attrFile -Raw -ErrorAction SilentlyContinue) -notmatch "\*\.wav binary")) {
                Set-Content -Path $attrFile -Value $wantAttr -Encoding Ascii
                $ga = Join-Path $dest ".gitattributes"
                if ((Test-Path $ga) -and ((Get-Content $ga -Raw -ErrorAction SilentlyContinue) -match "eol=crlf")) {
                    Write-Host "  Restoring clean binary audio samples in $($r.Name)..."
                    git -C $dest rm --cached -q -r .
                    git -C $dest reset --hard HEAD | Out-Null
                }
            }
        }
    }

    $VscoDir = Join-Path $SfzDir "vsco2-ce"
    if (Test-Path $VscoDir) {
        Write-Host "Generating SFZ definitions for vsco2-ce..."
        & $VenvPython (Join-Path $Root "tools\generate_vsco_sfz.py") --root $VscoDir
    }
}

if (-not $SkipModels) {
    Write-Host "`n=== 5. Pre-fetching ONNX Audio-to-MIDI & 4-Stem Models (./models) ===" -ForegroundColor Cyan
    try {
        & $VenvPython -c "import sys; sys.path.insert(0, r'$Root'); from backend.model_manager import ensure_basic_pitch_model, ensure_demucs_prewarmed; p = ensure_basic_pitch_model(print); print('Basic Pitch ONNX ready:', p); ok = ensure_demucs_prewarmed(print); print('Demucs ONNX prewarmed:', ok)"
    } catch {
        Write-Warning "ONNX model pre-fetch skipped ($($_.Exception.Message)); models will auto-download lazily on first transcription."
    }
}

if (Test-Path $TmpDir) {
    Remove-Item -Recurse -Force $TmpDir -ErrorAction SilentlyContinue
}

Write-Host "`n=== Setup Verification ===" -ForegroundColor Green
Get-ChildItem $BinDir -Filter "*.exe" | ForEach-Object { Write-Host "  BIN: $($_.Name)" }
Get-ChildItem $SfDir | ForEach-Object { Write-Host "  SF2/SF3: $($_.Name) ($([math]::Round($_.Length/1MB, 1)) MB)" }
Get-ChildItem $SfzDir -Directory | ForEach-Object {
    $cnt = (Get-ChildItem $_.FullName -Recurse -Filter "*.sfz").Count
    Write-Host "  SFZ: $($_.Name) ($cnt .sfz files)"
}
