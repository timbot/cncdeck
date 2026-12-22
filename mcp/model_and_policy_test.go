package mcp_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"cncdeck/carvera"
	"cncdeck/mcp"
	"cncdeck/simulator"
)

func TestMCPWorkspaceModelUploadBindingAndJobPolicy(t *testing.T) {
	c := openSim(t, simulator.Faults{})
	if _, err := c.SetAutonomy(carvera.DefaultAutonomyPolicyFor(carvera.AutonomyFullSim)); err != nil {
		t.Fatal(err)
	}
	srv := mcp.NewServer(c, "")

	stl := []byte("solid testpart\nfacet normal 0 0 1\n  outer loop\n    vertex 0 0 0\n    vertex 20 0 0\n    vertex 0 20 0\n  endloop\nendfacet\nendsolid testpart\n")

	// 1. Import via content_base64.
	tr, mod := callTool(t, srv, "import_workspace_model", map[string]any{
		"name":           "rpi4_bottom.stl",
		"content_base64": base64.StdEncoding.EncodeToString(stl),
	})
	if tr.IsError {
		t.Fatalf("import_workspace_model (base64) failed: %s", tr.Content[0].Text)
	}
	modelID, _ := mod["id"].(string)
	if modelID == "" || mod["mesh_available"] != true {
		t.Fatalf("expected valid STL model with mesh_available=true, got %+v", mod)
	}

	// 2. Import via file_path.
	stlPath := filepath.Join(t.TempDir(), "rpi4_top.stl")
	stl2 := []byte("solid toppart\nfacet normal 0 0 1\n  outer loop\n    vertex 0 0 0\n    vertex 30 0 0\n    vertex 0 30 0\n  endloop\nendfacet\nendsolid toppart\n")
	if err := os.WriteFile(stlPath, stl2, 0600); err != nil {
		t.Fatal(err)
	}
	tr, mod2 := callTool(t, srv, "import_workspace_model", map[string]any{
		"name":      "rpi4_top.stl",
		"file_path": stlPath,
	})
	if tr.IsError {
		t.Fatalf("import_workspace_model (file_path) failed: %s", tr.Content[0].Text)
	}
	modelID2, _ := mod2["id"].(string)
	if modelID2 == "" || modelID2 == modelID {
		t.Fatalf("unexpected second model id: %+v", mod2)
	}

	// 3. list_workspace_models includes both.
	tr, _ = callTool(t, srv, "list_workspace_models", nil)
	if tr.IsError {
		t.Fatalf("list_workspace_models failed: %s", tr.Content[0].Text)
	}

	// 4. save_program binds target_model_id and target_pose.
	tr, saved := callTool(t, srv, "save_program", map[string]any{
		"name":            "rpi4_bottom_op1.nc",
		"program":         "G21\nG90\nG1 X10 F300\n",
		"target_model_id": modelID,
		"target_pose": map[string]any{
			"position":    []float64{0, 0, 0},
			"yaw_degrees": 90,
		},
	})
	if tr.IsError {
		t.Fatalf("save_program failed: %s", tr.Content[0].Text)
	}
	progID, _ := saved["program_id"].(string)
	if progID == "" {
		t.Fatalf("missing program_id: %+v", saved)
	}

	// 5. get_program reflects target_model_id.
	tr, got := callTool(t, srv, "get_program", map[string]any{"program_id": progID})
	if tr.IsError || got["target_model_id"] != modelID {
		t.Fatalf("expected get_program target_model_id=%q, got err=%v data=%+v", modelID, tr.IsError, got)
	}

	// 6. bind_job_target_model switches binding to modelID2, then clears it.
	tr, bound := callTool(t, srv, "bind_job_target_model", map[string]any{
		"job_id":          progID,
		"target_model_id": modelID2,
	})
	if tr.IsError || bound["target_model_id"] != modelID2 {
		t.Fatalf("bind_job_target_model failed: err=%v data=%+v", tr.IsError, bound)
	}
	tr, cleared := callTool(t, srv, "bind_job_target_model", map[string]any{
		"job_id":          progID,
		"target_model_id": "",
	})
	if tr.IsError || cleared["target_model_id"] != nil {
		t.Fatalf("clear bind_job_target_model failed: err=%v data=%+v", tr.IsError, cleared)
	}

	// 7. save_setup_sheet persists operation target_model_id.
	tr, sheet := callTool(t, srv, "save_setup_sheet", map[string]any{
		"name": "RPi4 Case",
		"operations": []map[string]any{
			{
				"name":            "Bottom Op 1",
				"wcs":             "G54",
				"stock_size_mm":   []float64{76.7, 104.7, 32.0},
				"target_model_id": modelID,
			},
		},
	})
	if tr.IsError {
		t.Fatalf("save_setup_sheet failed: %s", tr.Content[0].Text)
	}
	ops, _ := sheet["operations"].([]any)
	if len(ops) != 1 || ops[0].(map[string]any)["target_model_id"] != modelID {
		t.Fatalf("expected setup op target_model_id=%q, got %+v", modelID, sheet)
	}

	// 8. get_job_policy & set_job_policy (including autonomy gating in observe tier).
	tr, pol := callTool(t, srv, "get_job_policy", nil)
	if tr.IsError || pol["home_after_job"] != false {
		t.Fatalf("unexpected default get_job_policy: err=%v data=%+v", tr.IsError, pol)
	}
	tr, pol = callTool(t, srv, "set_job_policy", map[string]any{"home_after_job": true})
	if tr.IsError || pol["home_after_job"] != true {
		t.Fatalf("set_job_policy failed: err=%v data=%+v", tr.IsError, pol)
	}

	if _, err := c.SetAutonomy(carvera.DefaultAutonomyPolicyFor(carvera.AutonomyObserve)); err != nil {
		t.Fatal(err)
	}
	tr, gated := callTool(t, srv, "set_job_policy", map[string]any{"home_after_job": false})
	if !tr.IsError || gated["status"] != "autonomy_blocked" {
		t.Fatalf("expected set_job_policy blocked in observe tier, got err=%v data=%+v", tr.IsError, gated)
	}
}
