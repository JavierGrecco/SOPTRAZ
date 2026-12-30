package processactivity

import (
	"context"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

type gpuActivitySession interface {
	Capture(context.Context, processinventory.Source, map[int32]processSample) gpuCapture
	Close() error
}

type gpuCapture struct {
	enabled    bool
	capturedAt time.Time
	data       any
}

type GPUActivityReport struct {
	Source                     string               `json:"source,omitempty"`
	CollectionStatus           string               `json:"collection_status"`
	PreviousCollectionStatus   string               `json:"previous_collection_status,omitempty"`
	CurrentCollectionStatus    string               `json:"current_collection_status,omitempty"`
	PreviousInspectedProcesses int                  `json:"previous_inspected_processes,omitempty"`
	CurrentInspectedProcesses  int                  `json:"current_inspected_processes,omitempty"`
	PreviousInspectedFDs       int                  `json:"previous_inspected_fds,omitempty"`
	CurrentInspectedFDs        int                  `json:"current_inspected_fds,omitempty"`
	MatchedClients             int                  `json:"matched_clients,omitempty"`
	EnumeratedInstances        int                  `json:"enumerated_instances,omitempty"`
	ReturnedInstances          int                  `json:"returned_instances,omitempty"`
	Activities                 []GPUProcessActivity `json:"activities"`
	Warnings                   []GPUActivityWarning `json:"warnings"`
	ScopeNote                  string               `json:"scope_note"`
}

type GPUProcessActivity struct {
	PID                  int32   `json:"pid"`
	Name                 string  `json:"name"`
	PCIAddress           string  `json:"pci_address,omitempty"`
	AdapterID            string  `json:"adapter_id,omitempty"`
	BusyTimeAvailable    bool    `json:"busy_time_available"`
	Driver               string  `json:"driver"`
	Engine               string  `json:"engine"`
	BusyNanosecondsDelta uint64  `json:"busy_nanoseconds_delta"`
	Capacity             uint64  `json:"capacity"`
	UtilizationPercent   float64 `json:"utilization_percent"`
	ClientCount          int     `json:"client_count"`
	ClientScoped         bool    `json:"client_scoped"`
}

type GPUActivityWarning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}
