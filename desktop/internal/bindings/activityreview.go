package bindings

import (
	"context"
	"sync"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type ActivityReviewBinding struct {
	mu      sync.RWMutex
	runner  coredesktop.ActivityReviewRunner
	service *coredesktop.ActivityReviewService
}

func NewActivityReviewBinding() *ActivityReviewBinding {
	return NewActivityReviewBindingWithRunner(coredesktop.NewNativeActivityReviewRunner())
}

func NewActivityReviewBindingWithRunner(runner coredesktop.ActivityReviewRunner) *ActivityReviewBinding {
	return &ActivityReviewBinding{runner: runner}
}

func (*ActivityReviewBinding) ServiceName() string {
	return "SOPTRAZ Field Activity Review"
}

func (binding *ActivityReviewBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()
	if binding.service != nil {
		return ErrBindingStarted
	}
	service, err := coredesktop.NewActivityReviewServiceWithContext(ctx, binding.runner)
	if err != nil {
		return err
	}
	binding.service = service
	return nil
}

func (binding *ActivityReviewBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	service := binding.service
	binding.service = nil
	binding.mu.Unlock()
	return service.Close()
}

func (binding *ActivityReviewBinding) StartActivityReview(intervalSeconds, limit int) (coredesktop.ActivityReviewJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.ActivityReviewJob{}, err
	}
	return service.StartActivityReview(intervalSeconds, limit)
}

func (binding *ActivityReviewBinding) GetActivityReviewJob(id string) (coredesktop.ActivityReviewJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.ActivityReviewJob{}, err
	}
	return service.GetActivityReviewJob(id)
}

func (binding *ActivityReviewBinding) CancelActivityReview(id string) error {
	service, err := binding.currentService()
	if err != nil {
		return err
	}
	return service.CancelActivityReview(id)
}

func (binding *ActivityReviewBinding) currentService() (*coredesktop.ActivityReviewService, error) {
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
