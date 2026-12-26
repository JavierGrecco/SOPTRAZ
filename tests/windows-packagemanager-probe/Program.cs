using System.Runtime.InteropServices;
using System.Text.Json;
using Windows.ApplicationModel;
using Windows.Management.Deployment;

internal static class Program
{
    private const int AppModelErrorNoPackage = 15700;
    private const int MaxPackagesToEnumerate = 4096;
    private const uint TokenQuery = 0x0008;
    private const int TokenElevationInformation = 20;

    [StructLayout(LayoutKind.Sequential)]
    private struct TokenElevation
    {
        public uint TokenIsElevated;
    }

    [DllImport("kernel32.dll", ExactSpelling = true)]
    private static extern int GetCurrentPackageFullName(ref uint packageFullNameLength, IntPtr packageFullName);

    [DllImport("kernel32.dll", ExactSpelling = true)]
    private static extern IntPtr GetCurrentProcess();

    [DllImport("advapi32.dll", SetLastError = true)]
    private static extern bool OpenProcessToken(IntPtr processHandle, uint desiredAccess, out IntPtr tokenHandle);

    [DllImport("advapi32.dll", SetLastError = true)]
    private static extern bool GetTokenInformation(
        IntPtr tokenHandle,
        int tokenInformationClass,
        out TokenElevation tokenInformation,
        uint tokenInformationLength,
        out uint returnLength);

    [DllImport("kernel32.dll", ExactSpelling = true, SetLastError = true)]
    private static extern bool CloseHandle(IntPtr handle);

    private static int Main()
    {
        uint packageNameLength = 0;
        int identityResult = GetCurrentPackageFullName(ref packageNameLength, IntPtr.Zero);
        if (identityResult != AppModelErrorNoPackage)
        {
            WriteReport(
                "invalid_execution_context",
                "not_checked",
                [
                    new QueryResult(
                        "package_identity",
                        "present_or_unexpected",
                        null,
                        false,
                        FormatHResult(identityResult),
                        null)
                ]);
            return 2;
        }

        PackageManager manager;
        try
        {
            manager = new PackageManager();
        }
        catch (Exception exception)
        {
            WriteReport(
                "package_manager_unavailable",
                "absent",
                [
                    new QueryResult(
                        "package_manager_activation",
                        "unavailable",
                        null,
                        false,
                        FormatHResult(exception.HResult),
                        exception.GetType().Name)
                ]);
            return 0;
        }

        var queries = new List<QueryResult>();
        queries.Add(Probe(
            "current_user_all_types",
            () => manager.FindPackagesForUser(string.Empty),
            out _));

        var mainPackages = Probe(
            "current_user_main_packages",
            () => manager.FindPackagesForUserWithPackageTypes(string.Empty, PackageTypes.Main),
            out string? firstMainFamilyName);
        queries.Add(mainPackages);

        if (!string.IsNullOrWhiteSpace(firstMainFamilyName))
        {
            string familyName = firstMainFamilyName;
            queries.Add(Probe(
                "current_user_first_main_family_main",
                () => manager.FindPackagesForUserWithPackageTypes(string.Empty, familyName, PackageTypes.Main),
                out _));
        }
        else
        {
            queries.Add(new QueryResult(
                "current_user_first_main_family_main",
                "not_tested",
                null,
                false,
                null,
                "no_family_observed_from_main_query"));
        }

        WriteReport("probe_completed", "absent", queries);
        return 0;
    }

    private static QueryResult Probe(
        string queryName,
        Func<IEnumerable<Package>> query,
        out string? firstFamilyName)
    {
        firstFamilyName = null;
        int count = 0;
        bool truncated = false;

        try
        {
            IEnumerable<Package> packages = query();
            if (packages is null)
            {
                return new QueryResult(queryName, "unavailable", null, false, null, "null_package_collection");
            }

            foreach (Package package in packages)
            {
                if (package is null || package.Id is null)
                {
                    return new QueryResult(queryName, "partial", count, false, null, "invalid_package_entry");
                }

                string family = package.Id.FamilyName;
                if (!string.IsNullOrWhiteSpace(family) &&
                    (firstFamilyName is null || string.CompareOrdinal(family, firstFamilyName) < 0))
                {
                    firstFamilyName = family;
                }

                if (count >= MaxPackagesToEnumerate)
                {
                    truncated = true;
                    break;
                }

                count++;
            }

            return new QueryResult(queryName, "ok", count, truncated, null, null);
        }
        catch (Exception exception)
        {
            return new QueryResult(
                queryName,
                count > 0 ? "partial" : "unavailable",
                count > 0 ? count : null,
                truncated,
                FormatHResult(exception.HResult),
                exception.GetType().Name);
        }
    }

    private static void WriteReport(string status, string packageIdentity, IReadOnlyList<QueryResult> queries)
    {
        var report = new ProbeReport(
            "1.0.0",
            status,
            packageIdentity,
            ReadProcessTokenElevation(),
            "current_user_only",
            "not_attempted",
            queries,
            false);

        Console.WriteLine(JsonSerializer.Serialize(
            report,
            new JsonSerializerOptions
            {
                WriteIndented = true,
                PropertyNamingPolicy = JsonNamingPolicy.SnakeCaseLower
            }));
    }

    private static string ReadProcessTokenElevation()
    {
        if (!OpenProcessToken(GetCurrentProcess(), TokenQuery, out IntPtr tokenHandle))
        {
            return "unknown";
        }

        try
        {
            uint expectedLength = (uint)Marshal.SizeOf<TokenElevation>();
            if (!GetTokenInformation(
                    tokenHandle,
                    TokenElevationInformation,
                    out TokenElevation elevation,
                    expectedLength,
                    out uint returnedLength) ||
                returnedLength < expectedLength)
            {
                return "unknown";
            }

            return elevation.TokenIsElevated == 0 ? "not_elevated" : "elevated";
        }
        finally
        {
            _ = CloseHandle(tokenHandle);
        }
    }

    private static string FormatHResult(int hresult) =>
        $"0x{unchecked((uint)hresult):X8}";

    private sealed record ProbeReport(
        string SchemaVersion,
        string Status,
        string ProcessPackageIdentity,
        string ProcessTokenElevation,
        string UserScope,
        string AllUsersQuery,
        IReadOnlyList<QueryResult> Queries,
        bool MutationsApplied);

    private sealed record QueryResult(
        string Query,
        string Status,
        int? PackageCount,
        bool Truncated,
        string? HResult,
        string? ExceptionType);
}
