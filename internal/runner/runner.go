package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/moby/moby/client"
	"github.com/robfig/cron/v3"

	"github.com/polarfoxDev/marina/internal/backend"
	"github.com/polarfoxDev/marina/internal/database"
	"github.com/polarfoxDev/marina/internal/logging"
	"github.com/polarfoxDev/marina/internal/model"
)

type cleanupFunc func()

type Runner struct {
	Cron            *cron.Cron
	BackupInstances map[model.InstanceID]backend.Backend // keyed by destination ID
	Docker          *client.Client
	Logger          *logging.Logger
	DB              *database.DB // Database for persistent job status tracking
	HostBackupPath  string       // Actual host path where /backup is mounted from
	NodeName        string       // This node's name, recorded on every snapshot

	// Track scheduled jobs for dynamic updates
	scheduledJobs map[model.InstanceID]cron.EntryID                 // instance ID -> cron entry ID
	jobs          map[model.InstanceID]model.InstanceBackupSchedule // instance ID -> backup job config

	mu       sync.Mutex                // guards jobs (writes), running and stopping
	running  map[model.InstanceID]bool // instances with a backup currently in progress
	stopping bool                      // set by Stop; no new backups start afterwards

	// baseCtx is the parent of every backup's context. Stop cancels it so
	// running backups abort promptly (and run their cleanups, which restart
	// stopped containers) instead of being killed mid-way.
	baseCtx    context.Context
	cancelBase context.CancelFunc
	wg         sync.WaitGroup // running backups
}

func New(instances map[model.InstanceID]backend.Backend, docker *client.Client, logger *logging.Logger, db *database.DB, hostBackupPath, nodeName string) *Runner {
	baseCtx, cancelBase := context.WithCancel(context.Background())
	return &Runner{
		baseCtx:         baseCtx,
		cancelBase:      cancelBase,
		Cron:            cron.New(cron.WithParser(cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow))),
		BackupInstances: instances,
		Docker:          docker,
		Logger:          logger,
		DB:              db,
		HostBackupPath:  hostBackupPath,
		NodeName:        nodeName,
		scheduledJobs:   make(map[model.InstanceID]cron.EntryID),
		jobs:            make(map[model.InstanceID]model.InstanceBackupSchedule),
		running:         make(map[model.InstanceID]bool),
	}
}

func (r *Runner) ScheduleBackup(backupSchedule model.InstanceBackupSchedule) error {
	// Check if already scheduled
	if existingEntry, ok := r.scheduledJobs[backupSchedule.InstanceID]; ok {
		// Check if schedule or config changed
		if existing, found := r.jobs[backupSchedule.InstanceID]; found {
			if existing.ScheduleCron == backupSchedule.ScheduleCron && jobsEqual(existing, backupSchedule) {
				// No changes, skip
				return nil
			}
		}
		// Remove old entry
		r.Cron.Remove(existingEntry)
		delete(r.scheduledJobs, backupSchedule.InstanceID)
	}

	// Schedule new job
	instanceID := backupSchedule.InstanceID
	entryID, err := r.Cron.AddFunc(backupSchedule.ScheduleCron, func() {
		r.runJob(instanceID, "scheduled")
	})
	if err != nil {
		return err
	}

	r.scheduledJobs[backupSchedule.InstanceID] = entryID
	r.mu.Lock()
	r.jobs[backupSchedule.InstanceID] = backupSchedule
	r.mu.Unlock()

	nextRunTime := r.getNextRunTime(backupSchedule.InstanceID)
	// Update next run time in DB
	if r.DB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := r.DB.UpdateNextRunTime(ctx, string(backupSchedule.InstanceID), nextRunTime); err != nil {
			r.Logger.Warn("failed to update next run time for instance %s: %v", backupSchedule.InstanceID, err)
		}
	}

	return nil
}

// RemoveJob removes a scheduled backup job for an instance
func (r *Runner) RemoveJob(instanceID model.InstanceID) {
	if entryID, ok := r.scheduledJobs[instanceID]; ok {
		r.Cron.Remove(entryID)
		delete(r.scheduledJobs, instanceID)

		if r.DB != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := r.DB.ArchiveInstance(ctx, string(instanceID)); err != nil {
				r.Logger.Warn("failed to archive job status for instance %s: %v", instanceID, err)
			}
		}

		r.mu.Lock()
		delete(r.jobs, instanceID)
		r.mu.Unlock()
	}
}

// SyncBackups updates the scheduler with a new set of discovered backups
// Adds new backups, removes deleted ones, and updates changed ones
func (r *Runner) SyncBackups(newBackups []model.InstanceBackupSchedule) {
	r.Logger.Info("syncing %d discovered instance backups...", len(newBackups))
	newSet := make(map[model.InstanceID]model.InstanceBackupSchedule)
	for _, j := range newBackups {
		newSet[j.InstanceID] = j
	}

	if r.DB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.DB.AddOrUpdateSchedules(ctx, newSet); err != nil {
			r.Logger.Warn("failed to update schedules: %v", err)
		}
	}

	// Remove jobs that no longer exist
	for id := range r.jobs {
		if _, exists := newSet[id]; !exists {
			r.Logger.Info("removing instance job %s (no longer exists)", id)
			r.RemoveJob(id)
		}
	}

	// Add or update jobs
	for id, job := range newSet {
		// Validate instance exists
		if _, ok := r.BackupInstances[job.InstanceID]; !ok {
			r.Logger.Warn("instance job %s references unknown instance, skipping", id)
			continue
		}

		// Check if it's new or changed BEFORE scheduling
		existing, found := r.jobs[id]
		isNew := !found
		isChanged := found && !jobsEqual(existing, job)

		if err := r.ScheduleBackup(job); err != nil {
			r.Logger.Error("schedule instance %s: %v", id, err)
		} else {
			// Only log if it's new or changed
			if isNew || isChanged {
				r.Logger.Info("scheduled instance %s (%d targets, schedule: %s)", id, len(job.Targets), job.ScheduleCron)
			}
		}
	}
}

// jobsEqual checks if two instance backup jobs are functionally equivalent
func jobsEqual(a, b model.InstanceBackupSchedule) bool {
	if a.ScheduleCron != b.ScheduleCron || len(a.Targets) != len(b.Targets) {
		return false
	}

	// Compare targets (simplified - just check IDs and key fields)
	aIDs := make(map[string]bool)
	for _, t := range a.Targets {
		aIDs[t.ID] = true
	}
	for _, t := range b.Targets {
		if !aIDs[t.ID] {
			return false
		}
	}

	return true
}
func (r *Runner) Start() { r.Cron.Start() }

// Stop stops scheduling new backups, cancels running ones and waits until
// they have finished their cleanup (restarting any containers they stopped)
// or ctx expires. It returns ctx.Err() if backups were still running then.
func (r *Runner) Stop(ctx context.Context) error {
	r.mu.Lock()
	r.stopping = true
	r.mu.Unlock()

	r.Cron.Stop()
	r.cancelBase()

	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// runJob runs the backup for a configured instance, unless a run for that
// instance is already in progress. trigger ("scheduled" or "manual") is only
// used for logging. It blocks until the backup finishes.
func (r *Runner) runJob(instanceID model.InstanceID, trigger string) {
	r.mu.Lock()
	job, ok := r.jobs[instanceID]
	if !ok {
		r.mu.Unlock()
		r.Logger.Warn("%s backup requested for unknown instance %s, ignoring", trigger, instanceID)
		return
	}
	if r.stopping {
		r.mu.Unlock()
		r.Logger.Warn("%s backup for instance %s skipped: marina is shutting down", trigger, instanceID)
		return
	}
	if r.running[instanceID] {
		r.mu.Unlock()
		r.Logger.Warn("%s backup for instance %s skipped: a backup is already running", trigger, instanceID)
		return
	}
	r.running[instanceID] = true
	r.wg.Add(1) // under mu, so Stop can't miss a backup that is starting
	r.mu.Unlock()

	defer func() {
		r.mu.Lock()
		delete(r.running, instanceID)
		r.mu.Unlock()
		r.wg.Done()
	}()

	ctx, cancel := context.WithTimeout(r.baseCtx, 12*time.Hour)
	defer cancel()

	// Create job status first to get IDs for logger
	var jobStatusID, jobStatusIID int
	if r.DB != nil {
		jobStatus, err := r.DB.ScheduleNewJob(ctx, string(instanceID))
		if err != nil {
			r.Logger.Error("failed to create job status: %v", err)
			return
		}
		jobStatusID = jobStatus.ID
		jobStatusIID = jobStatus.IID
	}

	// Create instance-level logger with job status IDs
	instanceLogger := r.Logger.NewJobLogger(string(instanceID), jobStatusID, jobStatusIID)

	instanceLogger.Info("instance backup started (%s, %d targets)", trigger, len(job.Targets))
	startTime := time.Now()

	if err := r.runInstanceBackup(ctx, job, jobStatusID, instanceLogger); err != nil {
		instanceLogger.Error("instance backup failed: %v", err)
	} else {
		instanceLogger.Info("instance backup completed (duration: %v)", time.Since(startTime))
	}
}

// TriggerNow starts a backup for a configured instance in the background,
// outside its cron schedule. If a backup for the instance is already running,
// the request is logged and skipped.
func (r *Runner) TriggerNow(instanceID model.InstanceID) {
	go r.runJob(instanceID, "manual")
}

// WatchTriggers polls the database for manual "run now" requests (queued by
// the API process) until ctx is cancelled, and starts a backup for each.
func (r *Runner) WatchTriggers(ctx context.Context, interval time.Duration) {
	if r.DB == nil {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ids, err := r.DB.ClaimBackupTriggers(claimCtx)
		cancel()
		if err != nil {
			r.Logger.Warn("failed to read manual backup requests: %v", err)
			continue
		}
		for _, id := range ids {
			r.Logger.Info("manual backup requested for instance %s", id)
			r.TriggerNow(model.InstanceID(id))
		}
	}
}

// getNextRunTime retrieves the next scheduled run time for an instance from the cron entry
func (r *Runner) getNextRunTime(instanceID model.InstanceID) *time.Time {
	if entryID, ok := r.scheduledJobs[instanceID]; ok {
		entry := r.Cron.Entry(entryID)
		if !entry.Next.IsZero() {
			return &entry.Next
		}
	}
	return nil
}

// updateJobStatus is a helper to update job status in the database
func (r *Runner) updateJobStatus(ctx context.Context, jobStatusID int, updateFn func(*model.JobStatus)) error {
	if r.DB == nil {
		return nil
	}

	jobStatus, err := r.DB.GetJobByID(ctx, jobStatusID)
	if err != nil {
		return fmt.Errorf("failed to get job status: %w", err)
	}
	if jobStatus == nil {
		return fmt.Errorf("job status not found for ID %d", jobStatusID)
	}

	updateFn(jobStatus)

	if err := r.DB.UpdateJobStatus(ctx, jobStatus); err != nil {
		return fmt.Errorf("failed to update job status: %w", err)
	}

	return nil
}

// runInstanceBackup executes all backups for an instance in a single backend operation
func (r *Runner) runInstanceBackup(ctx context.Context, job model.InstanceBackupSchedule, jobStatusID int, instanceLogger *logging.JobLogger) error {
	dest, ok := r.BackupInstances[job.InstanceID]
	if !ok {
		return fmt.Errorf("instance %q not found", job.InstanceID)
	}

	nextRunTime := r.getNextRunTime(job.InstanceID)
	// Update next run time in DB (best effort - don't block backup on DB issues)
	if r.DB != nil {
		dbCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := r.DB.UpdateNextRunTime(dbCtx, string(job.InstanceID), nextRunTime); err != nil {
			r.Logger.Warn("failed to update next run time for instance %s: %v", job.InstanceID, err)
		}
	}

	startTime := time.Now()

	// Update job status to in-progress
	if err := r.updateJobStatus(ctx, jobStatusID, func(status *model.JobStatus) {
		status.Status = model.StatusInProgress
		status.LastStartedAt = &startTime
		status.LastTargetsTotal = len(job.Targets)
	}); err != nil {
		return err
	}

	// Execute beforeBackup hooks if any
	for _, hook := range job.BeforeBackup {
		if err := r.executeHook(ctx, hook, instanceLogger); err != nil {
			instanceLogger.Error("beforeBackup hook failed: %v", err)
			r.updateJobStatus(ctx, jobStatusID, func(status *model.JobStatus) {
				status.Status = model.StatusFailed
				now := time.Now()
				status.LastCompletedAt = &now
				status.LastTargetsSuccessful = 0
			})
			return fmt.Errorf("beforeBackup hook failed: %w", err)
		} else {
			instanceLogger.Info("beforeBackup hook completed successfully")
		}
	}

	// Use instance start time as timestamp for all staged paths
	timestamp := startTime.Format("20060102-150405")

	// Create staging directory path for this backup run (inside container: /backup/...)
	instanceStagingDir := filepath.Join("/backup", string(job.InstanceID), timestamp)

	var artifacts []backend.Artifact

	// Track cleanup functions to defer
	var cleanups []cleanupFunc
	defer func() {
		// Run target-specific cleanups first (container restarts, temp file removal)
		for _, cleanup := range cleanups {
			cleanup()
		}
		// Then remove the entire instance timestamp staging directory
		if err := os.RemoveAll(instanceStagingDir); err != nil {
			instanceLogger.Warn("failed to remove staging directory %s: %v", instanceStagingDir, err)
		} else {
			instanceLogger.Debug("removed staging directory: %s", instanceStagingDir)
		}
	}()

	// Track failed targets
	var failedTargets []string

	// Process each target and collect staged paths
	for _, target := range job.Targets {
		// Create target-specific logger for detailed logs
		targetLogger := instanceLogger.WithTarget(target.ID)
		targetLogger.Info("staging %s: %s", target.Type, target.Name)

		switch target.Type {
		case model.TargetVolume:
			_, cleanup, err := r.stageVolume(ctx, string(job.InstanceID), timestamp, target, targetLogger)
			if err != nil {
				targetLogger.Warn("failed to stage volume: %v", err)
				failedTargets = append(failedTargets, fmt.Sprintf("volume:%s", target.Name))
				continue // Skip this target but continue with others
			}
			targetLogger.Info("volume staged successfully")
			artifacts = append(artifacts, backend.Artifact{
				Type: target.Type,
				Name: target.Name,
				Root: filepath.Join("/backup", string(job.InstanceID), timestamp, "volume", target.Name),
			})
			if cleanup != nil {
				cleanups = append(cleanups, cleanup)
			}

		case model.TargetDB:
			_, cleanup, err := r.stageDatabase(ctx, string(job.InstanceID), timestamp, target, targetLogger)
			if err != nil {
				targetLogger.Warn("failed to stage database: %v", err)
				failedTargets = append(failedTargets, fmt.Sprintf("db:%s", target.Name))
				continue // Skip this target but continue with others
			}
			targetLogger.Info("database dump completed successfully")
			artifacts = append(artifacts, backend.Artifact{
				Type: target.Type,
				Name: target.Name,
				Root: filepath.Join("/backup", string(job.InstanceID), timestamp, "db", target.Name),
			})
			if cleanup != nil {
				cleanups = append(cleanups, cleanup)
			}

		default:
			targetLogger.Warn("unknown target type: %s", target.Type)
			failedTargets = append(failedTargets, fmt.Sprintf("%s:%s", target.Type, target.Name))
			continue
		}
	}
	// Check if all targets failed
	if len(artifacts) == 0 {
		if err := r.updateJobStatus(ctx, jobStatusID, func(status *model.JobStatus) {
			status.Status = model.StatusFailed
			now := time.Now()
			status.LastCompletedAt = &now
			status.LastTargetsSuccessful = 0
		}); err != nil {
			r.Logger.Warn("failed to update job status: %v", err)
		}

		if len(failedTargets) > 0 {
			return fmt.Errorf("all targets failed: %v", failedTargets)
		}
		return fmt.Errorf("no paths to backup")
	}

	// Log warning if some targets failed
	if len(failedTargets) > 0 {
		instanceLogger.Warn("backup proceeding with %d/%d targets (%d failed: %v)",
			len(artifacts), len(job.Targets), len(failedTargets), failedTargets)
	}

	// Perform a single backup run covering every successfully staged artifact
	instanceLogger.Info("backing up %d artifact(s) to instance %s using backend %s", len(artifacts), job.InstanceID, dest.GetType())

	dest.SetLogger(instanceLogger)

	logs, err := dest.Backup(ctx, backend.Snapshot{
		InstanceID: string(job.InstanceID),
		Node:       r.NodeName,
		Timestamp:  timestamp,
		Artifacts:  artifacts,
	})
	instanceLogger.Debug("%s", logs)
	if err != nil {
		if updateErr := r.updateJobStatus(ctx, jobStatusID, func(status *model.JobStatus) {
			status.Status = model.StatusFailed
			now := time.Now()
			status.LastCompletedAt = &now
			status.LastTargetsSuccessful = 0
		}); updateErr != nil {
			r.Logger.Warn("failed to update job status: %v", updateErr)
		}
		return fmt.Errorf("backup failed: %w", err)
	}

	// Apply retention policy
	if retentionLogs, err := dest.ApplyRetention(ctx, job.Retention); err != nil {
		instanceLogger.Warn("retention failed: %v", err)
	} else {
		instanceLogger.Debug("%s", retentionLogs)
	}

	// Execute afterBackup hooks if any
	for _, hook := range job.AfterBackup {
		if err := r.executeHook(ctx, hook, instanceLogger); err != nil {
			instanceLogger.Error("afterBackup hook failed: %v", err)
			// Don't fail the job - backup already succeeded, just log the error
			// Continue with remaining hooks
		} else {
			instanceLogger.Info("afterBackup hook completed successfully")
		}
	}

	// Update job status to success/partial success
	if err := r.updateJobStatus(ctx, jobStatusID, func(status *model.JobStatus) {
		status.Status = model.StatusSuccess
		if len(failedTargets) > 0 {
			status.Status = model.StatusPartialSuccess
		}
		now := time.Now()
		status.LastCompletedAt = &now
		status.LastTargetsSuccessful = len(job.Targets) - len(failedTargets)
	}); err != nil {
		r.Logger.Warn("failed to update job status: %v", err)
	}

	return nil
}
