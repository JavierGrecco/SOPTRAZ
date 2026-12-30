//go:build windows && amd64

// Package main is an isolated CI acceptance probe for PackageManager.
// It is not imported by Field.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/deploymenttheory/go-bindings-winrt/bindings/winrt/management/deployment"
)

const maxPackages = 4096

type queryResult struct {
	Query        string `json:"query"`
	Status       string `json:"status"`
	PackageCount *int   `json:"package_count,omitempty"`
	Truncated    bool   `json:"truncated"`
	ErrorType    string `json:"error_type,omitempty"`
}

type probeReport struct {
	SchemaVersion    string        `json:"schema_version"`
	Status           string        `json:"status"`
	Architecture     string        `json:"architecture"`
	UserScope        string        `json:"user_scope"`
	PackageTypes     string        `json:"package_types"`
	Queries          []queryResult `json:"queries"`
	MutationsApplied bool          `json:"mutations_applied"`
}

func main() {
	report := runProbe()
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		fmt.Fprintln(os.Stderr, "no se pudo serializar el resultado del probe")
		os.Exit(2)
	}
}

func runProbe() probeReport {
	report := probeReport{
		SchemaVersion:    "1.0.0",
		Status:           "probe_completed",
		Architecture:     "amd64",
		UserScope:        "current_user_only",
		PackageTypes:     "Main",
		Queries:          make([]queryResult, 0, 3),
		MutationsApplied: false,
	}

	manager, err := deployment.NewPackageManager()
	if err != nil {
		report.Status = "package_manager_unavailable"
		report.Queries = []queryResult{
			failedQuery("current_user_all_types", 0, err),
			failedQuery("current_user_main_packages", 0, err),
			notTestedQuery("current_user_first_main_family_main", "package_manager_unavailable"),
		}
		return report
	}
	defer manager.Release()

	allPackages, err := manager.FindPackagesByUserSecurityId("")
	if err != nil {
		report.Queries = append(report.Queries, failedQuery("current_user_all_types", 0, err))
	} else {
		result, _ := countPackages("current_user_all_types", allPackages, false)
		report.Queries = append(report.Queries, result)
	}

	manager2, err := manager.AsPackageManager2()
	if err != nil {
		report.Queries = append(report.Queries,
			failedQuery("current_user_main_packages", 0, err),
			notTestedQuery("current_user_first_main_family_main", "package_manager_interface_unavailable"),
		)
		return report
	}
	defer manager2.Release()

	mainPackages, err := manager2.FindPackagesByUserSecurityIdWithPackageTypes(
		"",
		deployment.PackageTypesMain,
	)
	if err != nil {
		report.Queries = append(report.Queries,
			failedQuery("current_user_main_packages", 0, err),
			notTestedQuery("current_user_first_main_family_main", "main_package_query_unavailable"),
		)
		return report
	}

	mainResult, firstFamily := countPackages("current_user_main_packages", mainPackages, true)
	report.Queries = append(report.Queries, mainResult)

	if firstFamily == "" {
		report.Queries = append(report.Queries,
			notTestedQuery("current_user_first_main_family_main", "no_main_package_family_observed"),
		)
		return report
	}

	familyPackages, err := manager2.FindPackagesByUserSecurityIdPackageFamilyNameWithPackageTypes(
		"",
		firstFamily,
		deployment.PackageTypesMain,
	)
	if err != nil {
		report.Queries = append(report.Queries,
			failedQuery("current_user_first_main_family_main", 0, err),
		)
		return report
	}
	familyResult, _ := countPackages("current_user_first_main_family_main", familyPackages, false)
	report.Queries = append(report.Queries, familyResult)
	return report
}

func countPackages(
	name string,
	packages *deployment.IIterableOfPackage,
	captureFamily bool,
) (queryResult, string) {
	if packages == nil {
		return queryResult{Query: name, Status: "unavailable"}, ""
	}
	defer packages.Release()

	iterator, err := packages.First()
	if err != nil {
		return failedQuery(name, 0, err), ""
	}
	defer iterator.Release()

	count := 0
	firstFamily := ""
	for {
		hasCurrent, hasErr := iterator.HasCurrent()
		if hasErr != nil {
			return failedQuery(name, count, hasErr), firstFamily
		}
		if !hasCurrent {
			return successfulQuery(name, count, false), firstFamily
		}
		if count >= maxPackages {
			return successfulQuery(name, count, true), firstFamily
		}

		item, currentErr := iterator.Current()
		if currentErr != nil {
			return failedQuery(name, count, currentErr), firstFamily
		}
		if item == nil {
			return failedQuery(name, count, fmt.Errorf("nil package interface")), firstFamily
		}

		if captureFamily {
			packageID, idErr := item.Id()
			if idErr != nil || packageID == nil {
				item.Release()
				if idErr == nil {
					idErr = fmt.Errorf("nil package ID interface")
				}
				return failedQuery(name, count, idErr), firstFamily
			}
			family, familyErr := packageID.FamilyName()
			packageID.Release()
			if familyErr != nil {
				item.Release()
				return failedQuery(name, count, familyErr), firstFamily
			}
			if family != "" && (firstFamily == "" || family < firstFamily) {
				firstFamily = family
			}
		}

		item.Release()
		count++
		if _, moveErr := iterator.MoveNext(); moveErr != nil {
			return failedQuery(name, count, moveErr), firstFamily
		}
	}
}

func successfulQuery(name string, count int, truncated bool) queryResult {
	return queryResult{
		Query:        name,
		Status:       "ok",
		PackageCount: &count,
		Truncated:    truncated,
	}
}

func failedQuery(name string, count int, err error) queryResult {
	status := "unavailable"
	var countValue *int
	if count > 0 {
		status = "partial"
		countValue = &count
	}
	return queryResult{
		Query:        name,
		Status:       status,
		PackageCount: countValue,
		Truncated:    false,
		ErrorType:    fmt.Sprintf("%T", err),
	}
}

func notTestedQuery(name, reason string) queryResult {
	return queryResult{
		Query:     name,
		Status:    "not_tested",
		Truncated: false,
		ErrorType: reason,
	}
}
