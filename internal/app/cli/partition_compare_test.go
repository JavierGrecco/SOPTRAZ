package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func writePartitionComparisonFixtures(t *testing.T) (string, string) {
	t.Helper()
	mbrBackup := cliMBRBackupFixture(t)
	gptBackup := cliGPTBackupFixture(t)
	root := t.TempDir()
	mbrPath := filepath.Join(root, "before-mbr.zip")
	gptPath := filepath.Join(root, "after-gpt.zip")
	if err := os.WriteFile(mbrPath, mbrBackup.Archive, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gptPath, gptBackup.Archive, 0o600); err != nil {
		t.Fatal(err)
	}
	return mbrPath, gptPath
}

func TestPartitionCompareCommandComparesValidatedArchivesAsJSON(t *testing.T) {
	mbrPath, gptPath := writePartitionComparisonFixtures(t)
	var stdout, stderr bytes.Buffer
	code := runPartitionCompare([]string{
		"partition-compare",
		"--mbr-backup", mbrPath,
		"--gpt-backup", gptPath,
		"--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("partition-compare code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	var report diskinventory.PartitionMetadataBackupComparison
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode comparison report: %v; output=%q", err, stdout.String())
	}
	if report.Status != "compared" ||
		report.SourceStableID != cliMBRBackupStableID ||
		report.DiskSizeBytes != 100*512 ||
		report.LogicalSectorSizeBytes != 512 ||
		report.MBRDataPartitionCount != 1 ||
		report.MBRLogicalPartitionCount != 1 ||
		report.GPTPartitionCount != 1 ||
		report.MatchedRangeCount != 0 ||
		len(report.RangeMatches) != 0 ||
		len(report.MBROnly) != 1 ||
		len(report.GPTOnly) != 1 ||
		report.LayoutRangesIdentical ||
		report.RestoreEnabled || report.DiskWritesEnabled {
		t.Fatalf("unexpected MBR/GPT comparison report: %#v", report)
	}
	if report.MBROnly[0].FirstLBA == report.GPTOnly[0].FirstLBA {
		t.Fatalf("fixture should have different partition extents: MBR=%#v GPT=%#v", report.MBROnly[0], report.GPTOnly[0])
	}
}

func TestPartitionCompareCommandRendersReadOnlyTextReport(t *testing.T) {
	mbrPath, gptPath := writePartitionComparisonFixtures(t)
	var stdout, stderr bytes.Buffer
	code := runPartitionCompare([]string{
		"partition-compare",
		"--mbr-backup", mbrPath,
		"--gpt-backup", gptPath,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("partition-compare code=%d stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{
		"COMPARACIÓN DE RESPALDOS MBR/EBR Y GPT",
		"Estado: COMPARED",
		"SOLO MBR",
		"SOLO GPT",
		"Restauración: deshabilitada",
	} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("text output is missing %q: %s", expected, stdout.String())
		}
	}
}

func TestPartitionCompareCommandRejectsInvalidArgumentsBeforeOpeningFiles(t *testing.T) {
	cases := [][]string{
		{"partition-compare"},
		{"partition-compare", "--mbr-backup", "before.zip"},
		{"partition-compare", "--mbr-backup", "before.zip", "--gpt-backup", "after.zip", "--force"},
		{"partition-compare", "--mbr-backup", "before.zip", "--mbr-backup", "second.zip", "--gpt-backup", "after.zip"},
		{"partition-compare", "--mbr-backup", "before.zip", "--gpt-backup", "after.zip", "--json", "--json"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args[1:], "_"), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runPartitionCompare(args, &stdout, &stderr); code != 2 {
				t.Fatalf("args=%v code=%d, want 2; stderr=%q", args, code, stderr.String())
			}
		})
	}
}

func TestPartitionCompareCommandRejectsSamePathAndCorruptArchive(t *testing.T) {
	mbrPath, gptPath := writePartitionComparisonFixtures(t)

	t.Run("same file path", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runPartitionCompare([]string{
			"partition-compare", "--mbr-backup", mbrPath, "--gpt-backup", mbrPath,
		}, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("same input path code=%d, want 2; stderr=%q", code, stderr.String())
		}
	})

	t.Run("corrupt GPT archive", func(t *testing.T) {
		corruptPath := filepath.Join(t.TempDir(), "corrupt-gpt.zip")
		if err := os.WriteFile(corruptPath, []byte("not a ZIP archive"), 0o600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := runPartitionCompare([]string{
			"partition-compare", "--mbr-backup", mbrPath, "--gpt-backup", corruptPath, "--json",
		}, &stdout, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "no se pudo leer el respaldo GPT") {
			t.Fatalf("corrupt ZIP was not rejected: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
	})
}
