//go:build linux

package gpuactivity

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestCollectLinuxFDInfoDeduplicatesAndReportsCoverage(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	writeLinuxFDInfoFixture(t, root, 42, map[string]string{
		"3": "drm-driver: i915\ndrm-pdev: 0000:03:00.0\ndrm-client-id: 9\ndrm-engine-render: 100 ns\n",
		"4": "drm-driver: i915\ndrm-pdev: 0000:03:00.0\ndrm-client-id: 9\ndrm-engine-render: 150 ns\n",
		"5": "pos:\t0\nflags:\t02000002\nmnt_id:\t23\nino:\t12345\n",
		"6": "drm-driver: i915\ndrm-engine-render: 80 ns\n",
		"7": "drm-driver: i915\ndrm-client-id: 10\n",
	})
	reader := func(context.Context, int32) (time.Time, error) { return started, nil }
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{{PID: 42, StartTime: started}},
		DefaultLinuxProcLimits(),
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.CollectionStatus != LinuxProcCollectionPartial {
		t.Fatalf("collection status = %q, want partial", result.CollectionStatus)
	}
	if result.InspectedProcesses != 1 || result.InspectedFDs != 5 {
		t.Fatalf("unexpected inspected counts: %#v", result)
	}
	if result.DRMDescriptors != 4 || result.NonDRMDescriptors != 1 {
		t.Fatalf("unexpected descriptor classifications: %#v", result)
	}
	if result.UnidentifiableDRMDescriptors != 1 || result.NoEngineMetricDescriptors != 1 {
		t.Fatalf("missing optional-field coverage counts: %#v", result)
	}
	if result.Aggregation.UnidentifiableObservations != 1 || result.Aggregation.NoEngineObservations != 1 {
		t.Fatalf("unexpected aggregation coverage: %#v", result.Aggregation)
	}
	if len(result.Aggregation.Clients) != 2 {
		t.Fatalf("identified DRM clients = %d, want 2", len(result.Aggregation.Clients))
	}
	var renderBusy uint64
	for _, client := range result.Aggregation.Clients {
		if client.Identity.ClientID == 9 {
			renderBusy = client.Engines["render"].BusyNanoseconds
		}
	}
	if renderBusy != 150 {
		t.Fatalf("duplicate FD counters were not deduplicated by maximum: %d", renderBusy)
	}
}

func TestCollectLinuxFDInfoDoesNotFollowNumericDescriptorSymlinks(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	writeLinuxFDInfoFixture(t, root, 42, map[string]string{
		"3": "drm-driver: i915\ndrm-client-id: 9\ndrm-engine-render: 100 ns\n",
	})
	fdInfoDir := filepath.Join(root, "42", "fdinfo")
	if err := os.Symlink("/etc/passwd", filepath.Join(fdInfoDir, "4")); err != nil {
		t.Skipf("symlinks unavailable in this test environment: %v", err)
	}
	reader := func(context.Context, int32) (time.Time, error) { return started, nil }
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{{PID: 42, StartTime: started}},
		DefaultLinuxProcLimits(),
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.InspectedFDs != 2 || result.ReadFailures != 1 || len(result.Observations) != 1 {
		t.Fatalf("numeric symlink was followed or not reported safely: %#v", result)
	}
	if len(result.Aggregation.Clients) != 1 || result.Aggregation.Clients[0].Identity.ClientID != 9 {
		t.Fatalf("symlink contents affected GPU observations: %#v", result.Aggregation)
	}
}

func TestCollectLinuxFDInfoCountsOversizedRecordsWithoutParsingThem(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	directory := filepath.Join(root, "42", "fdinfo")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "3"), make([]byte, LinuxFDInfoMaxBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	reader := func(context.Context, int32) (time.Time, error) { return started, nil }
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{{PID: 42, StartTime: started}},
		DefaultLinuxProcLimits(),
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.OversizedDescriptors != 1 || result.MalformedDRMDescriptors != 0 || len(result.Observations) != 0 {
		t.Fatalf("oversized record was parsed or misclassified: %#v", result)
	}
}

func TestCollectLinuxFDInfoDiscardsObservationsWhenPIDIdentityChanges(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	writeLinuxFDInfoFixture(t, root, 42, map[string]string{
		"3": "drm-driver: i915\ndrm-client-id: 9\ndrm-engine-render: 100 ns\n",
	})
	calls := 0
	reader := func(context.Context, int32) (time.Time, error) {
		calls++
		if calls == 1 {
			return started, nil
		}
		return started.Add(time.Millisecond), nil
	}
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{{PID: 42, StartTime: started}},
		DefaultLinuxProcLimits(),
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.ProcessesChanged != 1 || len(result.Observations) != 0 || len(result.Aggregation.Clients) != 0 {
		t.Fatalf("reused PID observations were retained: %#v", result)
	}
}

func TestCollectLinuxFDInfoEnforcesPerProcessDescriptorLimit(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	files := map[string]string{
		"3": "drm-driver: i915\ndrm-client-id: 3\ndrm-engine-render: 1 ns\n",
		"4": "drm-driver: i915\ndrm-client-id: 4\ndrm-engine-render: 1 ns\n",
		"5": "drm-driver: i915\ndrm-client-id: 5\ndrm-engine-render: 1 ns\n",
	}
	writeLinuxFDInfoFixture(t, root, 42, files)
	limits := DefaultLinuxProcLimits()
	limits.MaxFDsPerProcess = 2
	reader := func(context.Context, int32) (time.Time, error) { return started, nil }
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{{PID: 42, StartTime: started}},
		limits,
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated || result.InspectedFDs != 2 || result.CollectionStatus != LinuxProcCollectionPartial {
		t.Fatalf("descriptor limit was not reported: %#v", result)
	}
}

func TestCollectLinuxFDInfoEnforcesProcessLimit(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	writeLinuxFDInfoFixture(t, root, 1, map[string]string{
		"3": "drm-driver: i915\ndrm-client-id: 3\ndrm-engine-render: 1 ns\n",
	})
	writeLinuxFDInfoFixture(t, root, 2, map[string]string{
		"3": "drm-driver: i915\ndrm-client-id: 4\ndrm-engine-render: 1 ns\n",
	})
	limits := DefaultLinuxProcLimits()
	limits.MaxProcesses = 1
	reader := func(context.Context, int32) (time.Time, error) { return started, nil }
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{
			{PID: 1, StartTime: started},
			{PID: 2, StartTime: started},
		},
		limits,
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated || result.InspectedProcesses != 1 || result.InspectedFDs != 1 {
		t.Fatalf("process limit was not enforced: %#v", result)
	}
}

func TestCollectLinuxFDInfoEnforcesTotalDescriptorLimit(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	writeLinuxFDInfoFixture(t, root, 1, map[string]string{
		"3": "drm-driver: i915\ndrm-client-id: 3\ndrm-engine-render: 1 ns\n",
		"4": "drm-driver: i915\ndrm-client-id: 4\ndrm-engine-render: 1 ns\n",
	})
	limits := DefaultLinuxProcLimits()
	limits.MaxFDsTotal = 1
	reader := func(context.Context, int32) (time.Time, error) { return started, nil }
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{{PID: 1, StartTime: started}},
		limits,
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated || result.InspectedFDs != 1 {
		t.Fatalf("total descriptor limit was not enforced: %#v", result)
	}
}

func TestCollectLinuxFDInfoRecordsPermissionDuringIdentityRecheck(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	writeLinuxFDInfoFixture(t, root, 42, map[string]string{
		"3": "drm-driver: i915\ndrm-client-id: 3\ndrm-engine-render: 1 ns\n",
	})
	calls := 0
	reader := func(context.Context, int32) (time.Time, error) {
		calls++
		if calls == 1 {
			return started, nil
		}
		return time.Time{}, fs.ErrPermission
	}
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{{PID: 42, StartTime: started}},
		DefaultLinuxProcLimits(),
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.PermissionDenied != 1 || result.ProcessesChanged != 1 || len(result.Observations) != 0 {
		t.Fatalf("permission/identity race was not recorded safely: %#v", result)
	}
}

func TestCollectLinuxFDInfoRejectsAmbiguousDuplicatePIDs(t *testing.T) {
	started := time.UnixMilli(1760000000123).UTC()
	reader := func(context.Context, int32) (time.Time, error) {
		t.Fatal("ambiguous PID should be rejected before reading")
		return time.Time{}, errors.New("unreachable")
	}
	result, err := collectLinuxFDInfo(
		context.Background(),
		t.TempDir(),
		[]LinuxProcessTarget{
			{PID: 42, StartTime: started},
			{PID: 42, StartTime: started.Add(time.Second)},
		},
		DefaultLinuxProcLimits(),
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.InvalidTargets != 2 || result.InspectedProcesses != 0 {
		t.Fatalf("duplicate process targets were accepted: %#v", result)
	}
}

func TestCollectLinuxFDInfoRejectsInvalidLimitsAndRoot(t *testing.T) {
	started := time.UnixMilli(1760000000123).UTC()
	reader := func(context.Context, int32) (time.Time, error) { return started, nil }
	if _, err := collectLinuxFDInfo(context.Background(), "relative/proc", nil, DefaultLinuxProcLimits(), reader); !errors.Is(err, ErrLinuxProcInvalidConfiguration) {
		t.Fatalf("relative proc root error = %v", err)
	}
	limits := DefaultLinuxProcLimits()
	limits.MaxFDsTotal = LinuxProcMaxFDsTotal + 1
	if _, err := collectLinuxFDInfo(context.Background(), t.TempDir(), nil, limits, reader); !errors.Is(err, ErrLinuxProcInvalidConfiguration) {
		t.Fatalf("invalid descriptor limit error = %v", err)
	}
}

func TestCollectLinuxFDInfoEmptyTargetsAreUnavailable(t *testing.T) {
	result, err := collectLinuxFDInfo(
		context.Background(),
		t.TempDir(),
		nil,
		DefaultLinuxProcLimits(),
		func(context.Context, int32) (time.Time, error) { return time.Time{}, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.CollectionStatus != LinuxProcCollectionUnavailable || result.InspectedProcesses != 0 {
		t.Fatalf("empty target list reported as a successful collection: %#v", result)
	}
}

func TestCollectLinuxFDInfoBoundsTargetList(t *testing.T) {
	started := time.UnixMilli(1760000000123).UTC()
	targets := make([]LinuxProcessTarget, LinuxProcMaxTargets+1)
	for index := range targets {
		targets[index] = LinuxProcessTarget{PID: int32(index + 1), StartTime: started}
	}
	calls := 0
	reader := func(context.Context, int32) (time.Time, error) {
		calls++
		return time.Time{}, fs.ErrNotExist
	}
	result, err := collectLinuxFDInfo(context.Background(), t.TempDir(), targets, DefaultLinuxProcLimits(), reader)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated || result.ProcessTargets != LinuxProcMaxTargets+1 ||
		calls != LinuxProcMaxProcesses || result.InspectedProcesses != 0 {
		t.Fatalf("target and process limits were not enforced independently: targets=%d truncated=%v reads=%d inspected=%d",
			result.ProcessTargets, result.Truncated, calls, result.InspectedProcesses)
	}
}

func TestCollectLinuxFDInfoCountsProcessDisappearanceOnce(t *testing.T) {
	root := t.TempDir()
	started := time.UnixMilli(1760000000123).UTC()
	writeLinuxFDInfoFixture(t, root, 42, map[string]string{
		"3": "drm-driver: i915\ndrm-client-id: 3\ndrm-engine-render: 1 ns\n",
	})
	calls := 0
	reader := func(context.Context, int32) (time.Time, error) {
		calls++
		if calls == 1 {
			return started, nil
		}
		return time.Time{}, fs.ErrNotExist
	}
	result, err := collectLinuxFDInfo(
		context.Background(),
		root,
		[]LinuxProcessTarget{{PID: 42, StartTime: started}},
		DefaultLinuxProcLimits(),
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.ProcessesChanged != 1 || result.PermissionDenied != 0 || len(result.Observations) != 0 {
		t.Fatalf("process disappearance was miscounted: %#v", result)
	}
}

func TestCollectLinuxFDInfoHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := collectLinuxFDInfo(
		ctx,
		t.TempDir(),
		nil,
		DefaultLinuxProcLimits(),
		func(context.Context, int32) (time.Time, error) { return time.Time{}, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Interrupted || result.CollectionStatus != LinuxProcCollectionUnavailable {
		t.Fatalf("cancellation was not reported: %#v", result)
	}
}

func writeLinuxFDInfoFixture(t *testing.T, root string, pid int32, files map[string]string) {
	t.Helper()
	directory := filepath.Join(root, strconv.Itoa(int(pid)), "fdinfo")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
