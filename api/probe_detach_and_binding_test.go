package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cncdeck/carvera"
	"cncdeck/simulator"
	"cncdeck/workspace"
)

func TestGeneralProbeSurvivesHTTPClientCancel(t *testing.T) {
	tool3D := 999990
	zero := 0.0
	surfZ := -24.0
	start := [3]float64{-100, -100, -20}
	c := openTestSimController(t, simulator.Faults{
		ToolNumber:  &tool3D,
		ToolOffset:  &zero,
		JawStart:    &start,
		ProbeDelay:  180 * time.Millisecond,
		MotionDelay: 50 * time.Millisecond,
		ProbeTargets: &simulator.ProbeTargets{
			BallRadius: 1.0,
			SurfaceZ:   &surfZ,
		},
	})
	h := (Server{Machine: c}).Handler()

	// 1. Review general probe.
	w := doJSON(t, h, http.MethodPost, "/machining/probe-routines/review", map[string]any{
		"routine":            "z_surface",
		"wcs":                "G55",
		"set_origin":         true,
		"search_distance_mm": 15,
		"clearance_mm":       5,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("review failed: %d %s", w.Code, w.Body.String())
	}
	var rev struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rev); err != nil || rev.ID == "" {
		t.Fatalf("unexpected review response: %s", w.Body.String())
	}

	// 2. Call /machining/probe-routines/run with an HTTP request context that cancels
	// after 40ms (well before the 180ms probe completes).
	reqCtx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	body, _ := json.Marshal(map[string]any{
		"review_id": rev.ID,
		"confirmed": true,
	})
	req := httptest.NewRequest(http.MethodPost, "/machining/probe-routines/run", bytes.NewReader(body)).WithContext(reqCtx)
	req.Header.Set("Content-Type", "application/json")
	recW := httptest.NewRecorder()
	h.ServeHTTP(recW, req)

	if recW.Code != http.StatusOK && recW.Code != http.StatusAccepted {
		t.Fatalf("expected detached probe to succeed despite client ctx cancel, got %d %s", recW.Code, recW.Body.String())
	}
	var rec carvera.Record
	if err := json.Unmarshal(recW.Body.Bytes(), &rec); err != nil {
		t.Fatalf("decode record: %v", err)
	}
	if rec.State != "completed" {
		t.Fatalf("expected probe record state=completed, got %q (error=%q)", rec.State, rec.Error)
	}

	// Confirm G55 probed origin was recorded as completed for the active session.
	origins, err := c.ProbedOrigins()
	if err != nil {
		t.Fatal(err)
	}
	g55, ok := origins["G55"]
	if !ok || !g55.CurrentSession {
		t.Fatalf("expected completed G55 probed origin, got %+v", origins)
	}
}

func TestJobTargetModelAndJobPolicyEndpoints(t *testing.T) {
	c := openTestSimController(t, simulator.Faults{})
	h := (Server{Machine: c}).Handler()

	// Import STL via HTTP.
	stl := []byte("solid box\nfacet normal 0 0 1\n  outer loop\n    vertex 0 0 0\n    vertex 10 0 0\n    vertex 0 10 0\n  endloop\nendfacet\nendsolid box\n")
	impReq := httptest.NewRequest(http.MethodPost, "/workspace/models/import?name=rpi4_bottom.stl", bytes.NewReader(stl))
	impW := httptest.NewRecorder()
	h.ServeHTTP(impW, impReq)
	if impW.Code != http.StatusOK {
		t.Fatalf("import model: %d %s", impW.Code, impW.Body.String())
	}
	var model workspace.Model
	if err := json.Unmarshal(impW.Body.Bytes(), &model); err != nil || model.ID == "" {
		t.Fatalf("decode model: %v %s", err, impW.Body.String())
	}

	// Stage job with target_model_id query param.
	jobReq := httptest.NewRequest(http.MethodPost, "/jobs?name=rpi4_bottom_op1.nc&target_model_id="+model.ID, bytes.NewReader([]byte("G21\nG90\nG1 X5 F300\n")))
	jobReq.Header.Set("Idempotency-Key", "test-bind-job-1")
	jobW := httptest.NewRecorder()
	h.ServeHTTP(jobW, jobReq)
	if jobW.Code != http.StatusAccepted && jobW.Code != http.StatusOK {
		t.Fatalf("POST /jobs: %d %s", jobW.Code, jobW.Body.String())
	}
	var op carvera.Record
	if err := json.Unmarshal(jobW.Body.Bytes(), &op); err != nil || op.JobID == "" {
		t.Fatalf("decode prepare op: %v %s", err, jobW.Body.String())
	}

	// Verify GET /jobs/{id} returns target_model_id.
	getW := doJSON(t, h, http.MethodGet, "/jobs/"+op.JobID, nil)
	if getW.Code != http.StatusOK {
		t.Fatalf("GET /jobs/{id}: %d %s", getW.Code, getW.Body.String())
	}
	var job carvera.Record
	if err := json.Unmarshal(getW.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.TargetModelID != model.ID {
		t.Fatalf("expected target_model_id=%q, got %q", model.ID, job.TargetModelID)
	}

	// Update binding with pose via PUT /jobs/{id}/target-model.
	bindW := doJSON(t, h, http.MethodPut, "/jobs/"+op.JobID+"/target-model", map[string]any{
		"target_model_id": model.ID,
		"target_pose": map[string]any{
			"position":    []float64{1, 2, 3},
			"yaw_degrees": 90,
		},
	})
	if bindW.Code != http.StatusOK {
		t.Fatalf("PUT /jobs/{id}/target-model: %d %s", bindW.Code, bindW.Body.String())
	}
	if err := json.Unmarshal(bindW.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.TargetPose == nil || job.TargetPose.Yaw != 90 {
		t.Fatalf("expected TargetPose yaw=90, got %+v", job.TargetPose)
	}

	// Test GET/PUT /machining/job-policy.
	gpW := doJSON(t, h, http.MethodGet, "/machining/job-policy", nil)
	if gpW.Code != http.StatusOK {
		t.Fatalf("GET /machining/job-policy: %d %s", gpW.Code, gpW.Body.String())
	}
	var jp carvera.JobPolicy
	if err := json.Unmarshal(gpW.Body.Bytes(), &jp); err != nil {
		t.Fatal(err)
	}
	if jp.HomeAfterJob {
		t.Fatalf("expected default home_after_job=false, got %+v", jp)
	}

	ppW := doJSON(t, h, http.MethodPut, "/machining/job-policy", map[string]any{"home_after_job": true})
	if ppW.Code != http.StatusOK {
		t.Fatalf("PUT /machining/job-policy: %d %s", ppW.Code, ppW.Body.String())
	}
	if err := json.Unmarshal(ppW.Body.Bytes(), &jp); err != nil {
		t.Fatal(err)
	}
	if !jp.HomeAfterJob {
		t.Fatalf("expected updated home_after_job=true, got %+v", jp)
	}
}
