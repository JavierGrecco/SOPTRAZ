# SOPTRAZ WinPE startup console

**Status:** first native rescue-console entry point and ISO build script in the working branch. The script has not yet been executed on a Windows technician PC with ADK or boot-tested on hardware.

## Startup path

The customized WinPE image stores the native SOPTRAZ CLI at:

    X:\SOPTRAZ\soptraz.exe

The WinPE Windows\System32\startnet.cmd calls wpeinit and then starts:

    X:\SOPTRAZ\soptraz.exe rescue-console

This intentionally uses the built-in command console and Go CLI. Wails/WebView2 is not required inside WinPE.

## Build an ISO locally

Install the Windows ADK Deployment Tools and the matching WinPE add-on from Microsoft on the technician PC. The repository does not redistribute boot.wim, ADK or WinPE files.

Run PowerShell as Administrator and supply the architecture-matched SOPTRAZ executable and its expected SHA-256. Example:

    .\scripts\winpe\build-soptraz-winpe.ps1 -Architecture amd64 -SoptrazExe C:\SOPTRAZ\dist\soptraz.exe -ExpectedSha256 <64-hex-SHA256> -WorkDirectory C:\SOPTRAZ-WinPE-amd64 -OutputIso C:\SOPTRAZ\soptraz-winpe-amd64.iso

The script checks the installed ADK/WinPE paths, executable hash and PE machine architecture, builds a fresh working directory with copype, mounts boot.wim, injects the CLI at the WinPE image root as `SOPTRAZ\\soptraz.exe` (matching `%SystemDrive%\\SOPTRAZ\\soptraz.exe` in Startnet.cmd), verifies the copied hash, commits the WIM and asks MakeWinPEMedia to produce an ISO. It never deletes an existing working directory, overwrites an existing ISO or invokes MakeWinPEMedia /UFD. It does not format or write a USB device.

A SHA-256 supplied by the operator detects accidental mismatch or corruption; it is not a substitute for a release signature or verified release provenance. The generated ISO hash is printed for independent recording.

## Console workflow

1. Inventory physical disks using their pseudonymized SHA-256 identity.
2. Discover installed Windows instances on accessible volumes.
3. Build a unified Field Rescue case for one selected physical disk. The command re-enumerates and validates the exact identity before partition inspection; it joins UEFI, EFI/BCD, Windows offline and bounded NTFS evidence.
4. Analyze System.evtx or Application.evtx for an explicitly selected Windows instance. The original EVTX is not modified; the native query reads the verified private staging copy.
5. Verify an entire SOPTRAZ migration bundle and display its per-artifact restore plan. This reopens the manifest and verifies every file hash; it does not copy or execute anything.
6. Restore one explicitly selected INF from a verified driver bundle using the existing offline DISM path. The menu requires the technician to type exactly RESTAURAR INF; the downstream command independently validates the bundle, selected installation, package path and scope.

The console only orchestrates existing command handlers. It does not access raw disks itself, invent temporary disk-number selections, or bypass native identity checks.

## Deliberate limits

- This is a text-mode console, not the final Desktop user experience.
- The migration plan verifies and classifies artifacts only. It does not repair EFI/BCD, modify partitions, reformat disks, install an operating system, restore user profiles or applications, execute OEM installers, restore a full migration bundle, or start a powered-off PC.
- It does not execute external Tool Packs or ddrescue.
- An EVTX staging copy writes to a temporary logical volume different from the source volume; a different Volume GUID does not prove a different physical disk.
- The selected driver INF is a single explicit mutation; a successful DISM request does not prove the device works on the next boot.
- WinPE wired networking is initialized by wpeinit. Generic Wi-Fi is not assumed to work in WinPE.
- The WinPE binary and startnet.cmd are injected into boot.wim. The image builder itself remains to be executed and boot-validated on real WinPE media before technician use.

## Media build gate

The repository has the separate Rescue Media manifest contract R2a and a proposed TUF target binding design R2b. R2b remains blocked until M1.4 / Issue #5 is accepted. The current catalog does not authorize ISO download, executable upstream verification, redistribution, image import, USB writing or partitioning. This SOPTRAZ WinPE build is a separate locally generated Microsoft ADK image; any third-party rescue ISO/tool packs still remain behind the R2b trust gate.
