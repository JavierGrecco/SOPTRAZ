package recoveryplan

import (
	"os"
	"path/filepath"
	"testing"
)

func validRequest(t *testing.T) Request {
	t.Helper()
	root := t.TempDir()
	caseDir := filepath.Join(root, "case-001")
	if err := os.Mkdir(caseDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return Request{
		SchemaVersion: SchemaVersion,
		Mode:          ModeNew,
		Source: Source{
			StableID:      "wwn:source-001",
			DevicePath:    filepath.Join(os.TempDir(), "source-device"),
			CapacityBytes: 1 << 30,
		},
		Destination: Destination{
			StableID:       "filesystem:destination-001",
			RootPath:       root,
			AvailableBytes: (1 << 30) + MinimumFreeReserve,
		},
		ImagePath:   filepath.Join(caseDir, "source.img"),
		MapfilePath: filepath.Join(caseDir, "source.map"),
	}
}

func TestBuildNewPlanRemainsReviewOnly(t *testing.T) {
	plan := Build(validRequest(t))
	if plan.Status != StatusReviewOnly {
		t.Fatalf("status = %q, want %q; findings=%#v", plan.Status, StatusReviewOnly, plan.Findings)
	}
	if plan.NativeIdentityVerified || plan.FreeSpaceVerified || plan.ExecutionEnabled || plan.ToolInvoked || plan.MutationsApplied {
		t.Fatalf("prevalidation claimed evidence or execution: %#v", plan)
	}
	if plan.RequiredFreeBytes != (1<<30)+MinimumFreeReserve || plan.SafetyReserveBytes != MinimumFreeReserve {
		t.Fatalf("required free bytes/reserve = %d/%d", plan.RequiredFreeBytes, plan.SafetyReserveBytes)
	}
	if !hasFinding(plan, "native_identity_not_verified") || !hasFinding(plan, "destination_space_not_verified") {
		t.Fatalf("missing review findings: %#v", plan.Findings)
	}
}

func TestBuildBlocksSameSourceAndDestinationIdentity(t *testing.T) {
	request := validRequest(t)
	request.Destination.StableID = request.Source.StableID
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "source_destination_identity_collision") {
		t.Fatalf("same-device plan was not blocked: %#v", plan)
	}
}

func TestBuildBlocksInsufficientDestinationSpace(t *testing.T) {
	request := validRequest(t)
	request.Destination.AvailableBytes = request.Source.CapacityBytes
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "destination_space_insufficient") {
		t.Fatalf("insufficient destination was not blocked: %#v", plan)
	}
}

func TestBuildBlocksImageOrMapfileOutsideDestination(t *testing.T) {
	request := validRequest(t)
	request.ImagePath = filepath.Join(t.TempDir(), "outside.img")
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "image_outside_destination") {
		t.Fatalf("external image path was not blocked: %#v", plan)
	}

	request = validRequest(t)
	request.MapfilePath = filepath.Join(t.TempDir(), "outside.map")
	plan = Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "mapfile_outside_destination") {
		t.Fatalf("external mapfile path was not blocked: %#v", plan)
	}
}

func TestBuildBlocksOutputCollisionAndExistingFilesInNewMode(t *testing.T) {
	request := validRequest(t)
	request.MapfilePath = request.ImagePath
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "image_mapfile_collision") {
		t.Fatalf("same output path was not blocked: %#v", plan)
	}

	request = validRequest(t)
	if err := os.WriteFile(request.ImagePath, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan = Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "output_exists") {
		t.Fatalf("existing image was not protected from overwrite: %#v", plan)
	}
}

func TestBuildBlocksSymlinkDestinationAndOutputParents(t *testing.T) {
	request := validRequest(t)
	realRoot := request.Destination.RootPath
	link := filepath.Join(t.TempDir(), "destination-link")
	if err := os.Symlink(realRoot, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	request.Destination.RootPath = link
	request.ImagePath = filepath.Join(link, "case-001", "source.img")
	request.MapfilePath = filepath.Join(link, "case-001", "source.map")
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "destination_root_not_real_directory") {
		t.Fatalf("symlink destination was not blocked: %#v", plan)
	}
}

func TestBuildResumeRequiresMatchingRecordedIdentitiesAndExistingMapfile(t *testing.T) {
	request := validRequest(t)
	request.Mode = ModeResume
	request.ExpectedSourceStableID = request.Source.StableID
	request.ExpectedDestinationStableID = request.Destination.StableID
	if err := os.WriteFile(request.ImagePath, []byte("partial image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(request.MapfilePath, []byte("not parsed by this planner"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := Build(request)
	if plan.Status != StatusReviewOnly || !plan.ResumeCandidate || !hasFinding(plan, "mapfile_contents_not_verified") {
		t.Fatalf("valid-looking resume was not kept review-only: %#v", plan)
	}

	request.ExpectedSourceStableID = "wwn:other-disk"
	plan = Build(request)
	if plan.Status != StatusBlocked || plan.ResumeCandidate || !hasFinding(plan, "resume_source_identity_mismatch") {
		t.Fatalf("source identity mismatch did not block resume: %#v", plan)
	}
}

func TestBuildResumeRequiresNonEmptyMapfile(t *testing.T) {
	request := validRequest(t)
	request.Mode = ModeResume
	request.ExpectedSourceStableID = request.Source.StableID
	request.ExpectedDestinationStableID = request.Destination.StableID
	if err := os.WriteFile(request.ImagePath, []byte("partial image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(request.MapfilePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "resume_mapfile_empty") {
		t.Fatalf("empty mapfile did not block resume: %#v", plan)
	}
}

func TestBuildRejectsMissingAndInvalidIdentity(t *testing.T) {
	request := validRequest(t)
	request.Source.StableID = " "
	request.Destination.StableID = "filesystem\nprivate"
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "source_identity_missing") || !hasFinding(plan, "destination_identity_missing") {
		t.Fatalf("invalid IDs were accepted: %#v", plan)
	}
}

func TestBuildRejectsUnknownSchemaAndMode(t *testing.T) {
	request := validRequest(t)
	request.SchemaVersion = "9.9.9"
	request.Mode = "overwrite"
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "unsupported_schema") || !hasFinding(plan, "invalid_mode") {
		t.Fatalf("unknown schema/mode were accepted: %#v", plan)
	}
}

func hasFinding(plan Plan, code string) bool {
	for _, finding := range plan.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestBuildBlocksImagePathEqualToSourcePath(t *testing.T) {
	request := validRequest(t)
	request.Source.DevicePath = request.ImagePath
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "source_image_collision") {
		t.Fatalf("image/source collision was not blocked: %#v", plan)
	}
}

func TestBuildBlocksNestedSymlinkInOutputPath(t *testing.T) {
	request := validRequest(t)
	realDir := filepath.Join(request.Destination.RootPath, "real-case")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(request.Destination.RootPath, "alias-case")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	request.ImagePath = filepath.Join(linkDir, "source.img")
	request.MapfilePath = filepath.Join(linkDir, "source.map")
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "output_parent_not_real_directory") {
		t.Fatalf("nested output symlink was not blocked: %#v", plan)
	}
}

func TestBuildUsesOnePercentReserveForLargeSources(t *testing.T) {
	request := validRequest(t)
	request.Source.CapacityBytes = 200 << 30
	request.Destination.AvailableBytes = request.Source.CapacityBytes + 2<<30
	plan := Build(request)
	if plan.Status != StatusReviewOnly {
		t.Fatalf("status = %q, want review_required: %#v", plan.Status, plan.Findings)
	}
	if plan.SafetyReserveBytes != 2<<30 || plan.RequiredFreeBytes != request.Destination.AvailableBytes {
		t.Fatalf("large-source reserve/required = %d/%d", plan.SafetyReserveBytes, plan.RequiredFreeBytes)
	}
}

func TestBuildBlocksFreeSpaceCalculationOverflow(t *testing.T) {
	request := validRequest(t)
	request.Source.CapacityBytes = ^uint64(0)
	plan := Build(request)
	if plan.Status != StatusBlocked || !hasFinding(plan, "capacity_overflow") {
		t.Fatalf("overflow was not blocked: %#v", plan)
	}
}

func TestCalculateRequiredFreeBytesRoundsFractionalPercentUp(t *testing.T) {
	capacity := uint64(201)<<30 + 1
	required, reserve, ok := calculateRequiredFreeBytes(capacity)
	wantReserve := (capacity / 100) + 1
	if !ok {
		t.Fatal("calculateRequiredFreeBytes() unexpectedly overflowed")
	}
	if reserve != wantReserve {
		t.Fatalf("reserve = %d, want rounded-up 1%% %d", reserve, wantReserve)
	}
	if required != capacity+wantReserve {
		t.Fatalf("required = %d, want %d", required, capacity+wantReserve)
	}
}
