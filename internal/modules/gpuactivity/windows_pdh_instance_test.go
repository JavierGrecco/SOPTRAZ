package gpuactivity

import (
	"errors"
	"strings"
	"testing"
)

func TestParseWindowsGPUCounterInstance(t *testing.T) {
	tests := []struct {
		name string
		want WindowsGPUCounterInstance
	}{
		{
			name: "pid_1234_luid_0x00000000_0x0000D3A0_phys_0_eng_0_engtype_3D",
			want: WindowsGPUCounterInstance{
				ProcessID: 1234, AdapterLUIDHigh: 0, AdapterLUIDLow: 0xD3A0,
				PhysicalIndex: 0, EngineIndex: 0, EngineType: "3D",
			},
		},
		{
			name: "pid_42_luid_0xFFFFFFFF_0x00000001_phys_12_eng_4_engtype_Compute_0",
			want: WindowsGPUCounterInstance{
				ProcessID: 42, AdapterLUIDHigh: 0xFFFFFFFF, AdapterLUIDLow: 1,
				PhysicalIndex: 12, EngineIndex: 4, EngineType: "Compute_0",
			},
		},
		{
			name: "pid_321_luid_0x00000001_0x00000123_phys_1_eng_17_engtype_VideoDecode",
			want: WindowsGPUCounterInstance{
				ProcessID: 321, AdapterLUIDHigh: 1, AdapterLUIDLow: 0x123,
				PhysicalIndex: 1, EngineIndex: 17, EngineType: "VideoDecode",
			},
		},
		{
			name: "PID_321_LUID_0X00000001_0X00000123_PHYS_1_ENG_17_ENGTYPE_VideoDecode",
			want: WindowsGPUCounterInstance{
				ProcessID: 321, AdapterLUIDHigh: 1, AdapterLUIDLow: 0x123,
				PhysicalIndex: 1, EngineIndex: 17, EngineType: "VideoDecode",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ParseWindowsGPUCounterInstance(test.name)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("parsed instance = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestParseWindowsGPUCounterInstanceRejectsMalformedNames(t *testing.T) {
	tests := []string{
		"",
		"pid_0_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D",
		"pid_4294967296_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D",
		"pid_123_luid_0x0000000_0x00000001_phys_0_eng_0_engtype_3D",
		"pid_123_luid_0x00000000_0x0000000Z_phys_0_eng_0_engtype_3D",
		"pid_123_luid_0x00000000_0x00000001_phys_x_eng_0_engtype_3D",
		"pid_123_luid_0x00000000_0x00000001_phys_0_eng_-1_engtype_3D",
		"pid_123_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_",
		"pid_123_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D/../../bad",
		"process_1234_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D",
		"pid_1234_0x00000000_0x00000001_0_0_3D",
		strings.Repeat("x", maxWindowsGPUCounterInstanceLength+1),
	}
	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			if _, err := ParseWindowsGPUCounterInstance(input); !errors.Is(err, ErrWindowsGPUCounterInstanceMalformed) {
				t.Fatalf("ParseWindowsGPUCounterInstance(%q) error = %v", input, err)
			}
		})
	}
}

// FuzzParseWindowsGPUCounterInstance enforces bounded, panic-free parsing of
// untrusted PDH instance names returned by the operating system.
func FuzzParseWindowsGPUCounterInstance(f *testing.F) {
	f.Add("pid_1234_luid_0x00000000_0x0000D3A0_phys_0_eng_0_engtype_3D")
	f.Add("pid_42_luid_0xFFFFFFFF_0x00000001_phys_12_eng_4_engtype_Compute_0")
	f.Add("PID_42_LUID_0XFFFFFFFF_0X00000001_PHYS_12_ENG_4_ENGTYPE_Compute_0")
	f.Add("")
	f.Add("pid_0_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D")
	f.Add(strings.Repeat("x", maxWindowsGPUCounterInstanceLength+1))

	f.Fuzz(func(t *testing.T, name string) {
		got, err := ParseWindowsGPUCounterInstance(name)
		if err != nil {
			if !errors.Is(err, ErrWindowsGPUCounterInstanceMalformed) {
				t.Fatalf("unexpected parse error type: %v", err)
			}
			return
		}
		if got.ProcessID <= 0 || got.EngineType == "" ||
			len(got.EngineType) > maxWindowsGPUEngineTypeLength ||
			!validWindowsGPUEngineType(got.EngineType) {
			t.Fatalf("parser accepted invalid instance identity: %#v", got)
		}
	})
}
