package carvera

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"cncdeck/simulator"
	"cncdeck/workspace"
)

func TestProbeCalibrationRingAndBlock(t *testing.T) {
	ctx := context.Background()

	t.Run("ring bore off-center with effective ball 1.90mm", func(t *testing.T) {
		c, sim := openMachiningController(t, simulator.Faults{
			ToolNumber:  intPtr(999990),
			ToolOffset:  floatPtr(0),
			ProbeDelay:  5 * time.Millisecond,
			MotionDelay: 5 * time.Millisecond,
			ProbeTargets: &simulator.ProbeTargets{
				BallRadius: 0.95, // effective ball diameter = 1.90 mm
				Bore: &simulator.ProbeBore{
					Center: [2]float64{-80.0, -60.0},
					Radius: 10.0, // known diameter = 20.0 mm
					TopZ:   -20.0,
				},
			},
		})
		if _, err := c.GetProbeCalibration(); !errors.Is(err, ErrProbeCalibrationNotFound) {
			t.Fatalf("expected ErrProbeCalibrationNotFound initially, got %v", err)
		}

		// Start deliberately off-center in both X and Y.
		sim.SetPosition([3]float64{-78.2, -58.4, -26.0})

		events, unsub, _ := c.Events.Subscribe(0)
		defer unsub()

		cal, err := c.CalibrateProbe(ctx, ProbeCalibrationSpec{
			ReferenceKind:         "ring",
			KnownXMM:              20.0,
			KnownYMM:              20.0,
			NominalBallDiameterMM: 2.0,
			SearchMM:              15.0,
			ClearanceMM:           5.0,
			FeedMMMin:             30.0,
		}, true)
		if err != nil {
			t.Fatalf("CalibrateProbe(ring) failed: %v", err)
		}

		if math.Abs(cal.CalibratedBallDiameterMM-1.90) > 0.01 {
			t.Fatalf("CalibratedBallDiameterMM = %.4f, want 1.9000", cal.CalibratedBallDiameterMM)
		}
		if math.Abs(cal.EffectiveBallXMM-1.90) > 0.01 || math.Abs(cal.EffectiveBallYMM-1.90) > 0.01 {
			t.Fatalf("EffectiveBall X/Y = (%.4f, %.4f), want (1.90, 1.90)", cal.EffectiveBallXMM, cal.EffectiveBallYMM)
		}
		if math.Abs(cal.XRunoutOffsetMM-(-0.05)) > 0.01 || math.Abs(cal.YRunoutOffsetMM-(-0.05)) > 0.01 {
			t.Fatalf("Runout X/Y = (%.4f, %.4f), want (-0.05, -0.05)", cal.XRunoutOffsetMM, cal.YRunoutOffsetMM)
		}
		if math.Abs(cal.MeasuredSpanXMM-18.10) > 0.01 || math.Abs(cal.MeasuredSpanYMM-18.10) > 0.01 {
			t.Fatalf("MeasuredSpan X/Y = (%.4f, %.4f), want (18.10, 18.10)", cal.MeasuredSpanXMM, cal.MeasuredSpanYMM)
		}
		if cal.ReferenceKind != "ring" || cal.CalibratedAt.IsZero() {
			t.Fatalf("unexpected calibration metadata: %+v", cal)
		}

		// Verify persistence via GetProbeCalibration.
		loaded, err := c.GetProbeCalibration()
		if err != nil {
			t.Fatalf("GetProbeCalibration failed: %v", err)
		}
		if math.Abs(loaded.CalibratedBallDiameterMM-cal.CalibratedBallDiameterMM) > 1e-6 {
			t.Fatalf("loaded calibration differs: got %+v, want %+v", loaded, cal)
		}

		// Verify probe_calibration event emitted.
		gotEvent := false
		deadline := time.After(time.Second)
		for !gotEvent {
			select {
			case ev := <-events:
				if ev.Kind == "probe_calibration" {
					gotEvent = true
				}
			case <-deadline:
				t.Fatal("timed out waiting for probe_calibration event")
			}
		}
	})

	t.Run("gauge block with effective ball 2.10mm", func(t *testing.T) {
		c := machine(t, simulator.Faults{
			ToolNumber:  intPtr(999990),
			ToolOffset:  floatPtr(0),
			ProbeDelay:  5 * time.Millisecond,
			MotionDelay: 5 * time.Millisecond,
			ProbeTargets: &simulator.ProbeTargets{
				BallRadius: 1.05, // effective ball diameter = 2.10 mm
				Box: &simulator.ProbeBox{
					Min: [2]float64{-115.0, -90.0},
					Max: [2]float64{-85.0, -70.0}, // 30 x 20 mm gauge block
					Top: -30.0,
				},
			},
		})
		c.sim.SetPosition([3]float64{-99.0, -81.0, -22.0})

		cal, err := c.CalibrateProbe(ctx, ProbeCalibrationSpec{
			ReferenceKind:         "block",
			KnownXMM:              30.0,
			KnownYMM:              20.0,
			NominalBallDiameterMM: 2.0,
			ProbeDepthMM:          4.0,
			SearchMM:              15.0,
			ClearanceMM:           5.0,
			FeedMMMin:             30.0,
		}, true)
		if err != nil {
			t.Fatalf("CalibrateProbe(block) failed: %v", err)
		}
		if math.Abs(cal.CalibratedBallDiameterMM-2.10) > 0.01 {
			t.Fatalf("CalibratedBallDiameterMM = %.4f, want 2.1000", cal.CalibratedBallDiameterMM)
		}
		if math.Abs(cal.MeasuredSpanXMM-32.10) > 0.01 || math.Abs(cal.MeasuredSpanYMM-22.10) > 0.01 {
			t.Fatalf("MeasuredSpan X/Y = (%.4f, %.4f), want (32.10, 22.10)", cal.MeasuredSpanXMM, cal.MeasuredSpanYMM)
		}
		if math.Abs(cal.XRunoutOffsetMM-0.05) > 0.01 || math.Abs(cal.YRunoutOffsetMM-0.05) > 0.01 {
			t.Fatalf("Runout X/Y = (%.4f, %.4f), want (+0.05, +0.05)", cal.XRunoutOffsetMM, cal.YRunoutOffsetMM)
		}
	})

	t.Run("validation and authorization", func(t *testing.T) {
		c := machine(t, simulator.Faults{ToolNumber: intPtr(999990)})
		if _, err := c.CalibrateProbe(ctx, ProbeCalibrationSpec{ReferenceKind: "ring", KnownXMM: 20}, false); err == nil {
			t.Fatal("expected unconfirmed CalibrateProbe to fail")
		}
		if _, err := c.CalibrateProbe(ctx, ProbeCalibrationSpec{ReferenceKind: "unknown", KnownXMM: 20}, true); err == nil {
			t.Fatal("expected invalid reference_kind to fail")
		}
		if err := c.SaveProbeCalibration(ProbeCalibration{CalibratedBallDiameterMM: 0, EffectiveBallXMM: 2, EffectiveBallYMM: 2}); err == nil {
			t.Fatal("expected invalid calibration save to fail")
		}
		if err := c.SaveProbeCalibration(ProbeCalibration{
			CalibratedBallDiameterMM: 1.98,
			EffectiveBallXMM:         1.97,
			EffectiveBallYMM:         1.99,
			ReferenceKind:            "manual",
		}); err != nil {
			t.Fatalf("SaveProbeCalibration valid manual failed: %v", err)
		}
		got, err := c.GetProbeCalibration()
		if err != nil || math.Abs(got.CalibratedBallDiameterMM-1.98) > 1e-6 {
			t.Fatalf("GetProbeCalibration after Save = %+v, err=%v", got, err)
		}
	})
}

func TestStockAngleSkewedAndAligned(t *testing.T) {
	ctx := context.Background()

	t.Run("skewed front_y edge measures exact atan2 angle", func(t *testing.T) {
		// JawFixture with FaceAxis=1 (+Y search) creates a face at y = FaceCenter + 0.001*(x - TopXY[0]).
		// Over SpanMM = 50, dy = +0.050 mm -> angle = atan2(0.05, 50) * 180/pi = +0.0572957 deg.
		c, sim := openMachiningController(t, simulator.Faults{
			ToolNumber:  intPtr(999990),
			ToolOffset:  floatPtr(0),
			ProbeDelay:  5 * time.Millisecond,
			MotionDelay: 5 * time.Millisecond,
			JawFixture: &simulator.JawFixture{
				TopXY:      [2]float64{-100, -80},
				TopZ:       -20.0,
				FaceAxis:   1,
				FaceSign:   1,
				FaceCenter: -80.0,
			},
		})
		sim.SetPosition([3]float64{-100.0, -84.0, -25.0})

		res, err := c.ProbeStockAngle(ctx, StockAngleSpec{
			WCS:           "G54",
			Edge:          "front_y",
			SpanMM:        50.0,
			SearchMM:      10.0,
			FeedMMMin:     30.0,
			ApplyRotation: true,
		}, true)
		if err != nil {
			t.Fatalf("ProbeStockAngle(front_y) failed: %v", err)
		}
		wantAngle := math.Atan2(0.05, 50.0) * 180 / math.Pi
		if math.Abs(res.AngleDegrees-wantAngle) > 0.003 {
			t.Fatalf("AngleDegrees = %.5f, want %.5f", res.AngleDegrees, wantAngle)
		}
		if !res.Applied {
			t.Fatalf("expected Applied=true for non-zero angle rotation, got %+v", res)
		}
		if !strings.Contains(res.RotationCommand, "G10 L2 P1") {
			t.Fatalf("expected RotationCommand on applied rotation: %+v", res)
		}

		// Verify persisted as Record{Kind: "stock-angle"}.
		recs, err := c.store.list(stockAngleRecordKind)
		if err != nil || len(recs) != 1 || recs[0].State != "completed" {
			t.Fatalf("stock-angle records = %+v, err=%v", recs, err)
		}
		var saved StockAngleResult
		if err := json.Unmarshal(recs[0].Result, &saved); err != nil {
			t.Fatalf("unmarshal stock-angle record: %v", err)
		}
		if math.Abs(saved.AngleDegrees-wantAngle) > 0.003 {
			t.Fatalf("saved AngleDegrees = %.5f, want %.5f", saved.AngleDegrees, wantAngle)
		}
	})

	t.Run("skewed left_x edge has negative CCW sign for +X drift along +Y", func(t *testing.T) {
		// FaceAxis=0 (+X search): x = FaceCenter + 0.001*(y - TopXY[1]).
		// Over +Y span 50 mm, dx = +0.05 mm -> edge leans clockwise -> CCW angle = atan2(-0.05, 50) = -0.0572957 deg.
		c := machine(t, simulator.Faults{
			ToolNumber:  intPtr(999990),
			ToolOffset:  floatPtr(0),
			ProbeDelay:  5 * time.Millisecond,
			MotionDelay: 5 * time.Millisecond,
			JawFixture: &simulator.JawFixture{
				TopXY:      [2]float64{-120, -100},
				TopZ:       -20.0,
				FaceAxis:   0,
				FaceSign:   1,
				FaceCenter: -120.0,
			},
		})
		c.sim.SetPosition([3]float64{-124.0, -100.0, -25.0})

		res, err := c.ProbeStockAngle(ctx, StockAngleSpec{
			WCS:           "G54",
			Edge:          "left_x",
			SpanMM:        50.0,
			SearchMM:      10.0,
			FeedMMMin:     30.0,
			ApplyRotation: false,
		}, true)
		if err != nil {
			t.Fatalf("ProbeStockAngle(left_x) failed: %v", err)
		}
		wantAngle := math.Atan2(-0.05, 50.0) * 180 / math.Pi
		if math.Abs(res.AngleDegrees-wantAngle) > 0.003 {
			t.Fatalf("AngleDegrees = %.5f, want %.5f", res.AngleDegrees, wantAngle)
		}
	})

	t.Run("aligned front_y edge applies G10 L2 R0 to G55", func(t *testing.T) {
		c, sim := openMachiningController(t, simulator.Faults{
			ToolNumber:  intPtr(999990),
			ToolOffset:  floatPtr(0),
			ProbeDelay:  5 * time.Millisecond,
			MotionDelay: 5 * time.Millisecond,
			ProbeTargets: &simulator.ProbeTargets{
				BallRadius: 1.0,
				Box: &simulator.ProbeBox{
					Min: [2]float64{-120.0, -80.0},
					Max: [2]float64{-40.0, -30.0},
					Top: -20.0,
				},
			},
		})
		sim.SetPosition([3]float64{-110.0, -85.0, -25.0})

		res, err := c.ProbeStockAngle(ctx, StockAngleSpec{
			WCS:           "G55",
			Edge:          "front_y",
			SpanMM:        40.0,
			SearchMM:      10.0,
			FeedMMMin:     30.0,
			ApplyRotation: true,
		}, true)
		if err != nil {
			t.Fatalf("ProbeStockAngle(aligned) failed: %v", err)
		}
		if math.Abs(res.AngleDegrees) > 1e-4 {
			t.Fatalf("AngleDegrees = %.5f, want 0", res.AngleDegrees)
		}
		if !res.Applied {
			t.Fatalf("expected Applied=true for aligned edge, got %+v", res)
		}
		tools, err := c.InspectTools(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if tools.CoordinateSystem != "G55" {
			t.Fatalf("active WCS = %s, want G55", tools.CoordinateSystem)
		}
	})

	t.Run("validation and authorization", func(t *testing.T) {
		sim, err := simulator.Start(simulator.Faults{ToolNumber: intPtr(999990)})
		if err != nil {
			t.Fatal(err)
		}
		defer sim.Close()
		cRO, err := Open(ctx, Config{Target: sim.Address(), Capability: ReadOnly, Timeout: time.Second, PollInterval: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		defer cRO.Close()
		if _, err := cRO.ProbeStockAngle(ctx, StockAngleSpec{Edge: "front_y", SpanMM: 20}, true); !errors.Is(err, ErrForbidden) {
			t.Fatalf("expected ErrForbidden under ReadOnly, got %v", err)
		}

		c := machine(t, simulator.Faults{ToolNumber: intPtr(999990)})
		if _, err := c.ProbeStockAngle(ctx, StockAngleSpec{Edge: "front_y", SpanMM: 20}, false); err == nil {
			t.Fatal("expected unconfirmed ProbeStockAngle to fail")
		}
		if _, err := c.ProbeStockAngle(ctx, StockAngleSpec{Edge: "top_z", SpanMM: 20}, true); err == nil {
			t.Fatal("expected invalid edge to fail")
		}
		if _, err := c.ProbeStockAngle(ctx, StockAngleSpec{Edge: "front_y", SpanMM: 5}, true); err == nil {
			t.Fatal("expected span < 10 mm to fail")
		}
	})
}

func TestProbeCalibrationPropagates(t *testing.T) {
	ctx := context.Background()

	t.Run("ReviewGeneralProbe defaults to calibrated ball diameter", func(t *testing.T) {
		c := machine(t, simulator.Faults{ToolNumber: intPtr(999990)})
		if err := c.SaveProbeCalibration(ProbeCalibration{
			CalibratedBallDiameterMM: 1.88,
			EffectiveBallXMM:         1.88,
			EffectiveBallYMM:         1.88,
			ReferenceKind:            "block",
		}); err != nil {
			t.Fatal(err)
		}
		rev, err := c.ReviewGeneralProbe(ctx, GeneralProbeSpec{
			Routine:            "bore_center",
			ExpectedDiameterMM: 20,
		})
		if err != nil {
			t.Fatalf("ReviewGeneralProbe(default ball): %v", err)
		}
		if math.Abs(rev.Spec.BallDiameterMM-1.88) > 1e-6 {
			t.Fatalf("Spec.BallDiameterMM = %.4f, want 1.8800", rev.Spec.BallDiameterMM)
		}
		// Explicit BallDiameterMM must still override saved calibration.
		revExplicit, err := c.ReviewGeneralProbe(ctx, GeneralProbeSpec{
			Routine:            "bore_center",
			ExpectedDiameterMM: 20,
			BallDiameterMM:     2.5,
		})
		if err != nil {
			t.Fatalf("ReviewGeneralProbe(explicit ball): %v", err)
		}
		if math.Abs(revExplicit.Spec.BallDiameterMM-2.5) > 1e-6 {
			t.Fatalf("explicit Spec.BallDiameterMM = %.4f, want 2.5000", revExplicit.Spec.BallDiameterMM)
		}
	})

	t.Run("JawSweep and LatestJawReading use calibrated ball diameter", func(t *testing.T) {
		c, s, _ := stagedJaw(t, "")
		// Run an uncalibrated jaw sweep first (nominal 2.0 mm).
		p1, err := c.PreviewJawSweep(ctx, s.Revision, "vise-1")
		if err != nil || len(p1.Problems) > 0 {
			t.Fatalf("PreviewJawSweep(uncalibrated): %v problems=%v", err, p1.Problems)
		}
		if math.Abs(p1.Probe.TipDiameter-2.0) > 1e-6 {
			t.Fatalf("uncalibrated Probe.TipDiameter = %.4f, want 2.0", p1.Probe.TipDiameter)
		}
		if _, err := c.RunJawSweep(ctx, p1.ID, true); err != nil {
			t.Fatalf("RunJawSweep(uncalibrated): %v", err)
		}
		latest, err := c.LatestJawReading("vise-1")
		if err != nil || latest["matches_fixed_setup"] != true {
			t.Fatalf("LatestJawReading before calibration: %+v err=%v", latest, err)
		}

		// Save calibrated 1.88 mm ball diameter: previous uncalibrated jaw reading must no longer match.
		if err := c.SaveProbeCalibration(ProbeCalibration{
			CalibratedBallDiameterMM: 1.88,
			EffectiveBallXMM:         1.88,
			EffectiveBallYMM:         1.88,
			ReferenceKind:            "block",
		}); err != nil {
			t.Fatal(err)
		}
		latest, err = c.LatestJawReading("vise-1")
		if err != nil || latest["matches_fixed_setup"] != false {
			t.Fatalf("expected calibration change to invalidate uncalibrated LatestJawReading: %+v err=%v", latest, err)
		}

		// New jaw sweep picks up calibrated 1.88 mm and matches after completion.
		p2, err := c.PreviewJawSweep(ctx, s.Revision, "vise-1")
		if err != nil || len(p2.Problems) > 0 {
			t.Fatalf("PreviewJawSweep(calibrated): %v problems=%v", err, p2.Problems)
		}
		if math.Abs(p2.Probe.TipDiameter-1.88) > 1e-6 {
			t.Fatalf("calibrated Probe.TipDiameter = %.4f, want 1.88", p2.Probe.TipDiameter)
		}
		if _, err := c.RunJawSweep(ctx, p2.ID, true); err != nil {
			t.Fatalf("RunJawSweep(calibrated): %v", err)
		}
		latest, err = c.LatestJawReading("vise-1")
		if err != nil || latest["matches_fixed_setup"] != true {
			t.Fatalf("LatestJawReading after calibrated sweep: %+v err=%v", latest, err)
		}
	})

	t.Run("ReviewStock uses calibrated ball radius without failing stem check", func(t *testing.T) {
		tool, target, tlo := 999990, -1, 15.0
		c, _ := openMachiningController(t, simulator.Faults{
			Version:    "2.2.0c",
			JawStart:   &[3]float64{-2, -2, -3},
			ToolNumber: &tool,
			TargetTool: &target,
			ToolOffset: &tlo,
			ConfigText: "coordinate.clearance_z -3\ncoordinate.anchor1_x -287.765\ncoordinate.anchor1_y -202.14\ncoordinate.anchor_width 15\nsoft_endstop.x_min -302\nsoft_endstop.y_min -212\nsoft_endstop.z_min -121\n",
		})
		setupProfile(t, c)
		// Save calibrated ball diameter smaller than default nominal 2.0 mm stem.
		if err := c.SaveProbeCalibration(ProbeCalibration{
			CalibratedBallDiameterMM: 1.88,
			EffectiveBallXMM:         1.88,
			EffectiveBallYMM:         1.88,
			ReferenceKind:            "block",
		}); err != nil {
			t.Fatal(err)
		}
		s := workspace.Default()
		s.Probe.Kind = "xyz"
		yaw := 0.0
		j, err := workspace.PreviewJaws(workspace.JawRequest{
			Setup: s, ViseID: "vise-1", Action: "mount", Kind: "fixed", Anchor: "M6-X073-Y171", Rotation: &yaw,
		})
		if err != nil {
			t.Fatal(err)
		}
		stockSize := workspace.Vec3{100, 60, 14}
		j.Setup.Stock.Size = stockSize
		j, err = workspace.PreviewJaws(workspace.JawRequest{
			Setup: j.Setup, ViseID: "vise-1", Action: "place-stock",
		})
		if err != nil {
			t.Fatal(err)
		}
		adj, err := workspace.SearchJaws(workspace.JawSearch{
			Setup: j.Setup, ViseID: "vise-1", Mode: "adjustable", StockSize: stockSize,
		})
		if err != nil || len(adj.Candidates) == 0 {
			t.Fatalf("SearchJaws failed: %v %v", err, adj.Problems)
		}
		j.Setup.Vises[0].Jaws.Adjustable = adj.Candidates[0].Adjustable
		s, err = c.SaveWorkspace(j.Setup)
		if err != nil {
			t.Fatal(err)
		}
		prof, err := c.Profile()
		if err != nil {
			t.Fatal(err)
		}
		plate := workspace.Pose{Position: workspace.Vec3{-302.765, -217.14, -70.0}}
		v := s.Vises[0]
		fixedFaceMach := plate.Apply(v.Jaws.Fixed.Pose.Apply(workspace.Vec3{0, workspace.SmoothInsert().Inset, 0}))
		jawTopMach := workspace.Vec3{fixedFaceMach[0], fixedFaceMach[1], plate.Position[2] + v.Jaws.Fixed.Pose.Position[2] + workspace.SmoothInsert().TopHeight}
		calProbe := s.Probe
		calProbe.TipDiameter = 1.88
		jawRes := JawReading{
			TopContact: &jawTopMach,
			Plan: JawSweep{
				Revision: s.Revision, Vise: "vise-1", Key: workspace.FixedKey(s, v),
				Profile: prof.Fingerprint, Probe: calProbe, TLO: tlo, Span: 60,
				SearchAxis: 1, SearchSign: 1, TraverseSign: 1,
			},
			Fit: &JawLine{FaceMidXY: [2]float64{fixedFaceMach[0], fixedFaceMach[1]}},
		}
		raw, _ := json.Marshal(jawRes)
		rec := Record{ID: newID(), Kind: "jaw-indication", State: "completed", RequestedAction: "indicate fixed jaw", Result: raw}
		c.mu.Lock()
		if err := c.persist(&rec); err != nil {
			c.mu.Unlock()
			t.Fatal(err)
		}
		c.mu.Unlock()

		sr, err := c.ReviewStock(ctx, s.Revision)
		if err != nil {
			t.Fatalf("ReviewStock(calibrated): %v", err)
		}
		if math.Abs(sr.Radius-0.94) > 1e-6 {
			t.Fatalf("StockReview.Radius = %.4f, want 0.9400", sr.Radius)
		}
	})
}
