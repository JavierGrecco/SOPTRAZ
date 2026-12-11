package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

func validStoredOrganizationProfile() securityposture.OrganizationProfile {
	return securityposture.OrganizationProfile{
		SchemaVersion: securityposture.OrganizationProfileSchemaVersion,
		ID:            "company-workstation",
		Name:          "Estaciones de la empresa",
		Version:       "1.0.0",
		BaseProfile:   securityposture.ProfileWorkstationStandard,
		Context: securityposture.OrganizationBusinessContext{
			DataSensitivity:            securityposture.DataSensitivityConfidential,
			RemovableMediaPolicy:       securityposture.RemovableMediaRestricted,
			SharedResourceRole:         securityposture.SharedResourcesClient,
			CentralLogStrategy:         securityposture.CentralLogCentralized,
			TargetCentralRetentionDays: 90,
		},
	}
}

func TestOrganizationProfileStoreSavesListsLoadsAndVersionsProfiles(t *testing.T) {
	store, err := NewOrganizationProfileStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt: %v", err)
	}

	first := validStoredOrganizationProfile()
	saved, err := store.Save(first)
	if err != nil {
		t.Fatalf("Save first version: %v", err)
	}
	if saved.Profile.ID != first.ID || saved.Profile.Version != "1.0.0" || saved.UpdatedAt.IsZero() {
		t.Fatalf("saved record = %#v", saved)
	}

	again, err := store.Save(first)
	if err != nil {
		t.Fatalf("re-saving identical version must be idempotent: %v", err)
	}
	if !reflect.DeepEqual(again.Profile, saved.Profile) {
		t.Fatalf("idempotent save changed profile: %#v", again)
	}

	second := first
	second.Version = "1.1.0"
	second.Context.TargetCentralRetentionDays = 180
	if _, err := store.Save(second); err != nil {
		t.Fatalf("Save second version: %v", err)
	}

	records, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(records) != 2 || records[0].Profile.Version != "1.1.0" || records[1].Profile.Version != "1.0.0" {
		t.Fatalf("versioned list = %#v", records)
	}

	loaded, err := store.Get(first.ID, "1.0.0")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !reflect.DeepEqual(loaded.Profile, first) {
		t.Fatalf("loaded profile = %#v, want %#v", loaded.Profile, first)
	}
}

func TestOrganizationProfileStoreRejectsChangingAnExistingVersion(t *testing.T) {
	store, err := NewOrganizationProfileStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt: %v", err)
	}
	profile := validStoredOrganizationProfile()
	if _, err := store.Save(profile); err != nil {
		t.Fatalf("Save: %v", err)
	}

	profile.Context.RemovableMediaPolicy = securityposture.RemovableMediaBlocked
	if _, err := store.Save(profile); !errors.Is(err, ErrOrganizationProfileVersionConflict) {
		t.Fatalf("Save changed same version error = %v, want version conflict", err)
	}
}

func TestOrganizationProfileStoreImportUsesStrictContractValidation(t *testing.T) {
	store, err := NewOrganizationProfileStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt: %v", err)
	}
	profile := validStoredOrganizationProfile()
	raw, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		t.Fatalf("marshal profile: %v", err)
	}

	record, err := store.Import(raw)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if !reflect.DeepEqual(record.Profile, profile) {
		t.Fatalf("imported profile = %#v", record.Profile)
	}

	invalidUTF8 := append(append([]byte(nil), raw...), 0xff)
	if _, err := store.Import(invalidUTF8); err == nil {
		t.Fatal("Import accepted invalid UTF-8")
	}
		duplicateKey := bytes.Replace(raw, []byte("\"id\":"), []byte("\"id\":\"shadow\",\"id\":"), 1)
	if _, err := store.Import(duplicateKey); err == nil {
		t.Fatal("Import accepted a duplicate JSON key")
	}
	extraValue := append(append([]byte(nil), raw...), []byte("{}")...)
	if _, err := store.Import(extraValue); err == nil {
		t.Fatal("Import accepted an additional JSON value")
	}
	oversized := bytes.Repeat([]byte("x"), securityposture.MaxOrganizationProfileBytes+1)
	if _, err := store.Import(oversized); err == nil {
		t.Fatal("Import accepted an oversized profile")
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode test fixture: %v", err)
	}
	decoded["unexpected_property"] = true
	withUnknownProperty, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("marshal unknown-property fixture: %v", err)
	}
	if _, err := store.Import(withUnknownProperty); err == nil {
		t.Fatal("Import accepted an unknown root property")
	}

	delete(decoded, "unexpected_property")
	contextObject, ok := decoded["context"].(map[string]any)
	if !ok {
		t.Fatal("test fixture context is not an object")
	}
	delete(contextObject, "target_central_retention_days")
	missingRequiredProperty, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("marshal missing-property fixture: %v", err)
	}
	if _, err := store.Import(missingRequiredProperty); err == nil {
		t.Fatal("Import accepted a missing required context property")
	}
}

func TestOrganizationProfileStoreDeleteRemovesOnlySelectedVersion(t *testing.T) {
	store, err := NewOrganizationProfileStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt: %v", err)
	}
	profile := validStoredOrganizationProfile()
	if _, err := store.Save(profile); err != nil {
		t.Fatalf("Save: %v", err)
	}

	newer := profile
	newer.Version = "2.0.0"
	if _, err := store.Save(newer); err != nil {
		t.Fatalf("Save second: %v", err)
	}
	if err := store.Delete(profile.ID, "1.0.0"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get(profile.ID, "1.0.0"); !errors.Is(err, ErrOrganizationProfileRecordNotFound) {
		t.Fatalf("Get deleted version error = %v", err)
	}
	if _, err := store.Get(profile.ID, "2.0.0"); err != nil {
		t.Fatalf("newer version should remain: %v", err)
	}
	if err := store.Delete("../outside", "1.0.0"); !errors.Is(err, ErrOrganizationProfileRecordNotFound) {
		t.Fatalf("path traversal error = %v", err)
	}
}

func TestOrganizationProfileStoreUsesPrivateFilePermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "profiles")
	store, err := NewOrganizationProfileStoreAt(dir)
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt: %v", err)
	}
	profile := validStoredOrganizationProfile()
	if _, err := store.Save(profile); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if runtime.GOOS == "windows" {
		t.Skip("Windows ACLs are managed by the user profile directory")
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat directory: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != organizationProfileDirMode {
		t.Fatalf("directory permissions = %o, want %o", got, organizationProfileDirMode)
	}

	fileInfo, err := os.Stat(filepath.Join(dir, organizationProfileFilename(profile.ID, profile.Version)))
	if err != nil {
		t.Fatalf("Stat profile: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != organizationProfileFileMode {
		t.Fatalf("file permissions = %o, want %o", got, organizationProfileFileMode)
	}
}

func TestOrganizationProfileStoreRejectsSymlinkedProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on some Windows runners")
	}
	root := t.TempDir()
	storeDir := filepath.Join(root, "profiles")
	store, err := NewOrganizationProfileStoreAt(storeDir)
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt: %v", err)
	}

	outside := filepath.Join(root, "outside.json")
	if err := os.WriteFile(outside, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	link := filepath.Join(storeDir, organizationProfileFilename("company-workstation", "1.0.0"))
	if err := os.Symlink(outside, link); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	if _, err := store.Get("company-workstation", "1.0.0"); err == nil {
		t.Fatal("Get followed a symlinked profile")
	}
	if _, err := store.List(); err == nil {
		t.Fatal("List ignored a symlinked JSON entry")
	}
}

func TestOrganizationProfileStoreConcurrentIdenticalSavesAreSafe(t *testing.T) {
	store, err := NewOrganizationProfileStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt: %v", err)
	}
	profile := validStoredOrganizationProfile()

	var wait sync.WaitGroup
	errorsFound := make(chan error, 12)
	for range 12 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, saveErr := store.Save(profile)
			errorsFound <- saveErr
		}()
	}
	wait.Wait()
	close(errorsFound)
	for saveErr := range errorsFound {
		if saveErr != nil {
			t.Fatalf("concurrent identical Save: %v", saveErr)
		}
	}

	records, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("concurrent saves produced %d records, want 1", len(records))
	}
}

func TestOrganizationProfileStorePreventsCrossInstanceVersionOverwrite(t *testing.T) {
	directory := t.TempDir()
	firstStore, err := NewOrganizationProfileStoreAt(directory)
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt first: %v", err)
	}
	secondStore, err := NewOrganizationProfileStoreAt(directory)
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt second: %v", err)
	}

	first := validStoredOrganizationProfile()
	if _, err := firstStore.Save(first); err != nil {
		t.Fatalf("Save first version: %v", err)
	}
	modified := first
	modified.Context.RemovableMediaPolicy = securityposture.RemovableMediaBlocked
	if _, err := secondStore.Save(modified); !errors.Is(err, ErrOrganizationProfileVersionConflict) {
		t.Fatalf("second store overwrote an existing ID/version: %v", err)
	}
	loaded, err := secondStore.Get(first.ID, first.Version)
	if err != nil {
		t.Fatalf("Get original version: %v", err)
	}
	if loaded.Profile.Context.RemovableMediaPolicy != securityposture.RemovableMediaRestricted {
		t.Fatalf("stored version was replaced: %#v", loaded.Profile.Context)
	}
}
