package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"runtime"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/activityreview"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processactivity"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/systemactivity"
)

const activityReviewJobHistoryLimit = 10

var (
	ErrActivityReviewRunnerRequired = errors.New("se requiere un ejecutor de orientación de actividad")
	ErrActivityReviewServiceClosed  = errors.New("el servicio de orientación está cerrado")
	ErrActivityReviewAlreadyRunning = errors.New("ya hay una orientación de actividad en ejecución")
	ErrActivityReviewJobNotFound    = errors.New("no se encontró la orientación de actividad")
	ErrActivityReviewJobNotRunning  = errors.New("la orientación de actividad ya no está en curso")
	ErrActivityReviewInterval       = errors.New("el intervalo debe estar entre 1 y 30 segundos")
	ErrActivityReviewLimit          = errors.New("el límite debe estar entre 1 y 100 procesos")
)

type ActivityReviewRunner interface {
	Collect(context.Context, time.Duration, int) activityreview.Report
}

type ActivityReviewRunnerFunc func(context.Context, time.Duration, int) activityreview.Report

func (runner ActivityReviewRunnerFunc) Collect(ctx context.Context, interval time.Duration, limit int) activityreview.Report {
	return runner(ctx, interval, limit)
}

type nativeActivityReviewRunner struct {
	system   systemactivity.Source
	process  processinventory.Source
	cpuCount int
}

func NewNativeActivityReviewRunner() ActivityReviewRunner {
	return nativeActivityReviewRunner{
		system:   systemactivity.NewNativeSource(),
		process:  processinventory.NewNativeSource(),
		cpuCount: runtime.NumCPU(),
	}
}

// Collect starts both native collectors concurrently so their measured windows
// can be compared by the activityreview package before any joint observation.
func (runner nativeActivityReviewRunner) Collect(ctx context.Context, interval time.Duration, limit int) activityreview.Report {
	var systemReport systemactivity.Report
	var processReport processactivity.Report
	var wait sync.WaitGroup
	wait.Add(2)
	go func() {
		defer wait.Done()
		systemReport = systemactivity.Collect(ctx, runner.system, interval)
	}()
	go func() {
		defer wait.Done()
		processReport = processactivity.Collect(ctx, runner.process, interval, runner.cpuCount, limit)
	}()
	wait.Wait()
	return activityreview.Analyze(systemReport, processReport)
}

type ActivityReviewJobStatus string

const (
	ActivityReviewJobRunning   ActivityReviewJobStatus = "running"
	ActivityReviewJobCompleted ActivityReviewJobStatus = "completed"
	ActivityReviewJobCancelled ActivityReviewJobStatus = "cancelled"
)

type ActivityReviewJob struct {
	ID              string                  `json:"id"`
	Status          ActivityReviewJobStatus `json:"status"`
	IntervalSeconds int                     `json:"interval_seconds"`
	Limit           int                     `json:"limit"`
	StartedAt       time.Time               `json:"started_at"`
	FinishedAt      *time.Time              `json:"finished_at,omitempty"`
	Report          *activityreview.Report  `json:"report,omitempty"`
}

type ActivityReviewService struct {
	mu           sync.Mutex
	runner       ActivityReviewRunner
	ctx          context.Context
	cancel       context.CancelFunc
	activeID     string
	activeCancel context.CancelFunc
	jobs         map[string]ActivityReviewJob
	order        []string
	closed       bool
}

func NewActivityReviewService(runner ActivityReviewRunner) (*ActivityReviewService, error) {
	return NewActivityReviewServiceWithContext(context.Background(), runner)
}

func NewActivityReviewServiceWithContext(parent context.Context, runner ActivityReviewRunner) (*ActivityReviewService, error) {
	if runner == nil {
		return nil, ErrActivityReviewRunnerRequired
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &ActivityReviewService{runner: runner, ctx: ctx, cancel: cancel, jobs: make(map[string]ActivityReviewJob)}, nil
}

func (service *ActivityReviewService) StartActivityReview(intervalSeconds, limit int) (ActivityReviewJob, error) {
	if service == nil {
		return ActivityReviewJob{}, ErrActivityReviewServiceClosed
	}
	if intervalSeconds < int(systemactivity.MinInterval.Seconds()) || intervalSeconds > int(systemactivity.MaxInterval.Seconds()) {
		return ActivityReviewJob{}, ErrActivityReviewInterval
	}
	if limit < processinventory.MinLimit || limit > processinventory.MaxLimit {
		return ActivityReviewJob{}, ErrActivityReviewLimit
	}
	id, err := newActivityReviewJobID()
	if err != nil {
		return ActivityReviewJob{}, err
	}

	service.mu.Lock()
	if service.closed {
		service.mu.Unlock()
		return ActivityReviewJob{}, ErrActivityReviewServiceClosed
	}
	if service.activeID != "" {
		service.mu.Unlock()
		return ActivityReviewJob{}, ErrActivityReviewAlreadyRunning
	}
	interval := time.Duration(intervalSeconds) * time.Second
	ctx, cancel := context.WithTimeout(service.ctx, interval+45*time.Second)
	job := ActivityReviewJob{
		ID: id, Status: ActivityReviewJobRunning,
		IntervalSeconds: intervalSeconds, Limit: limit, StartedAt: time.Now().UTC(),
	}
	service.jobs[id] = job
	service.order = append(service.order, id)
	service.activeID = id
	service.activeCancel = cancel
	service.pruneHistoryLocked()
	service.mu.Unlock()

	go service.collect(ctx, id, cancel, interval, limit)
	return job, nil
}

func (service *ActivityReviewService) GetActivityReviewJob(id string) (ActivityReviewJob, error) {
	if service == nil {
		return ActivityReviewJob{}, ErrActivityReviewServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	job, ok := service.jobs[id]
	if !ok {
		return ActivityReviewJob{}, ErrActivityReviewJobNotFound
	}
	return cloneActivityReviewJob(job), nil
}

func (service *ActivityReviewService) CancelActivityReview(id string) error {
	if service == nil {
		return ErrActivityReviewServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.closed {
		return ErrActivityReviewServiceClosed
	}
	job, ok := service.jobs[id]
	if !ok {
		return ErrActivityReviewJobNotFound
	}
	if job.Status != ActivityReviewJobRunning || service.activeID != id || service.activeCancel == nil {
		return ErrActivityReviewJobNotRunning
	}
	service.activeCancel()
	return nil
}

func (service *ActivityReviewService) Close() error {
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

func (service *ActivityReviewService) collect(ctx context.Context, id string, cancel context.CancelFunc, interval time.Duration, limit int) {
	report := service.runner.Collect(ctx, interval, limit)
	wasCancelled := ctx.Err() != nil
	cancel()
	finished := time.Now().UTC()

	service.mu.Lock()
	defer service.mu.Unlock()
	job, ok := service.jobs[id]
	if !ok {
		return
	}
	if !wasCancelled && report.CollectionStatus == activityreview.CollectionOK {
		previous := service.previousActivityReviewReportsLocked(interval, limit)
		sequence := append(previous, report)
		report.Trend = activityreview.SummarizeTrend(sequence, 2*interval)
	} else {
		report.Trend = nil
	}
	reportCopy := cloneActivityReviewReport(report)
	job.Report = &reportCopy
	job.FinishedAt = &finished
	if wasCancelled {
		job.Status = ActivityReviewJobCancelled
	} else {
		job.Status = ActivityReviewJobCompleted
	}
	service.jobs[id] = job
	if service.activeID == id {
		service.activeID = ""
		service.activeCancel = nil
	}
	service.pruneHistoryLocked()
}

func (service *ActivityReviewService) previousActivityReviewReportsLocked(interval time.Duration, limit int) []activityreview.Report {
	reports := make([]activityreview.Report, 0, activityreview.MaximumTrendSamples-1)
	intervalSeconds := int(interval / time.Second)
	for index := len(service.order) - 2; index >= 0 && len(reports) < activityreview.MaximumTrendSamples-1; index-- {
		job, ok := service.jobs[service.order[index]]
		if !ok || job.Status != ActivityReviewJobCompleted || job.Report == nil ||
			job.IntervalSeconds != intervalSeconds || job.Limit != limit ||
			job.Report.CollectionStatus != activityreview.CollectionOK ||
			job.Report.Alignment.Status != activityreview.WindowComparable {
			break
		}
		reports = append(reports, *job.Report)
	}
	for left, right := 0, len(reports)-1; left < right; left, right = left+1, right-1 {
		reports[left], reports[right] = reports[right], reports[left]
	}
	return reports
}

func (service *ActivityReviewService) pruneHistoryLocked() {
	for len(service.order) > activityReviewJobHistoryLimit {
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

func cloneActivityReviewJob(job ActivityReviewJob) ActivityReviewJob {
	if job.FinishedAt != nil {
		finished := *job.FinishedAt
		job.FinishedAt = &finished
	}
	if job.Report != nil {
		report := cloneActivityReviewReport(*job.Report)
		job.Report = &report
	}
	return job
}

func cloneActivityReviewReport(report activityreview.Report) activityreview.Report {
	report.Measurements.CPUUtilizationPercent = cloneActivityReviewPercent(report.Measurements.CPUUtilizationPercent)
	report.Measurements.MemoryUsedPercent = cloneActivityReviewPercent(report.Measurements.MemoryUsedPercent)
	report.Measurements.SwapUsedPercent = cloneActivityReviewPercent(report.Measurements.SwapUsedPercent)
	report.Measurements.Disks = cloneActivityReviewDiskMeasurements(report.Measurements.Disks)
	report.Measurements.NetworkInterfaces = cloneActivityReviewNetworkMeasurements(report.Measurements.NetworkInterfaces)
	if report.Trend != nil {
		trend := *report.Trend
		trend.CPU = cloneActivityReviewMetricTrend(trend.CPU)
		trend.Memory = cloneActivityReviewMetricTrend(trend.Memory)
		trend.Swap = cloneActivityReviewMetricTrend(trend.Swap)
		trend.Disks = cloneActivityReviewDiskTrends(trend.Disks)
		trend.NetworkInterfaces = cloneActivityReviewNetworkTrends(trend.NetworkInterfaces)
		report.Trend = &trend
	}
	report.Observations = append([]activityreview.Observation(nil), report.Observations...)
	for index := range report.Observations {
		report.Observations[index].Processes = append([]activityreview.ObservedProcess(nil), report.Observations[index].Processes...)
	}
	report.Recommendations = append([]activityreview.Recommendation(nil), report.Recommendations...)
	for index := range report.Recommendations {
		report.Recommendations[index].Steps = append([]string(nil), report.Recommendations[index].Steps...)
	}
	report.Warnings = append([]activityreview.Warning(nil), report.Warnings...)
	return report
}

func cloneActivityReviewDiskMeasurements(items []systemactivity.DiskActivity) []systemactivity.DiskActivity {
	if items == nil {
		return nil
	}
	result := append([]systemactivity.DiskActivity(nil), items...)
	for index := range result {
		result[index].ReadBytesPerSecond = cloneActivityReviewPercent(result[index].ReadBytesPerSecond)
		result[index].WriteBytesPerSecond = cloneActivityReviewPercent(result[index].WriteBytesPerSecond)
		result[index].ReadOperationsPerSecond = cloneActivityReviewPercent(result[index].ReadOperationsPerSecond)
		result[index].WriteOperationsPerSecond = cloneActivityReviewPercent(result[index].WriteOperationsPerSecond)
		result[index].ReadTimeMSPerOperation = cloneActivityReviewPercent(result[index].ReadTimeMSPerOperation)
		result[index].WriteTimeMSPerOperation = cloneActivityReviewPercent(result[index].WriteTimeMSPerOperation)
	}
	return result
}

func cloneActivityReviewNetworkMeasurements(items []systemactivity.NetworkActivity) []systemactivity.NetworkActivity {
	if items == nil {
		return nil
	}
	result := append([]systemactivity.NetworkActivity(nil), items...)
	for index := range result {
		result[index].ReceiveBytesPerSecond = cloneActivityReviewPercent(result[index].ReceiveBytesPerSecond)
		result[index].SendBytesPerSecond = cloneActivityReviewPercent(result[index].SendBytesPerSecond)
		result[index].ReceivePacketsPerSecond = cloneActivityReviewPercent(result[index].ReceivePacketsPerSecond)
		result[index].SendPacketsPerSecond = cloneActivityReviewPercent(result[index].SendPacketsPerSecond)
	}
	return result
}

func cloneActivityReviewValueTrend(value *activityreview.ValueTrend) *activityreview.ValueTrend {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneActivityReviewDiskTrends(items []activityreview.DiskTrend) []activityreview.DiskTrend {
	if items == nil {
		return nil
	}
	result := append([]activityreview.DiskTrend(nil), items...)
	for index := range result {
		item := &result[index]
		item.ReadBytesPerSecond = cloneActivityReviewValueTrend(item.ReadBytesPerSecond)
		item.WriteBytesPerSecond = cloneActivityReviewValueTrend(item.WriteBytesPerSecond)
		item.ReadOperationsPerSecond = cloneActivityReviewValueTrend(item.ReadOperationsPerSecond)
		item.WriteOperationsPerSecond = cloneActivityReviewValueTrend(item.WriteOperationsPerSecond)
		item.ReadTimeMSPerOperation = cloneActivityReviewValueTrend(item.ReadTimeMSPerOperation)
		item.WriteTimeMSPerOperation = cloneActivityReviewValueTrend(item.WriteTimeMSPerOperation)
	}
	return result
}

func cloneActivityReviewNetworkTrends(items []activityreview.NetworkTrend) []activityreview.NetworkTrend {
	if items == nil {
		return nil
	}
	result := append([]activityreview.NetworkTrend(nil), items...)
	for index := range result {
		item := &result[index]
		item.ReceiveBytesPerSecond = cloneActivityReviewValueTrend(item.ReceiveBytesPerSecond)
		item.SendBytesPerSecond = cloneActivityReviewValueTrend(item.SendBytesPerSecond)
		item.ReceivePacketsPerSecond = cloneActivityReviewValueTrend(item.ReceivePacketsPerSecond)
		item.SendPacketsPerSecond = cloneActivityReviewValueTrend(item.SendPacketsPerSecond)
	}
	return result
}

func cloneActivityReviewPercent(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneActivityReviewMetricTrend(value *activityreview.MetricTrend) *activityreview.MetricTrend {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func newActivityReviewJobID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
