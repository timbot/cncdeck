package carvera

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"cncdeck/simulator"
	"cncdeck/workspace"
)

func TestJobPolicyDefaultsAndPersistence(t *testing.T) {
	c := machine(t, simulator.Faults{})

	def, err := c.JobPolicy()
	if err != nil {
		t.Fatalf("JobPolicy default failed: %v", err)
	}
	if def.HomeAfterJob {
		t.Fatalf("expected default HomeAfterJob=false, got %+v", def)
	}

	evCh, unsub, _ := c.Events.Subscribe(0)
	defer unsub()

	saved, err := c.SetJobPolicy(JobPolicy{HomeAfterJob: true})
	if err != nil {
		t.Fatalf("SetJobPolicy failed: %v", err)
	}
	if !saved.HomeAfterJob || saved.UpdatedAt.IsZero() {
		t.Fatalf("unexpected saved job policy: %+v", saved)
	}

	reloaded, err := c.JobPolicy()
	if err != nil {
		t.Fatalf("JobPolicy reload failed: %v", err)
	}
	if !reloaded.HomeAfterJob {
		t.Fatalf("expected reloaded HomeAfterJob=true, got %+v", reloaded)
	}

	select {
	case ev := <-evCh:
		if ev.Kind != "job_policy" {
			t.Fatalf("expected job_policy event, got %q", ev.Kind)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for job_policy event")
	}
}

func TestPostJobAutoHomeFiresOnCleanCompletionOnly(t *testing.T) {
	ctx := context.Background()

	t.Run("enabled_clean_completion_and_vacuum_shutdown", func(t *testing.T) {
		c := machine(t, simulator.Faults{JobDuration: 150 * time.Millisecond})
		if _, err := c.SetJobPolicy(JobPolicy{HomeAfterJob: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.SetVacuumPolicy(VacuumPolicy{AutoEXT: true, CooldownSeconds: 0, PowerPercent: 100}); err != nil {
			t.Fatal(err)
		}

		evCh, unsub, _ := c.Events.Subscribe(0)
		defer unsub()

		job := prepared(t, c)
		if _, err := c.StartJob(ctx, job.ID, "auto-home-clean"); err != nil {
			t.Fatal(err)
		}
		until(t, c, job.ID, "completed")

		// Wait for post_job_home completed event.
		deadline := time.After(5 * time.Second)
		gotHomeCompleted := false
		for !gotHomeCompleted {
			select {
			case ev := <-evCh:
				if ev.Kind != "post_job_home" {
					continue
				}
				var m map[string]any
				_ = json.Unmarshal(ev.Data, &m)
				if m["state"] == "completed" && m["job_id"] == job.ID {
					gotHomeCompleted = true
				} else if m["state"] == "skipped" || m["state"] == "failed" {
					t.Fatalf("post-job home failed unexpectedly: %+v", m)
				}
			case <-deadline:
				t.Fatal("timed out waiting for post_job_home completed event")
			}
		}

		// Verify vacuum shut off cleanly after post-job homing finished.
		vacDeadline := time.Now().Add(3 * time.Second)
		for {
			vs, err := c.VacuumStatus(ctx)
			if err == nil && vs.EXTOn != nil && !*vs.EXTOn {
				break
			}
			if time.Now().After(vacDeadline) {
				t.Fatalf("expected EXT vacuum off after post-job home, got %+v err=%v", vs, err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	})

	t.Run("disabled_does_not_home", func(t *testing.T) {
		c := machine(t, simulator.Faults{JobDuration: 150 * time.Millisecond})
		evCh, unsub, _ := c.Events.Subscribe(0)
		defer unsub()

		job := prepared(t, c)
		if _, err := c.StartJob(ctx, job.ID, "auto-home-disabled"); err != nil {
			t.Fatal(err)
		}
		until(t, c, job.ID, "completed")

		timer := time.NewTimer(300 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case ev := <-evCh:
				if ev.Kind == "post_job_home" {
					t.Fatalf("did not expect post_job_home when disabled: %+v", ev.Data)
				}
			case <-timer.C:
				return
			}
		}
	})

	t.Run("halted_does_not_home", func(t *testing.T) {
		c := machine(t, simulator.Faults{JobDuration: 2 * time.Second})
		if _, err := c.SetJobPolicy(JobPolicy{HomeAfterJob: true}); err != nil {
			t.Fatal(err)
		}
		evCh, unsub, _ := c.Events.Subscribe(0)
		defer unsub()

		job := prepared(t, c)
		if _, err := c.StartJob(ctx, job.ID, "auto-home-halt"); err != nil {
			t.Fatal(err)
		}
		until(t, c, job.ID, "running")
		if _, err := c.Control(ctx, "halt"); err != nil {
			t.Fatal(err)
		}
		until(t, c, job.ID, "halted")

		timer := time.NewTimer(300 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case ev := <-evCh:
				if ev.Kind == "post_job_home" {
					t.Fatalf("did not expect post_job_home after halt: %+v", ev.Data)
				}
			case <-timer.C:
				return
			}
		}
	})
}

func TestJobTargetModelBinding(t *testing.T) {
	ctx := context.Background()
	c := machine(t, simulator.Faults{})
	c.cfg.ModelDirectory = t.TempDir()

	stl := []byte("solid part\nfacet normal 0 0 1\n  outer loop\n    vertex 0 0 0\n    vertex 10 0 0\n    vertex 0 10 0\n  endloop\nendfacet\nendsolid part\n")
	model, err := c.WorkspaceModels().Import("rpi4_bottom.stl", stl, "", "")
	if err != nil {
		t.Fatalf("Import STL failed: %v", err)
	}

	pose := &workspace.Pose{Position: workspace.Vec3{10, 20, 30}, Yaw: 90}
	op, err := c.Prepare(ctx, "rpi4_bottom_op1.nc", []byte("G21\nG90\nG1 X1 F300\n"), "bind-key-1", PrepareOptions{
		TargetModelID: model.ID,
		TargetPose:    pose,
	})
	if err != nil {
		t.Fatalf("Prepare with TargetModelID failed: %v", err)
	}
	job, err := c.Record(op.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if job.TargetModelID != model.ID || job.TargetPose == nil || job.TargetPose.Yaw != 90 {
		t.Fatalf("unexpected persisted target binding: id=%q pose=%+v", job.TargetModelID, job.TargetPose)
	}

	// Reject unknown model IDs.
	if _, err := c.BindJobTargetModel(job.ID, "does-not-exist", nil); err == nil {
		t.Fatal("expected error binding nonexistent target_model_id")
	}

	// Clear binding.
	cleared, err := c.BindJobTargetModel(job.ID, "", nil)
	if err != nil {
		t.Fatalf("clear BindJobTargetModel failed: %v", err)
	}
	if cleared.TargetModelID != "" || cleared.TargetPose != nil {
		t.Fatalf("expected cleared target binding, got id=%q pose=%+v", cleared.TargetModelID, cleared.TargetPose)
	}

	// Re-bind with updated yaw.
	rebound, err := c.BindJobTargetModel(job.ID, model.ID, &workspace.Pose{Yaw: 180})
	if err != nil {
		t.Fatalf("rebind BindJobTargetModel failed: %v", err)
	}
	if rebound.TargetModelID != model.ID || rebound.TargetPose == nil || rebound.TargetPose.Yaw != 180 {
		t.Fatalf("unexpected rebound target: id=%q pose=%+v", rebound.TargetModelID, rebound.TargetPose)
	}
}
