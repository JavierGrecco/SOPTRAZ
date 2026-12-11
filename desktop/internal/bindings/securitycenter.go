// Package bindings contains the deliberately small Wails-facing API.
// The framework adapter depends on SOPTRAZ's application services, not on CLI.
package bindings

import (
	"context"
	"sync"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	securityposture "github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// SecurityCenterBinding exposes current audit posture, retained historical
// evidence and the local library of reusable organization profiles.
type SecurityCenterBinding struct {
	mu           sync.RWMutex
	runner       coredesktop.SecurityCenterRunner
	service      *coredesktop.SecurityCenterService
	profileStore *coredesktop.OrganizationProfileStore
}

func NewSecurityCenterBinding() *SecurityCenterBinding {
	return NewSecurityCenterBindingWithRunner(coredesktop.NewNativeSecurityCenterRunner())
}

func NewSecurityCenterBindingWithRunner(runner coredesktop.SecurityCenterRunner) *SecurityCenterBinding {
	return &SecurityCenterBinding{runner: runner}
}

// NewSecurityCenterBindingWithProfileStore injects a local profile library.
// A nil store creates the default per-user configuration directory at startup.
func NewSecurityCenterBindingWithProfileStore(
	runner coredesktop.SecurityCenterRunner,
	store *coredesktop.OrganizationProfileStore,
) *SecurityCenterBinding {
	return &SecurityCenterBinding{runner: runner, profileStore: store}
}

func (*SecurityCenterBinding) ServiceName() string {
	return "SOPTRAZ Field Security Center"
}

func (binding *SecurityCenterBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()

	if binding.service != nil {
		return ErrBindingStarted
	}
	service, err := coredesktop.NewSecurityCenterServiceWithContext(ctx, binding.runner)
	if err != nil {
		return err
	}
	profileStore := binding.profileStore
	if profileStore == nil {
		profileStore, err = coredesktop.NewOrganizationProfileStore()
		if err != nil {
			_ = service.Close()
			return err
		}
	}
	binding.service = service
	binding.profileStore = profileStore
	return nil
}

func (binding *SecurityCenterBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	service := binding.service
	binding.service = nil
	binding.profileStore = nil
	binding.mu.Unlock()
	return service.Close()
}

// StartSecurityCenter starts a bounded local report. Event 4688 collection
// requires both IncludeProcesses and ProcessCollectionAcknowledged to be true.
func (binding *SecurityCenterBinding) StartSecurityCenter(
	request coredesktop.SecurityCenterRequest,
) (coredesktop.SecurityCenterJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.SecurityCenterJob{}, err
	}
	return service.StartSecurityCenter(request)
}

func (binding *SecurityCenterBinding) GetSecurityCenterJob(id string) (coredesktop.SecurityCenterJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.SecurityCenterJob{}, err
	}
	return service.GetSecurityCenterJob(id)
}

func (binding *SecurityCenterBinding) CancelSecurityCenter(id string) error {
	service, err := binding.currentService()
	if err != nil {
		return err
	}
	return service.CancelSecurityCenter(id)
}

// ListOrganizationProfiles returns locally stored, schema-validated versions.
func (binding *SecurityCenterBinding) ListOrganizationProfiles() ([]coredesktop.OrganizationProfileRecord, error) {
	store, err := binding.currentProfileStore()
	if err != nil {
		return nil, err
	}
	return store.List()
}

// SaveOrganizationProfile creates a new immutable local version. It never
// changes endpoint policies or marks a profile as approved.
func (binding *SecurityCenterBinding) SaveOrganizationProfile(
	profile securityposture.OrganizationProfile,
) (coredesktop.OrganizationProfileRecord, error) {
	store, err := binding.currentProfileStore()
	if err != nil {
		return coredesktop.OrganizationProfileRecord{}, err
	}
	return store.Save(profile)
}

// ImportOrganizationProfile validates a JSON contract before saving it locally.
func (binding *SecurityCenterBinding) ImportOrganizationProfile(rawJSON string) (coredesktop.OrganizationProfileRecord, error) {
	store, err := binding.currentProfileStore()
	if err != nil {
		return coredesktop.OrganizationProfileRecord{}, err
	}
	return store.Import([]byte(rawJSON))
}

// DeleteOrganizationProfile removes one explicitly selected version only.
func (binding *SecurityCenterBinding) DeleteOrganizationProfile(id, version string) error {
	store, err := binding.currentProfileStore()
	if err != nil {
		return err
	}
	return store.Delete(id, version)
}

func (binding *SecurityCenterBinding) currentProfileStore() (*coredesktop.OrganizationProfileStore, error) {
	if binding == nil {
		return nil, ErrBindingNotStarted
	}
	binding.mu.RLock()
	defer binding.mu.RUnlock()
	if binding.profileStore == nil {
		return nil, ErrBindingNotStarted
	}
	return binding.profileStore, nil
}

func (binding *SecurityCenterBinding) currentService() (*coredesktop.SecurityCenterService, error) {
	if binding == nil {
		return nil, ErrBindingNotStarted
	}
	binding.mu.RLock()
	defer binding.mu.RUnlock()
	if binding.service == nil {
		return nil, ErrBindingNotStarted
	}
	return binding.service, nil
}
