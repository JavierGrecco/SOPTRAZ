//go:build windows

package diskinventory

import "testing"

func TestWindowsDiskEnumerationBusSupported(t *testing.T) {
	for _, tc := range []struct {
		name           string
		busType        uint32
		identitySource string
		want           bool
	}{
		{name: "NVMe with independent identity status", busType: windowsStorageBusNVMe, identitySource: "unknown", want: true},
		{name: "SATA with independent identity status", busType: windowsStorageBusSATA, identitySource: "unknown", want: true},
		{name: "ATA", busType: windowsStorageBusATA, identitySource: "serial", want: true},
		{name: "SAS", busType: windowsStorageBusSAS, identitySource: "vpd83", want: true},
		{name: "SCSI with device VPD", busType: windowsStorageBusSCSI, identitySource: "vpd83", want: true},
		{name: "SCSI serial is not device-associated proof", busType: windowsStorageBusSCSI, identitySource: "serial", want: false},
		{name: "USB bridge", busType: windowsStorageBusUSB, identitySource: "serial", want: false},
		{name: "RAID", busType: windowsStorageBusRAID, identitySource: "vpd83", want: false},
		{name: "virtual", busType: windowsStorageBusVirtual, identitySource: "serial", want: false},
		{name: "Storage Spaces", busType: windowsStorageBusSpaces, identitySource: "vpd83", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := windowsDiskEnumerationBusSupported(tc.busType, tc.identitySource); got != tc.want {
				t.Fatalf("windowsDiskEnumerationBusSupported(%d, %q) = %t, want %t",
					tc.busType, tc.identitySource, got, tc.want)
			}
		})
	}
}
