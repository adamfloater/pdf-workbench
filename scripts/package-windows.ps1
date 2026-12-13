#Requires -Version 5.1
<#
.SYNOPSIS
    Builds and packages the portable Windows 64-bit PDF Workbench folder.

.DESCRIPTION
    Runs exactly six steps, in order:

      1. Build PDFWorkbench/PDFWorkbench.exe with -ldflags "-H=windowsgui".
      2. Download the pinned qpdf 12.4.2 mingw64 archive and copy bin/*.exe
         and bin/*.dll into PDFWorkbench/bin/.
      3. Download gs10080w64.exe and extract bin/gswin64c.exe and
         bin/gsdll64.dll with 7z into PDFWorkbench/bin/.
      4. Copy the licences into PDFWorkbench/LICENSES/.
      5. Run PDFWorkbench.exe --self-check and fail unless it exits 0.
      6. Zip PDFWorkbench/ into dist/PDFWorkbench-win64.zip.

    Requires Go on PATH, 7-Zip (7z.exe on PATH) and network access to
    github.com. The archive is a portable folder: no installer, no admin
    rights and no pre-installed runtime.

.PARAMETER RepoRoot
    Repository root. Defaults to the parent of the folder holding this script.

.EXAMPLE
    ./scripts/package-windows.ps1

.EXAMPLE
    ./scripts/package-windows.ps1 -RepoRoot C:\src\pdf-workbench
#>

[CmdletBinding()]
param(
    [string]$RepoRoot
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

if (-not $RepoRoot) {
    $RepoRoot = Split-Path -Parent $PSScriptRoot
}
$Root = (Resolve-Path -LiteralPath $RepoRoot).Path

$StageDir    = Join-Path $Root "PDFWorkbench"
$DistDir     = Join-Path $Root "dist"
$BinDir      = Join-Path $StageDir "bin"
$LicensesDir = Join-Path $StageDir "LICENSES"
$WorkDir     = Join-Path $env:TEMP ("pdfworkbench-pack-" + [guid]::NewGuid().ToString("N"))

$QpdfVersion = "12.4.2"
$QpdfUrl = "https://github.com/qpdf/qpdf/releases/download/v$QpdfVersion/qpdf-$QpdfVersion-mingw64.zip"
$GsUrl   = "https://github.com/ArtifexSoftware/ghostpdl-downloads/releases/download/gs10080/gs10080w64.exe"

function Write-Step {
    param([string]$Message)
    Write-Host ""
    Write-Host $Message -ForegroundColor Cyan
}

function Invoke-Download {
    param(
        [string]$Url,
        [string]$Destination
    )
    Write-Host "  downloading $Url"
    Invoke-WebRequest -Uri $Url -OutFile $Destination
}

try {
    if (-not (Get-Command -Name "7z.exe" -ErrorAction SilentlyContinue)) {
        throw "7-Zip (7z.exe) is required but was not found on PATH"
    }

    # 1/6 - build the windowed launcher.
    Write-Step "1/6 Building PDFWorkbench/PDFWorkbench.exe"
    New-Item -ItemType Directory -Force -Path $StageDir, $BinDir, $LicensesDir, $DistDir, $WorkDir | Out-Null
    Push-Location $Root
    try {
        $env:GOOS = "windows"
        $env:GOARCH = "amd64"
        $env:CGO_ENABLED = "0"
        go build -o (Join-Path $StageDir "PDFWorkbench.exe") -ldflags "-H=windowsgui" ./cmd/pdfworkbench
    }
    finally {
        Remove-Item -Path Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
        Pop-Location
    }
    if (-not (Test-Path -LiteralPath (Join-Path $StageDir "PDFWorkbench.exe"))) {
        throw "Build did not produce PDFWorkbench/PDFWorkbench.exe"
    }

    # 2/6 - pinned qpdf, only its executables and DLLs.
    Write-Step "2/6 Installing qpdf $QpdfVersion"
    $qpdfZip = Join-Path $WorkDir "qpdf-$QpdfVersion-mingw64.zip"
    Invoke-Download -Url $QpdfUrl -Destination $qpdfZip
    $qpdfExtract = Join-Path $WorkDir "qpdf"
    Expand-Archive -LiteralPath $qpdfZip -DestinationPath $qpdfExtract -Force
    $qpdfRoot = Get-ChildItem -LiteralPath $qpdfExtract -Directory |
        Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName "bin\qpdf.exe") } |
        Select-Object -First 1
    if (-not $qpdfRoot) {
        throw "qpdf archive does not contain bin/qpdf.exe"
    }
    Copy-Item -Path (Join-Path $qpdfRoot.FullName "bin\*.exe") -Destination $BinDir -Force
    Copy-Item -Path (Join-Path $qpdfRoot.FullName "bin\*.dll") -Destination $BinDir -Force

    # 3/6 - pinned Ghostscript, only the console executable and its DLL.
    Write-Step "3/6 Installing Ghostscript 10.08.0"
    $gsInstaller = Join-Path $WorkDir "gs10080w64.exe"
    Invoke-Download -Url $GsUrl -Destination $gsInstaller
    $gsExtract = Join-Path $WorkDir "gs"
    New-Item -ItemType Directory -Force -Path $gsExtract | Out-Null
    & 7z x $gsInstaller "-o$gsExtract" -y | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "7z failed to extract gs10080w64.exe (exit code $LASTEXITCODE)"
    }
    foreach ($name in @("gswin64c.exe", "gsdll64.dll")) {
        $direct = Join-Path $gsExtract "bin\$name"
        if (Test-Path -LiteralPath $direct) {
            $source = $direct
        }
        else {
            $found = Get-ChildItem -LiteralPath $gsExtract -Recurse -File -Filter $name | Select-Object -First 1
            if ($null -ne $found) {
                $source = $found.FullName
            }
            else {
                $source = $null
            }
        }
        if (-not $source) {
            throw "Ghostscript archive does not contain $name"
        }
        Copy-Item -LiteralPath $source -Destination (Join-Path $BinDir $name) -Force
    }

    # 4/6 - licences: AGPL-3.0 for the project and Ghostscript, Apache-2.0 for
    # qpdf and PDF.js. The qpdf archive ships binaries only, so the Apache-2.0
    # text is embedded here from the canonical source.
    Write-Step "4/6 Copying licences into PDFWorkbench/LICENSES/"
    Copy-Item -LiteralPath (Join-Path $Root "LICENSE") -Destination (Join-Path $LicensesDir "PDFWorkbench-AGPL-3.0.txt") -Force

    $pdfJsLicense = Join-Path $Root "internal/server/web/vendor/pdfjs/LICENSE"
    if (Test-Path -LiteralPath $pdfJsLicense) {
        Copy-Item -LiteralPath $pdfJsLicense -Destination (Join-Path $LicensesDir "PDF.js-Apache-2.0.txt") -Force
    }
    else {
        $pdfJsNote = @'
PDF.js (pdfjs-dist) is distributed under the Apache License, Version 2.0.
The vendored copy at internal/server/web/vendor/pdfjs/ ships no LICENSE file,
so this note records the obligation; the full text is at
https://www.apache.org/licenses/LICENSE-2.0.txt
'@
        Set-Content -LiteralPath (Join-Path $LicensesDir "PDF.js-Apache-2.0.txt") -Value $pdfJsNote -Encoding UTF8
    }

    $Apache2Header = @'
qpdf 12.4.2 - Apache License 2.0
===============================

qpdf is Copyright (C) 2002-2026 Jay Berkenbilt and is licensed under the
Apache License, Version 2.0. The full text follows.

'@
    $Apache2Text = @'

                                 Apache License
                           Version 2.0, January 2004
                        http://www.apache.org/licenses/

   TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION

   1. Definitions.

      "License" shall mean the terms and conditions for use, reproduction,
      and distribution as defined by Sections 1 through 9 of this document.

      "Licensor" shall mean the copyright owner or entity authorized by
      the copyright owner that is granting the License.

      "Legal Entity" shall mean the union of the acting entity and all
      other entities that control, are controlled by, or are under common
      control with that entity. For the purposes of this definition,
      "control" means (i) the power, direct or indirect, to cause the
      direction or management of such entity, whether by contract or
      otherwise, or (ii) ownership of fifty percent (50%) or more of the
      outstanding shares, or (iii) beneficial ownership of such entity.

      "You" (or "Your") shall mean an individual or Legal Entity
      exercising permissions granted by this License.

      "Source" form shall mean the preferred form for making modifications,
      including but not limited to software source code, documentation
      source, and configuration files.

      "Object" form shall mean any form resulting from mechanical
      transformation or translation of a Source form, including but
      not limited to compiled object code, generated documentation,
      and conversions to other media types.

      "Work" shall mean the work of authorship, whether in Source or
      Object form, made available under the License, as indicated by a
      copyright notice that is included in or attached to the work
      (an example is provided in the Appendix below).

      "Derivative Works" shall mean any work, whether in Source or Object
      form, that is based on (or derived from) the Work and for which the
      editorial revisions, annotations, elaborations, or other modifications
      represent, as a whole, an original work of authorship. For the purposes
      of this License, Derivative Works shall not include works that remain
      separable from, or merely link (or bind by name) to the interfaces of,
      the Work and Derivative Works thereof.

      "Contribution" shall mean any work of authorship, including
      the original version of the Work and any modifications or additions
      to that Work or Derivative Works thereof, that is intentionally
      submitted to Licensor for inclusion in the Work by the copyright owner
      or by an individual or Legal Entity authorized to submit on behalf of
      the copyright owner. For the purposes of this definition, "submitted"
      means any form of electronic, verbal, or written communication sent
      to the Licensor or its representatives, including but not limited to
      communication on electronic mailing lists, source code control systems,
      and issue tracking systems that are managed by, or on behalf of, the
      Licensor for the purpose of discussing and improving the Work, but
      excluding communication that is conspicuously marked or otherwise
      designated in writing by the copyright owner as "Not a Contribution."

      "Contributor" shall mean Licensor and any individual or Legal Entity
      on behalf of whom a Contribution has been received by Licensor and
      subsequently incorporated within the Work.

   2. Grant of Copyright License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      copyright license to reproduce, prepare Derivative Works of,
      publicly display, publicly perform, sublicense, and distribute the
      Work and such Derivative Works in Source or Object form.

   3. Grant of Patent License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      (except as stated in this section) patent license to make, have made,
      use, offer to sell, sell, import, and otherwise transfer the Work,
      where such license applies only to those patent claims licensable
      by such Contributor that are necessarily infringed by their
      Contribution(s) alone or by combination of their Contribution(s)
      with the Work to which such Contribution(s) was submitted. If You
      institute patent litigation against any entity (including a
      cross-claim or counterclaim in a lawsuit) alleging that the Work
      or a Contribution incorporated within the Work constitutes direct
      or contributory patent infringement, then any patent licenses
      granted to You under this License for that Work shall terminate
      as of the date such litigation is filed.

   4. Redistribution. You may reproduce and distribute copies of the
      Work or Derivative Works thereof in any medium, with or without
      modifications, and in Source or Object form, provided that You
      meet the following conditions:

      (a) You must give any other recipients of the Work or
          Derivative Works a copy of this License; and

      (b) You must cause any modified files to carry prominent notices
          stating that You changed the files; and

      (c) You must retain, in the Source form of any Derivative Works
          that You distribute, all copyright, patent, trademark, and
          attribution notices from the Source form of the Work,
          excluding those notices that do not pertain to any part of
          the Derivative Works; and

      (d) If the Work includes a "NOTICE" text file as part of its
          distribution, then any Derivative Works that You distribute must
          include a readable copy of the attribution notices contained
          within such NOTICE file, excluding those notices that do not
          pertain to any part of the Derivative Works, in at least one
          of the following places: within a NOTICE text file distributed
          as part of the Derivative Works; within the Source form or
          documentation, if provided along with the Derivative Works; or,
          within a display generated by the Derivative Works, if and
          wherever such third-party notices normally appear. The contents
          of the NOTICE file are for informational purposes only and
          do not modify the License. You may add Your own attribution
          notices within Derivative Works that You distribute, alongside
          or as an addendum to the NOTICE text from the Work, provided
          that such additional attribution notices cannot be construed
          as modifying the License.

      You may add Your own copyright statement to Your modifications and
      may provide additional or different license terms and conditions
      for use, reproduction, or distribution of Your modifications, or
      for any such Derivative Works as a whole, provided Your use,
      reproduction, and distribution of the Work otherwise complies with
      the conditions stated in this License.

   5. Submission of Contributions. Unless You explicitly state otherwise,
      any Contribution intentionally submitted for inclusion in the Work
      by You to the Licensor shall be under the terms and conditions of
      this License, without any additional terms or conditions.
      Notwithstanding the above, nothing herein shall supersede or modify
      the terms of any separate license agreement you may have executed
      with Licensor regarding such Contributions.

   6. Trademarks. This License does not grant permission to use the trade
      names, trademarks, service marks, or product names of the Licensor,
      except as required for reasonable and customary use in describing the
      origin of the Work and reproducing the content of the NOTICE file.

   7. Disclaimer of Warranty. Unless required by applicable law or
      agreed to in writing, Licensor provides the Work (and each
      Contributor provides its Contributions) on an "AS IS" BASIS,
      WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or
      implied, including, without limitation, any warranties or conditions
      of TITLE, NON-INFRINGEMENT, MERCHANTABILITY, or FITNESS FOR A
      PARTICULAR PURPOSE. You are solely responsible for determining the
      appropriateness of using or redistributing the Work and assume any
      risks associated with Your exercise of permissions under this License.

   8. Limitation of Liability. In no event and under no legal theory,
      whether in tort (including negligence), contract, or otherwise,
      unless required by applicable law (such as deliberate and grossly
      negligent acts) or agreed to in writing, shall any Contributor be
      liable to You for damages, including any direct, indirect, special,
      incidental, or consequential damages of any character arising as a
      result of this License or out of the use or inability to use the
      Work (including but not limited to damages for loss of goodwill,
      work stoppage, computer failure or malfunction, or any and all
      other commercial damages or losses), even if such Contributor
      has been advised of the possibility of such damages.

   9. Accepting Warranty or Additional Liability. While redistributing
      the Work or Derivative Works thereof, You may choose to offer,
      and charge a fee for, acceptance of support, warranty, indemnity,
      or other liability obligations and/or rights consistent with this
      License. However, in accepting such obligations, You may act only
      on Your own behalf and on Your sole responsibility, not on behalf
      of any other Contributor, and only if You agree to indemnify,
      defend, and hold each Contributor harmless for any liability
      incurred by, or claims asserted against, such Contributor by reason
      of your accepting any such warranty or additional liability.

   END OF TERMS AND CONDITIONS

   APPENDIX: How to apply the Apache License to your work.

      To apply the Apache License to your work, attach the following
      boilerplate notice, with the fields enclosed by brackets "[]"
      replaced with your own identifying information. (Don't include
      the brackets!)  The text should be enclosed in the appropriate
      comment syntax for the file format. We also recommend that a
      file or class name and description of purpose be included on the
      same "printed page" as the copyright notice for easier
      identification within third-party archives.

   Copyright [yyyy] [name of copyright owner]

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
'@
    Set-Content -LiteralPath (Join-Path $LicensesDir "qpdf-Apache-2.0.txt") `
        -Value ($Apache2Header + "`r`n" + $Apache2Text) -Encoding UTF8

    # 5/6 - the packaged build must find its own engines and pass the check.
    Write-Step "5/6 Running PDFWorkbench.exe --self-check"
    $app = Join-Path $StageDir "PDFWorkbench.exe"
    & $app --self-check
    if ($LASTEXITCODE -ne 0) {
        throw "PDFWorkbench.exe --self-check failed with exit code $LASTEXITCODE"
    }

    # 6/6 - ship the folder, not the loose files.
    Write-Step "6/6 Zipping PDFWorkbench/ into dist/"
    $zipPath = Join-Path $DistDir "PDFWorkbench-win64.zip"
    if (Test-Path -LiteralPath $zipPath) {
        Remove-Item -LiteralPath $zipPath -Force
    }
    Compress-Archive -Path $StageDir -DestinationPath $zipPath -CompressionLevel Optimal
    if (-not (Test-Path -LiteralPath $zipPath)) {
        throw "Zip was not created at $zipPath"
    }

    Write-Step "Done"
    Write-Host "  $zipPath"
    Write-Host "  (stage folder kept at $StageDir for inspection)"
}
finally {
    if (Test-Path -LiteralPath $WorkDir) {
        Remove-Item -LiteralPath $WorkDir -Recurse -Force
    }
}