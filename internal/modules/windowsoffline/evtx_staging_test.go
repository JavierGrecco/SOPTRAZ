package windowsoffline

import (
	"context"
	"errors"
	"testing"
)

type fakeEVTXStagingSource struct {
	called       bool
	installation Installation
	channel      string
	staged       *EVTXStagedFile
	err          error
}

func (source *fakeEVTXStagingSource) Stage(
	_ context.Context,
	installation Installation,
	channel string,
) (*EVTXStagedFile, error) {
	source.called = true
	source.installation = installation
	source.channel = channel
	return source.staged, source.err
}

type fakeEVTXStagedProbeSource struct {
	called bool
	staged *EVTXStagedFile
	report EVTXProbeReport
}

func (source *fakeEVTXStagedProbeSource) ProbeStaged(_ context.Context, staged *EVTXStagedFile) EVTXProbeReport {
	source.called = true
	source.staged = staged
	return source.report
}

type fakeEVTXDiscoverySource struct {
	snapshot Snapshot
	called   bool
	err      error
}

func (source *fakeEVTXDiscoverySource) Snapshot(context.Context) (Snapshot, error) {
	source.called = true
	return source.snapshot, source.err
}

func fixtureEVTXDiscovery() (*fakeEVTXDiscoverySource, Installation, string) {
	installation := Installation{
		VolumeRef:           testVolumeRef,
		WindowsDirectory:    "Windows",
		SystemHivePresent:   true,
		SoftwareHivePresent: true,
		KernelImagePresent:  true,
		CoreLibraryPresent:  true,
	}
	source := &fakeEVTXDiscoverySource{snapshot: Snapshot{
		CollectionStatus: StatusAvailable,
		InspectedVolumes: 1,
		Volumes: []Volume{{
			Ref:              testVolumeRef,
			FileSystem:       "NTFS",
			InspectionStatus: VolumeAvailable,
		}},
		Installations: []Installation{installation},
	}}
	return source, installation, stableInstallationID(installation)
}

func completeEVTXProbeReport() EVTXProbeReport {
	return EVTXProbeReport{
		Status:          EVTXProbeAvailable,
		APIAvailable:    true,
		QuerySucceeded:  true,
		EventRetrieved:  true,
		EventRendered:   true,
		EventClosed:     true,
		QueryClosed:     true,
		QueryCompleted:  true,
		EventsInspected: 1,
	}
}

func validStagedEVTXFile(closeFn func() error) *EVTXStagedFile {
	return &EVTXStagedFile{
		path: "/private/soptraz-staged.evtx",
		info: EVTXStagedFileInfo{
			Channel:        EVTXChannelSystem,
			SourceFileName: "System.evtx",
			FileSizeBytes:  69632,
			SnapshotSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		},
		closeFn: closeFn,
	}
}

func TestNormalizeEVTXChannelAllowlist(t *testing.T) {
	for _, test := range []struct {
		input, channel, file string
	}{
		{"System", EVTXChannelSystem, "System.evtx"},
		{" system ", EVTXChannelSystem, "System.evtx"},
		{"APPLICATION", EVTXChannelApplication, "Application.evtx"},
	} {
		channel, file, err := normalizeEVTXChannel(test.input)
		if err != nil || channel != test.channel || file != test.file {
			t.Errorf("normalizeEVTXChannel(%q) = %q/%q/%v", test.input, channel, file, err)
		}
	}
	for _, invalid := range []string{"Security", "Setup", "ForwardedEvents", "../System", ""} {
		if _, _, err := normalizeEVTXChannel(invalid); !errors.Is(err, ErrEVTXChannelUnsupported) {
			t.Errorf("channel %q was not rejected: %v", invalid, err)
		}
	}
}

func TestValidateEVTXStagedInfoRequiresChannelSizeAndSHA256(t *testing.T) {
	info := validStagedEVTXFile(nil).Info()
	if err := validateEVTXStagedInfo(info, EVTXChannelSystem, "System.evtx"); err != nil {
		t.Fatalf("valid stage info rejected: %v", err)
	}
	cases := []EVTXStagedFileInfo{
		{Channel: EVTXChannelApplication, SourceFileName: "System.evtx", FileSizeBytes: 69632, SnapshotSHA256: info.SnapshotSHA256},
		{Channel: EVTXChannelSystem, SourceFileName: "System.evtx", FileSizeBytes: 0, SnapshotSHA256: info.SnapshotSHA256},
		{Channel: EVTXChannelSystem, SourceFileName: "System.evtx", FileSizeBytes: EVTXStagedMaxFileBytes + 1, SnapshotSHA256: info.SnapshotSHA256},
		{Channel: EVTXChannelSystem, SourceFileName: "System.evtx", FileSizeBytes: 69632, SnapshotSHA256: "not-a-digest"},
	}
	for index, candidate := range cases {
		if err := validateEVTXStagedInfo(candidate, EVTXChannelSystem, "System.evtx"); err == nil {
			t.Errorf("invalid staged metadata case %d was accepted", index)
		}
	}
}

func TestProbeSelectedOfflineEVTXStagesOnlyRevalidatedAllowlistedLog(t *testing.T) {
	discovery, installation, selectionID := fixtureEVTXDiscovery()
	closed := false
	staged := validStagedEVTXFile(func() error {
		closed = true
		return nil
	})
	stageSource := &fakeEVTXStagingSource{staged: staged}
	probeSource := &fakeEVTXStagedProbeSource{report: completeEVTXProbeReport()}

	report := ProbeSelectedOfflineEVTX(
		context.Background(), discovery, stageSource, probeSource, selectionID, " system ",
	)
	if !discovery.called || !report.Selection.Selected {
		t.Fatalf("installation was not revalidated: %+v", report.Selection)
	}
	if !stageSource.called || stageSource.channel != EVTXChannelSystem ||
		stageSource.installation.VolumeRef != installation.VolumeRef ||
		stageSource.installation.WindowsDirectory != installation.WindowsDirectory {
		t.Fatalf("staging source received unexpected input: %+v", stageSource)
	}
	if !probeSource.called || probeSource.staged != staged {
		t.Fatal("native probe was not given the staged object")
	}
	if !closed {
		t.Fatal("private staged file was not closed after probing")
	}
	if report.Status != EVTXProbeAvailable ||
		report.Channel != EVTXChannelSystem ||
		report.StagedFile.SourceFileName != "System.evtx" ||
		report.StagedFile.FileSizeBytes != 69632 ||
		report.StagedFile.SnapshotSHA256 == "" {
		t.Fatalf("unexpected staged EVTX report: %+v", report)
	}
	if report.MutationsApplied || !report.DiskWritesEnabled ||
		report.SourceVolumeWritesEnabled || !report.StagingCopyCreated || report.ToolsInvoked {
		t.Fatal("offline EVTX report did not distinguish temporary staging writes from source-volume writes")
	}
	if staged.path != "" {
		t.Fatal("closed staged object retained its API-visible path")
	}
}

func TestProbeSelectedOfflineEVTXRejectsUnlistedChannelBeforeDiscovery(t *testing.T) {
	discovery, _, selectionID := fixtureEVTXDiscovery()
	stageSource := &fakeEVTXStagingSource{}
	probeSource := &fakeEVTXStagedProbeSource{}
	report := ProbeSelectedOfflineEVTX(context.Background(), discovery, stageSource, probeSource, selectionID, "Security")
	if discovery.called || stageSource.called || probeSource.called {
		t.Fatal("unlisted channel triggered discovery, staging or probing")
	}
	if report.Status != EVTXProbeUnavailable || len(report.Warnings) == 0 {
		t.Fatalf("unlisted channel was not rejected explicitly: %+v", report)
	}
}

func TestProbeSelectedOfflineEVTXDoesNotStageStaleSelection(t *testing.T) {
	discovery, _, selectionID := fixtureEVTXDiscovery()
	discovery.snapshot.Installations = nil
	stageSource := &fakeEVTXStagingSource{}
	probeSource := &fakeEVTXStagedProbeSource{}
	report := ProbeSelectedOfflineEVTX(context.Background(), discovery, stageSource, probeSource, selectionID, EVTXChannelSystem)
	if !discovery.called || stageSource.called || probeSource.called || report.Selection.Selected {
		t.Fatalf("stale selection reached staging: %+v", report)
	}
}

func TestProbeSelectedOfflineEVTXDoesNotStageCancelledRequest(t *testing.T) {
	discovery, _, selectionID := fixtureEVTXDiscovery()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stageSource := &fakeEVTXStagingSource{}
	probeSource := &fakeEVTXStagedProbeSource{}
	report := ProbeSelectedOfflineEVTX(ctx, discovery, stageSource, probeSource, selectionID, EVTXChannelSystem)
	if stageSource.called || probeSource.called || report.Status != EVTXProbePartial {
		t.Fatalf("cancelled request reached staging: %+v", report)
	}
}

func TestProbeSelectedOfflineEVTXReportsCleanupFailureAsPartial(t *testing.T) {
	discovery, _, selectionID := fixtureEVTXDiscovery()
	staged := validStagedEVTXFile(func() error {
		return errors.New("cleanup failure")
	})
	report := ProbeSelectedOfflineEVTX(
		context.Background(), discovery, &fakeEVTXStagingSource{staged: staged},
		&fakeEVTXStagedProbeSource{report: completeEVTXProbeReport()}, selectionID, EVTXChannelSystem,
	)
	if report.Status != EVTXProbePartial || len(report.Warnings) == 0 {
		t.Fatalf("cleanup failure was hidden: %+v", report)
	}
}

func TestProbeStagedOfflineEVTXRejectsMissingStaging(t *testing.T) {
	report := ProbeStagedOfflineEVTX(context.Background(), &fakeEVTXStagedProbeSource{report: completeEVTXProbeReport()}, nil)
	if report.Status != EVTXProbeUnavailable || report.ErrorStage != "staging_missing" {
		t.Fatalf("missing staging was not rejected: %+v", report)
	}
}

func TestProbeStagedOfflineEVTXRejectsMissingSnapshotEvidence(t *testing.T) {
	staged := &EVTXStagedFile{
		path: "/private/soptraz-staged.evtx",
		info: EVTXStagedFileInfo{Channel: EVTXChannelSystem, SourceFileName: "System.evtx"},
	}
	probe := &fakeEVTXStagedProbeSource{report: completeEVTXProbeReport()}
	report := ProbeStagedOfflineEVTX(context.Background(), probe, staged)
	if probe.called || report.ErrorStage != "staging_evidence_invalid" {
		t.Fatalf("probe ran without snapshot hash and bounds: %+v", report)
	}
}
