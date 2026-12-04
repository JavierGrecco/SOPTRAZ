package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

func TestProcessReportTextShowsResidentAndVirtualMemory(t *testing.T) {
	rss := uint64(512)
	virtual := uint64(2048)
	threads := int32(3)
	cpuUser := 1.5
	cpuSystem := 0.25
	report := processinventory.Report{
		SchemaVersion:    processinventory.SchemaVersion,
		GeneratedAt:      time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		CollectionStatus: processinventory.CollectionOK,
		TotalProcesses:   1,
		InspectedCount:   1,
		ReturnedCount:    1,
		Limit:            processinventory.DefaultLimit,
		Processes: []processinventory.ProcessInfo{{
			PID:              42,
			Name:             "worker",
			State:            "ejecutando",
			RSSBytes:         &rss,
			VirtualBytes:     &virtual,
			ThreadCount:      &threads,
			CPUUserSeconds:   &cpuUser,
			CPUSystemSeconds: &cpuSystem,
		}},
		PrivacyNotice: "privacidad",
		ScopeNote:     "solo lectura",
	}

	var output bytes.Buffer
	writeProcessReportText(&output, report)
	text := output.String()
	for _, expected := range []string{"RAM RES.", "MEM VIRTUAL", "512 B", "2.0 KiB", "worker", "Cambios aplicados: no"} {
		if !strings.Contains(text, expected) {
			t.Errorf("process report text is missing %q: %s", expected, text)
		}
	}
}
