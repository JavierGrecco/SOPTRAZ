//go:build windows

package windowsoptimize

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func CurrentWindowsVersion() (WindowsVersion, error) {
	key, err := registry.OpenKey(
		registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows NT\CurrentVersion`,
		registry.QUERY_VALUE|registry.WOW64_64KEY,
	)
	if err != nil {
		return WindowsVersion{}, fmt.Errorf("no se pudo consultar la versión de Windows: %w", err)
	}
	defer key.Close()

	buildText, _, err := key.GetStringValue("CurrentBuildNumber")
	if err != nil {
		buildText, _, err = key.GetStringValue("CurrentBuild")
	}
	if err != nil {
		return WindowsVersion{}, fmt.Errorf("Windows no publicó CurrentBuildNumber: %w", err)
	}
	buildValue, err := strconv.ParseUint(strings.TrimSpace(buildText), 10, 32)
	if err != nil || buildValue == 0 {
		return WindowsVersion{}, fmt.Errorf("el build de Windows no es válido")
	}

	edition, _, _ := key.GetStringValue("EditionID")
	revisionValue, _, revisionErr := key.GetIntegerValue("UBR")
	var revision uint32
	if revisionErr == nil && revisionValue <= uint64(^uint32(0)) {
		revision = uint32(revisionValue)
	}

	family, release, recognized := IdentifyRelease(uint32(buildValue))
	return WindowsVersion{
		Family      : family,
		Release     : release,
		Edition     : edition,
		Architecture: runtime.GOARCH,
		Build       : uint32(buildValue),
		Revision    : revision,
		Recognized  : recognized,
	}, nil
}
