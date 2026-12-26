package diskinventory

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadPartitionMetadataBackupArchivesAndCompare(t *testing.T) {
	mbrBackup, gptBackup := metadataBackupComparisonPair(t)
	root := t.TempDir()
	mbrPath := filepath.Join(root, "before-mbr.zip")
	gptPath := filepath.Join(root, "after-gpt.zip")
	if err := os.WriteFile(mbrPath, mbrBackup.Archive, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gptPath, gptBackup.Archive, 0o600); err != nil {
		t.Fatal(err)
	}
	loadedMBR, err := LoadMBRMetadataBackupArchive(mbrPath)
	if err != nil {
		t.Fatalf("load MBR archive: %v", err)
	}
	loadedGPT, err := LoadGPTMetadataBackupArchive(gptPath)
	if err != nil {
		t.Fatalf("load GPT archive: %v", err)
	}
	comparison, err := ComparePartitionMetadataBackups(loadedMBR, loadedGPT)
	if err != nil {
		t.Fatalf("compare loaded archives: %v", err)
	}
	if comparison.Status != "compared" || comparison.SourceStableID != mbrBackup.Manifest.SourceStableID ||
		comparison.RestoreEnabled || comparison.DiskWritesEnabled {
		t.Fatalf("unexpected loaded comparison: %#v", comparison)
	}
}

func TestLoadPartitionMetadataBackupRejectsMalformedArchiveInputs(t *testing.T) {
	root := t.TempDir()
	invalid := filepath.Join(root, "invalid.zip")
	if err := os.WriteFile(invalid, []byte("not a ZIP archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMBRMetadataBackupArchive(invalid); err == nil {
		t.Fatal("non-ZIP MBR archive was accepted")
	}
	if _, err := LoadGPTMetadataBackupArchive(invalid); err == nil {
		t.Fatal("non-ZIP GPT archive was accepted")
	}
	directory := filepath.Join(root, "directory")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMBRMetadataBackupArchive(directory); err == nil {
		t.Fatal("directory was accepted as an archive")
	}
}

func TestLoadMBRMetadataBackupRejectsDuplicateAndUnknownManifestFields(t *testing.T) {
	mbrBackup, _ := metadataBackupComparisonPair(t)
	var manifest bytes.Buffer
	if err := json.NewEncoder(&manifest).Encode(mbrBackup.Manifest); err != nil {
		t.Fatal(err)
	}
	validManifest := bytes.TrimSpace(manifest.Bytes())

	t.Run("duplicate manifest entries", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "duplicate.zip")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		writer := zip.NewWriter(file)
		for index := 0; index < 2; index++ {
			entry, createErr := writer.Create("manifest.json")
			if createErr != nil {
				t.Fatal(createErr)
			}
			if _, writeErr := entry.Write(validManifest); writeErr != nil {
				t.Fatal(writeErr)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadMBRMetadataBackupArchive(path); err == nil {
			t.Fatal("duplicate manifest entries were accepted")
		}
	})

	
	t.Run("duplicate JSON object key", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "duplicate-key.zip")
		duplicate := bytes.TrimSuffix(validManifest, []byte("}"))
		duplicate = append(duplicate, []byte(`, "schema_version": "1.0.0"}`)...)
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		writer := zip.NewWriter(file)
		entry, err := writer.Create("manifest.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(duplicate); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadMBRMetadataBackupArchive(path); err == nil {
			t.Fatal("duplicate JSON object key was accepted")
		}
	})

t.Run("unknown manifest field", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "unknown-field.zip")
		unknown := bytes.TrimSuffix(validManifest, []byte("}"))
		unknown = append(unknown, []byte(`, "unrecognized_field": true}`)...)
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		writer := zip.NewWriter(file)
		entry, err := writer.Create("manifest.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(unknown); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadMBRMetadataBackupArchive(path); err == nil ||
			!strings.Contains(err.Error(), "manifest") {
			t.Fatalf("unknown manifest field was not rejected: %v", err)
		}
	})
}
