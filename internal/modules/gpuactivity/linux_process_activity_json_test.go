package gpuactivity

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLinuxProcessActivityJSONDoesNotExposeProcessStartTime(t *testing.T) {
	activity := LinuxProcessEngineActivity{
		Process:    LinuxProcessIdentity{PID: 123, StartTimeUnixNano: 987654321},
		PCIAddress: "0000:03:00.0",
		Driver:     "i915",
		Engine:     "render",
	}
	encoded, err := json.Marshal(activity)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "987654321") || strings.Contains(string(encoded), "StartTimeUnixNano") {
		t.Fatalf("internal process start time leaked in JSON: %s", encoded)
	}
	if !strings.Contains(string(encoded), `"pid":123`) {
		t.Fatalf("process PID missing from JSON: %s", encoded)
	}
}
