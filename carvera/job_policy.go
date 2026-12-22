package carvera

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const jobPolicySettingKey = "job_policy"

// JobPolicy controls post-job lifecycle automation for a machine target.
type JobPolicy struct {
	HomeAfterJob bool      `json:"home_after_job"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// DefaultJobPolicy returns the default post-job lifecycle policy.
func DefaultJobPolicy() JobPolicy {
	return JobPolicy{
		HomeAfterJob: false,
	}
}

// JobPolicy returns the persisted JobPolicy, falling back to DefaultJobPolicy
// when no policy has been saved for this target.
func (c *Controller) JobPolicy() (JobPolicy, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store == nil || c.store.db == nil {
		return DefaultJobPolicy(), nil
	}
	var p JobPolicy
	err := c.store.setting(jobPolicySettingKey, &p)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultJobPolicy(), nil
	}
	if err != nil {
		return JobPolicy{}, err
	}
	return p, nil
}

// SetJobPolicy persists the post-job lifecycle policy and publishes a
// "job_policy" event.
func (c *Controller) SetJobPolicy(p JobPolicy) (JobPolicy, error) {
	p.UpdatedAt = time.Now().UTC()
	c.mu.Lock()
	err := c.store.setSetting(jobPolicySettingKey, p)
	c.mu.Unlock()
	if err != nil {
		return JobPolicy{}, err
	}
	if c.Events != nil {
		c.Events.Publish("job_policy", p)
	}
	return p, nil
}

func (c *Controller) shouldHomeAfterJob() bool {
	if c.cfg.Capability != Machining && c.cfg.Capability != Simulation {
		return false
	}
	p, err := c.JobPolicy()
	return err == nil && p.HomeAfterJob
}

func isTransientPostJobHomeErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "wait for the spindle to stop") ||
		strings.Contains(msg, "wait for a fresh idle report")
}

// runPostJobFinalize runs after a watched job ends and releases controller
// ownership. When HomeAfterJob is enabled and the job finished cleanly, it
// homes the gantry ($H) first so the spindle clears the workpiece and then
// triggers VacuumOnJobEnd so cooldown shutoff never races with homing.
func (c *Controller) runPostJobFinalize(jobID string, completedCleanly, vacuumStarted, disconnected bool) {
	if disconnected {
		return
	}
	if !completedCleanly || !c.shouldHomeAfterJob() || c.ctx == nil || c.ctx.Err() != nil {
		if vacuumStarted {
			c.VacuumOnJobEnd(c.ctx)
		}
		return
	}

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer func() {
			if vacuumStarted && c.ctx.Err() == nil {
				c.VacuumOnJobEnd(c.ctx)
			}
		}()

		var rec Record
		var err error
		deadline := time.Now().Add(5 * time.Second)
		for {
			rec, err = c.Manual(c.ctx, "home", ManualRequest{Confirmed: true}, "auto-home-"+jobID)
			if err == nil || !isTransientPostJobHomeErr(err) || time.Now().After(deadline) {
				break
			}
			select {
			case <-c.ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
		if err != nil {
			if c.Events != nil {
				c.Events.Publish("post_job_home", map[string]any{
					"job_id": jobID,
					"state":  "skipped",
					"error":  err.Error(),
				})
			}
			return
		}
		if c.Events != nil {
			c.Events.Publish("post_job_home", map[string]any{
				"job_id":       jobID,
				"operation_id": rec.ID,
				"state":        "started",
			})
		}

		waitCtx, cancel := context.WithTimeout(c.ctx, 3*time.Minute+15*time.Second)
		defer cancel()
		for {
			cur, recErr := c.Record(rec.ID)
			if recErr != nil {
				return
			}
			if terminal(cur.State) {
				if c.Events != nil {
					c.Events.Publish("post_job_home", map[string]any{
						"job_id":       jobID,
						"operation_id": rec.ID,
						"state":        cur.State,
						"error":        cur.Error,
					})
				}
				return
			}
			select {
			case <-waitCtx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()
}
