# Windows PackageManager compatibility probe

This small .NET console project is a **CI-only acceptance probe**, not a Field component and not a product dependency.

It deliberately runs as an unpackaged process. Package identity and token elevation are independent properties: the probe verifies that package identity is absent and reports `process_token_elevation` as `elevated`, `not_elevated` or `unknown`. It activates the Windows Runtime `PackageManager` and probes current-user queries:

- `FindPackagesForUser(String.Empty)` (unfiltered);
- `FindPackagesForUserWithPackageTypes(String.Empty, PackageTypes.Main)`;
- the family-filtered overload for the first family observed in the `PackageTypes.Main` query, when available.

The output is a bounded JSON summary containing token-elevation context, query status, package counts, HRESULTs and exception types. It does not print package names, family names, publishers, SIDs, install locations or manifest contents. It does not request elevation, query other users or change system state.

GitHub-hosted Windows runners are configured as administrators with UAC disabled. Therefore a successful hosted-runner query is **not** evidence that the same API works under a standard, non-elevated user. The token field makes the runner context visible; a separate Windows 10/11 VM or dedicated runner with a standard user is required for that acceptance gate.

A query returning `unavailable` is a useful compatibility result and does not fail the general CI matrix. It means the production adapter must remain unavailable/partial until the behavior is understood. A process unexpectedly running with package identity fails the probe because that would invalidate the test context.

Run on Windows with .NET 10 SDK:

```powershell
dotnet run --configuration Release --no-launch-profile
```

The hosted Windows CI result is only one x64/Windows Server data point. It does not replace Windows 10/11 client tests or an ARM64 test.
