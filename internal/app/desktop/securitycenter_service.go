// Package desktop contains framework-independent services for the future
// SOPTRAZ Field desktop application.
package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	securityevidence "github.com/JavierGrecco/SOPTRAZ/internal/modules/securityevidence"
	securityposture "github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

const (
	securityCenterJobHistoryLimit = 10
	securityPostureTimeout        = 15 * time.Second
	securityEvidenceTimeout       = 30 * time.Second
)

var (
	ErrSecurityCenterRunnerRequired             = errors.New("se requiere un ejecutor del centro de seguridad")
	ErrSecurityCenterServiceClosed              = errors.New("el centro de seguridad de escritorio está cerrado")
	ErrSecurityCenterAlreadyRunning             = errors.New("ya hay una consulta del centro de seguridad en ejecución")
	ErrSecurityCenterJobNotFound                = errors.New("no se encontró la consulta del centro de seguridad")
	ErrSecurityCenterJobNotRunning              = errors.New("la consulta del centro de seguridad ya no está en curso")
	ErrSecurityCenterInvalidProfile             = errors.New("el perfil del centro de seguridad no es válido")
	ErrSecurityCenterInvalidOrganizationProfile = errors.New("el perfil empresarial del centro de seguridad no es válido")
	ErrSecurityCenterInvalidWindow              = errors.New("la ventana de evidencia debe estar entre 1 y 168 horas")
	ErrSecurityCenterInvalidLimit               = errors.New("el límite de evidencia debe estar entre 1 y 500 eventos")
	ErrSecurityCenterProcessConsentRequired     = errors.New("la captura de procesos requiere confirmación explícita de privacidad")
)

// SecurityCenterRequest selects an organization-confirmed role and a bounded
// historical window. OrganizationProfile is a declared business context, not
// verified endpoint state; it never changes audit policy. Process creation is
// opt-in because event 4688 can expose account and executable paths.
type SecurityCenterRequest struct {
	Profile                       string                               `json:"profile"`
	OrganizationProfile           *securityposture.OrganizationProfile `json:"organization_profile,omitempty"`
	WindowHours                   int                                  `json:"window_hours"`
	Limit                         int                                  `json:"limit"`
	IncludeProcesses              bool                                 `json:"include_processes"`
	ProcessCollectionAcknowledged bool                                 `json:"process_collection_acknowledged"`
}

// NormalizeSecurityCenterRequest applies conservative defaults and rejects
// requests that would exceed the report modules' supported bounds.
func NormalizeSecurityCenterRequest(request SecurityCenterRequest) (SecurityCenterRequest, error) {
	if request.OrganizationProfile != nil {
		if err := request.OrganizationProfile.Validate(); err != nil {
			return SecurityCenterRequest{}, ErrSecurityCenterInvalidOrganizationProfile
		}
		if request.Profile != "" && request.Profile != request.OrganizationProfile.BaseProfile {
			return SecurityCenterRequest{}, ErrSecurityCenterInvalidOrganizationProfile
		}
		profileCopy := *request.OrganizationProfile
		profileCopy.Controls = append([]securityposture.OrganizationControlIntent(nil), request.OrganizationProfile.Controls...)
		request.OrganizationProfile = &profileCopy
		request.Profile = profileCopy.BaseProfile
	} else if request.Profile == "" {
		request.Profile = securityposture.ProfileWorkstationStandard
	}
	if !securityposture.ValidProfile(request.Profile) {
		return SecurityCenterRequest{}, ErrSecurityCenterInvalidProfile
	}
	if request.WindowHours == 0 {
		request.WindowHours = securityevidence.DefaultWindowHours
	}
	if request.WindowHours < securityevidence.MinWindowHours || request.WindowHours > securityevidence.MaxWindowHours {
		return SecurityCenterRequest{}, ErrSecurityCenterInvalidWindow
	}
	if request.Limit == 0 {
		request.Limit = securityevidence.DefaultLimit
	}
	if request.Limit < securityevidence.MinLimit || request.Limit > securityevidence.MaxLimit {
		return SecurityCenterRequest{}, ErrSecurityCenterInvalidLimit
	}
	if request.IncludeProcesses && !request.ProcessCollectionAcknowledged {
		return SecurityCenterRequest{}, ErrSecurityCenterProcessConsentRequired
	}
	if !request.IncludeProcesses {
		request.ProcessCollectionAcknowledged = false
	}
	return request, nil
}

// SecurityCenterReport keeps current configuration and retained history as
// separate evidence sources. A configured policy does not recreate events
// that were never generated or were already overwritten.
type SecurityCenterReport struct {
	GeneratedAt        time.Time               `json:"generated_at"`
	Request            SecurityCenterRequest   `json:"request"`
	CurrentPosture     securityposture.Report  `json:"current_posture"`
	HistoricalEvidence securityevidence.Report `json:"historical_evidence"`
}

// SecurityCenterRunner is the application boundary for the two read-only
// security reports. Tests can replace it without invoking platform APIs.
type SecurityCenterRunner interface {
	Collect(context.Context, SecurityCenterRequest) SecurityCenterReport
}

type SecurityCenterJobStatus string

const (
	SecurityCenterJobRunning   SecurityCenterJobStatus = "running"
	SecurityCenterJobCompleted SecurityCenterJobStatus = "completed"
	SecurityCenterJobCancelled SecurityCenterJobStatus = "cancelled"
)

// SecurityCenterJob is a bounded in-memory snapshot for a future desktop UI.
type SecurityCenterJob struct {
	ID         string                  `json:"id"`
	Status     SecurityCenterJobStatus `json:"status"`
	StartedAt  time.Time               `json:"started_at"`
	FinishedAt *time.Time              `json:"finished_at,omitempty"`
	Report     *SecurityCenterReport   `json:"report,omitempty"`
}

// SecurityCenterService runs one local security-center collection at a time
// and retains at most ten jobs in memory. It never persists or exports reports.
type SecurityCenterService struct {
	mu           sync.Mutex
	runner       SecurityCenterRunner
	ctx          context.Context
	cancel       context.CancelFunc
	activeID     string
	activeCancel context.CancelFunc
	jobs         map[string]SecurityCenterJob
	order        []string
	closed       bool
}

func NewSecurityCenterService(runner SecurityCenterRunner) (*SecurityCenterService, error) {
	return NewSecurityCenterServiceWithContext(context.Background(), runner)
}

func NewSecurityCenterServiceWithContext(parent context.Context, runner SecurityCenterRunner) (*SecurityCenterService, error) {
	if runner == nil {
		return nil, ErrSecurityCenterRunnerRequired
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &SecurityCenterService{
		runner: runner,
		ctx:    ctx,
		cancel: cancel,
		jobs:   make(map[string]SecurityCenterJob),
	}, nil
}

// NewNativeSecurityCenterRunner wires the existing native, read-only report
// providers. Unsupported operating systems remain explicitly unsupported.
func NewNativeSecurityCenterRunner() SecurityCenterRunner {
	return nativeSecurityCenterRunner{}
}

type nativeSecurityCenterRunner struct{}

func (nativeSecurityCenterRunner) Collect(ctx context.Context, request SecurityCenterRequest) SecurityCenterReport {
	if ctx == nil {
		ctx = context.Background()
	}

	var posture securityposture.Report
	var evidence securityevidence.Report
	var wait sync.WaitGroup

	wait.Add(2)
	go func() {
		defer wait.Done()
		sourceCtx, cancel := context.WithTimeout(ctx, securityPostureTimeout)
		defer cancel()
		if request.OrganizationProfile == nil {
			posture = securityposture.Collect(sourceCtx, securityposture.NewNativeProvider(), request.Profile)
		} else {
			collected, err := securityposture.CollectForOrganization(sourceCtx, securityposture.NewNativeProvider(), *request.OrganizationProfile)
			if err != nil {
				posture = securityposture.Collect(sourceCtx, nil, request.Profile)
				posture.Warnings = append(posture.Warnings, "El perfil empresarial no pudo validarse para esta consulta.")
			} else {
				posture = collected
			}
		}
	}()
	go func() {
		defer wait.Done()
		sourceCtx, cancel := context.WithTimeout(ctx, securityEvidenceTimeout)
		defer cancel()
		evidence = securityevidence.Collect(
			sourceCtx,
			securityevidence.NewNativeProvider(),
			request.WindowHours,
			request.Limit,
			request.Profile,
			request.IncludeProcesses,
		)
	}()
	wait.Wait()

	return SecurityCenterReport{
		GeneratedAt:        time.Now().UTC().Round(0),
		Request:            request,
		CurrentPosture:     posture,
		HistoricalEvidence: evidence,
	}
}

// StartSecurityCenter begins a bounded local collection and returns its job ID.
func (service *SecurityCenterService) StartSecurityCenter(request SecurityCenterRequest) (SecurityCenterJob, error) {
	if service == nil {
		return SecurityCenterJob{}, ErrSecurityCenterServiceClosed
	}
	normalized, err := NormalizeSecurityCenterRequest(request)
	if err != nil {
		return SecurityCenterJob{}, err
	}
	id, err := newSecurityCenterJobID()
	if err != nil {
		return SecurityCenterJob{}, err
	}

	service.mu.Lock()
	if service.closed {
		service.mu.Unlock()
		return SecurityCenterJob{}, ErrSecurityCenterServiceClosed
	}
	if service.activeID != "" {
		service.mu.Unlock()
		return SecurityCenterJob{}, ErrSecurityCenterAlreadyRunning
	}

	ctx, cancel := context.WithCancel(service.ctx)
	job := SecurityCenterJob{
		ID:        id,
		Status:    SecurityCenterJobRunning,
		StartedAt: time.Now().UTC().Round(0),
	}
	service.jobs[id] = job
	service.order = append(service.order, id)
	service.activeID = id
	service.activeCancel = cancel
	service.pruneHistoryLocked()
	service.mu.Unlock()

	go service.collect(ctx, id, normalized, cancel)
	return job, nil
}

func (service *SecurityCenterService) GetSecurityCenterJob(id string) (SecurityCenterJob, error) {
	if service == nil {
		return SecurityCenterJob{}, ErrSecurityCenterServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()

	job, ok := service.jobs[id]
	if !ok {
		return SecurityCenterJob{}, ErrSecurityCenterJobNotFound
	}
	return cloneSecurityCenterJob(job), nil
}

func (service *SecurityCenterService) CancelSecurityCenter(id string) error {
	if service == nil {
		return ErrSecurityCenterServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()

	if service.closed {
		return ErrSecurityCenterServiceClosed
	}
	job, ok := service.jobs[id]
	if !ok {
		return ErrSecurityCenterJobNotFound
	}
	if job.Status != SecurityCenterJobRunning || service.activeID != id || service.activeCancel == nil {
		return ErrSecurityCenterJobNotRunning
	}
	service.activeCancel()
	return nil
}

// Close cancels active work and prevents new requests. It does not wait for a
// platform API call that may not return immediately after context cancellation.
func (service *SecurityCenterService) Close() error {
	if service == nil {
		return nil
	}
	service.mu.Lock()
	defer service.mu.Unlock()

	if service.closed {
		return nil
	}
	service.closed = true
	service.cancel()
	if service.activeCancel != nil {
		service.activeCancel()
	}
	return nil
}

func (service *SecurityCenterService) collect(ctx context.Context, id string, request SecurityCenterRequest, cancel context.CancelFunc) {
	report := service.runner.Collect(ctx, request)
	wasCancelled := ctx.Err() != nil
	cancel()
	finished := time.Now().UTC().Round(0)

	service.mu.Lock()
	defer service.mu.Unlock()

	job, ok := service.jobs[id]
	if !ok {
		return
	}
	job.Report = &report
	job.FinishedAt = &finished
	if wasCancelled {
		job.Status = SecurityCenterJobCancelled
	} else {
		job.Status = SecurityCenterJobCompleted
	}
	service.jobs[id] = job

	if service.activeID == id {
		service.activeID = ""
		service.activeCancel = nil
	}
	service.pruneHistoryLocked()
}

func (service *SecurityCenterService) pruneHistoryLocked() {
	for len(service.order) > securityCenterJobHistoryLimit {
		removeAt := -1
		for index, id := range service.order {
			job := service.jobs[id]
			if id != service.activeID && job.FinishedAt != nil {
				removeAt = index
				break
			}
		}
		if removeAt < 0 {
			return
		}
		id := service.order[removeAt]
		delete(service.jobs, id)
		service.order = append(service.order[:removeAt], service.order[removeAt+1:]...)
	}
}

func cloneSecurityCenterJob(job SecurityCenterJob) SecurityCenterJob {
	if job.FinishedAt != nil {
		finished := *job.FinishedAt
		job.FinishedAt = &finished
	}
	if job.Report != nil {
		report := cloneSecurityCenterReport(*job.Report)
		job.Report = &report
	}
	return job
}

func cloneSecurityCenterReport(report SecurityCenterReport) SecurityCenterReport {
	if report.Request.OrganizationProfile != nil {
		profileCopy := *report.Request.OrganizationProfile
		profileCopy.Controls = append([]securityposture.OrganizationControlIntent(nil), report.Request.OrganizationProfile.Controls...)
		report.Request.OrganizationProfile = &profileCopy
	}
	if report.CurrentPosture.OrganizationProfile != nil {
		profileCopy := *report.CurrentPosture.OrganizationProfile
		report.CurrentPosture.OrganizationProfile = &profileCopy
	}
	report.CurrentPosture.Warnings = append([]string(nil), report.CurrentPosture.Warnings...)
	report.CurrentPosture.Controls = append([]securityposture.Control(nil), report.CurrentPosture.Controls...)
	report.CurrentPosture.OrganizationContextConsiderations = append([]securityposture.OrganizationContextConsideration(nil), report.CurrentPosture.OrganizationContextConsiderations...)
	for index := range report.CurrentPosture.OrganizationContextConsiderations {
		consideration := &report.CurrentPosture.OrganizationContextConsiderations[index]
		consideration.ValidationSteps = append([]string(nil), consideration.ValidationSteps...)
		consideration.RelatedControls = append([]string(nil), consideration.RelatedControls...)
	}
	for index := range report.CurrentPosture.Controls {
		control := &report.CurrentPosture.Controls[index]
		control.SuccessAudited = cloneBool(control.SuccessAudited)
		control.FailureAudited = cloneBool(control.FailureAudited)
		control.SuggestedSuccessAudit = cloneBool(control.SuggestedSuccessAudit)
		control.SuggestedFailureAudit = cloneBool(control.SuggestedFailureAudit)
	}

	report.HistoricalEvidence.EventIDsQueried = append([]uint32(nil), report.HistoricalEvidence.EventIDsQueried...)
	report.HistoricalEvidence.Warnings = append([]securityevidence.Warning(nil), report.HistoricalEvidence.Warnings...)
	report.HistoricalEvidence.Events = append([]securityevidence.Event(nil), report.HistoricalEvidence.Events...)
	report.HistoricalEvidence.OldestEventAt = cloneTime(report.HistoricalEvidence.OldestEventAt)
	report.HistoricalEvidence.NewestEventAt = cloneTime(report.HistoricalEvidence.NewestEventAt)
	for index := range report.HistoricalEvidence.Events {
		event := &report.HistoricalEvidence.Events[index]
		event.PreviousTime = cloneTime(event.PreviousTime)
		event.NewTime = cloneTime(event.NewTime)
		event.BootStartedAt = cloneTime(event.BootStartedAt)
		event.Actor = cloneSecurityIdentity(event.Actor)
		event.Target = cloneSecurityIdentity(event.Target)
		event.Member = cloneSecurityIdentity(event.Member)
		event.LogonType = cloneUint32(event.LogonType)
	}
	return report
}

func cloneSecurityIdentity(identity *securityevidence.Identity) *securityevidence.Identity {
	if identity == nil {
		return nil
	}
	copy := *identity
	return &copy
}

func cloneBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneUint32(value *uint32) *uint32 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func newSecurityCenterJobID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
