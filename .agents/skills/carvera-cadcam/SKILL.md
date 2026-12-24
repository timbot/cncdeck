---
name: carvera-cadcam
description: Design, program, verify, and finish aluminum and metal parts for the Makera Carvera Air using SolidCraft, CamCraft, and CNCdeck (including Digital Twin stability lobes, Virtual FAI, Adversarial Gauntlet, and Pareto optimization). Activate whenever creating CAD features, generating or post-processing CAM toolpaths, checking tool stickout/clearance, planning Op 1 -> Op 2 flips, or tuning surface finish (ball-nose 3D, engraving, chamfers, threadmilling) for the Carvera Air.
---

# Carvera Air + CNCdeck CAD/CAM Machining Skill

General, portable engineering rules, safety checks, Digital Twin pre-flight gates, and surface-finish recipes for machining aluminum (such as 6061-T6) on a Makera Carvera Air (`200 W` brushless spindle, closed-loop steppers, vacuum-only chip evacuation) with CNCdeck.

> **Live machine data comes from CNCdeck — never hardcode shop specifics.**
> Before programming or posting CAM, query the active machine's live tool crib (`cncdeck://tool-library`), workspace/vise setup (`cncdeck://workspace`), calibrated physical fingerprint (`cncdeck://twin/fingerprint` / `get_machine_fingerprint`), and learned per-tool calibrations (`cncdeck://calibrations` / `list_cutting_calibrations`).

---

## 1. Carvera Air Hardware Envelope & Coordinate Convention

- **Spindle power envelope (`max_spindle_pwm = 0.90`):** `200 W` brushless DC spindle with closed-loop speed control. Stock Carvera Air firmware hard-clamps PWM at `0.90`, so available cutting headroom is `0.90 - base_pwm(rpm)` (not `1.0 - base_pwm`). Read the active machine's measured no-load PWM curve and structural resonance modes from `get_machine_fingerprint` rather than assuming defaults.
- **Spin-up surge & thermal range:** Exclude the ~2.5 s BLDC spin-up surge (`PWM = 0.90`) when evaluating steady-state cutting load. Well-tuned aluminum cutting keeps spindle temperature moderate (`~28–38 °C`).
- **Closed-loop stall behavior (`H:41`):** Stock Carvera Air `config.txt` sets `spindle.control_smoothing 2.5` (a 2.5 s low-pass filter inside the closed-loop spindle PID — keep firmware stock). A sudden bind trips the ESC's hardware alarm (`H:41`) before `PWM:` visibly spikes, and `H:41` does not clear with `$X` or `M999` — it requires a physical power-cycle (verify the cutter turns freely by hand while powered off, then `$H` homes Z straight up first). Rely on CNCdeck's ~50 ms acoustic RPM tracker and live Shadow Twin (`get_shadow_twin`) for early overload detection.
- **Plate-aligned stock coordinate convention:** In CNCdeck, `Stock.Size` is always plate/machine `[X, Y, Z]` with `Stock.Pose.Yaw = 0`. Clamping orientation (`0°` / `90°` / `180°` / `270°`) lives strictly on the vise jaws, never as a rotated stock frame. Always align `WorkOrigin` in CNCdeck with the program's actual `G54`/`G55` datum (e.g., stock center vs. front-left corner) so CutSim and post-run `kc11_scale` calibration match 100% of cutting moves.
- **Workholding rule:** Clamp the long side of rectangular stock in the vise whenever possible, and never fudge physical tool stickout in the tool library — split deep features across Op 1 and Op 2 instead.

---

## 2. Physical Tool Stickout, Collars, Material Rating & Tool Identity

- **Query the live tool library first (including `notes`):** Always inspect `cncdeck://tool-library` (and confirm physically with the operator before cutting) for each cutter's actual diameter, flute count, flute length (LOC), **stickout below the depth collar / collet nut**, and **material rating** in `notes`. Never assign a wood/plastic-only cutter (for example, a long-reach acrylic/wood spiral-O bit) to 6061 aluminum just because its flute length looks convenient.
- **Collar-limited stickout:** Many `1/8"` carbide tools have press-fit depth collars (~`18–19 mm` below collar). Always verify max cutting depth against stickout below the collar (relative to both raw stock `Z = 0` and faced top), leaving `≥ 1.0 mm` safety margin above the collar.
- **Stepped-shank (`shank_d > flute_d`) & flute-length (LOC) hard rule:** Whenever a cutter's shank diameter exceeds its flute diameter (e.g., `1/16"`, `5/64"` stub `SER 03S`, `3/32"`, `#40`, or single-form threadmills on a `1/8"` shank), **always populate `shank_diameter_mm` in CNCdeck's tool library** (so CutSim, `review_job`, and the Adversarial Gauntlet enforce `shank_stock_overlap` above `Z_cut + flute_length_mm`) and **never rely on `stickout_mm` alone**. Even with `shank_diameter_mm` set, before cutting deeper than **`flute_length_mm - 0.5 mm`** near any vertical wall, boss, or un-cleared rest-stock bridge, explicitly verify:
  - `wall_clearance ≥ (shank_d / 2) + prior_op_stock_to_leave + 0.30 mm` (accounting for the conical flute-to-shank taper transition and any `0.05–0.15 mm` stock left by prior roughing ops — not just nominal CAD!). If clearance fails, switch to a full-diameter cutter whose `LOC > cut_depth` (e.g., a `1/8"` `12 mm` LOC endmill) or add a local CAD wall relief.
- **Verify tool identity via collared TLO:** Lookalike tool tubes (e.g., `1/8"` vs. `1/16"` ball nose) are easy to swap by accident; collared tools repeat TLO within ~`0.01 mm`, so an unexpected TLO shift immediately flags a wrong cutter or unseated collar.

---

## 3. Deep Holes & Helical Boring in 6061 (Vacuum-Only)

Never run an unpecked tight helical bore deep into aluminum without flood/air-blast — chips pack solid, load ramps quickly, and the ESC latches `H:41`.

1. **Minimum hole-to-tool diameter ratio:** Require **`D_hole ≥ 1.25 × D_tool`** (`orbit_radius ≥ 0.15 × D_tool`) for unpiloted helical boring. For tight tap holes near tool diameter, **pilot-drill first** or use short `0.50 mm` chip-clearing pecks at conservative plunge feed (`~F100`).
2. **Check true 3D helix ramp angle, not just Z-pitch:**
   - Compute `ramp_deg = atan(pitch_per_rev / (2 · π · R_orbit))`.
   - Keep `ramp_deg ≤ 3–5°` in 6061 aluminum (a `0.10 mm` pitch on a `0.0625 mm` orbit is a **14.3°** plunge).
3. **Mandatory chip-clearing peck retracts:** Whenever blind hole depth exceeds **`2 × D_tool`**, retract fully above `Z = 0` (`Z = +2.0 mm`) every **`1.5–2.0 mm`** so the shop vacuum evacuates chips from the bore.
4. **Carbide peck drilling:** Always explicitly set **`cycle: "deep"`** (full `G83`-style chip-clearing retracts above the faced top — never leave CamCraft's `cycle: "auto"`, which may pick partial `G73` chip-break retracts!) with `0.75 mm` pecks. Watch RPM droop at lower speeds (`~7,000 RPM` has less closed-loop torque reserve than `10–12k RPM`); keep plunge feed conservative (`~F70–F90`) or step up RPM slightly if droop exceeds ~`7%`.
5. **Preflight check:** Run `simulate_cut` and `run_adversarial_gauntlet` and confirm **`warning_counts["steep_tight_helix"] == 0`** and **`warning_counts["deep_drill_no_full_retract"] == 0`**.

---

## 4. Surface Finish & Cosmetic Recipes (Solve It on the Mill)

### 3D Ball-Nose Mirror Finish
- **Leave real finishing stock:** Roughing must leave **`0.15–0.25 mm`** on 3D surfaces so the finishing ball nose takes a clean continuous chip (leaving `< 0.05 mm` risks skipping over roughing ridges).
- **Climb-only constant-scallop passes:** Use **100% climb milling** (same cut direction on every Z-slice, retract/return in air outside the wall — never zig-zag conventional+climb on visible curved faces).
- **Step-wall return clearance:** On 3D root fillets or reliefs bordering a taller vertical step/tower wall, **retract above the taller wall top** (or step laterally clear of the wall by **`≥ 0.5 mm`**) before executing any horizontal `G0` return move so the cutter shank/flute never skims the finished vertical wall.
- **Scallop target:** Keep surface step **`ds ≤ 0.075–0.080 mm`** on a `1/8"` (`R = 1.5875 mm`) ball nose → theoretical cusp height `ds² / (8 · R) ≤ 0.45–0.50 µm` (mirror-smooth to fingertip).
- **Analytic arcs:** Emit true **`G2`/`G3`** circular arcs on spherical/cylindrical slices (zero polygon faceting, zero Smoothieware lookahead stutter) and choose RPM via `predict_stability_lobes`.

### Curved-Rim, Perimeter & Bore Chamfers / Edge Breaks
- Whenever a 3D curved relief (such as a finger-grip hemisphere) intersects a flat top face, sweep a matching **`0.45–0.60 mm` × 45°** circular arc chamfer along the intersection curve, starting and ending cleanly outside the finished wall so it blends seamlessly into the perimeter chamfer.
- Verify exact finished wall coordinates from the outer finish pass before placing chamfer entry/exit points.
- **Break interior bore edges too:** On counterbored screw holes, chamfer/break **both** the outer counterbore rim (`0.25 mm`) **and** the inner through-bore entry/exit edges (`0.15–0.20 mm` light edge break) whenever reachable, so fastener holes have zero sharp burrs.

### Crisp Burr-Free Engraving + Top Face Sheen
- A `30°` V-bit always pushes a tiny `~0.03–0.05 mm` raised micro-burr lip along aluminum lettering.
- **Two-step finish:**
  1. Engrave **`0.30 mm`** deep with a fine `30°` metal engraving V-bit — inspect the posted `.nc` to verify every text group emitted cutting moves.
  2. Follow with a **`0.05 mm` (`2 thou`) single-direction climb skim-face** using a sharp single-flute aluminum flat endmill (lifting `1.0 mm` on return moves). This slices off 100% of the engraving burr, leaves `0.25 mm` crisp lettering, and gives the top face a uniform parallel machined sheen.

### Flat Datum, Mating-Plane & Post-Roughing Skim Finishing (Op 1 AND Op 2)
- **Never trust a single bidirectional `Face` pass on raw saw-cut stock for a finished mating, datum, or cosmetic face:** Saw-cut blanks vary in thickness across their footprint, bidirectional `Face` alternates climb/conventional passes (leaving palpable `~0.02–0.04 mm` step stripes), and hogging out a large interior cavity relieves internal 6061-T6 billet stress and subtly bows thin remaining perimeter walls.
- **Standard two-phase surfacing sequence (both Op 1 split planes and Op 2 exterior decks):**
  1. **Rough-flatten (`Face`):** Face raw saw-cut stock down to **`+0.04–0.05 mm` proud** of final datum/surface Z (`floor_stock: 0.04–0.05`).
  2. **Heavy roughing first:** Run deep cavity/pocket roughing (`3D Pocket` / `2D Pocket`) while the roughing tool is loaded so internal stress relief occurs *before* the final plane is established.
  3. **Post-roughing climb-only finish skim (`2D Offset`):** Finish the flat mating rim, datum deck, thermal pedestal, or outer face with a single-level **`0.04–0.05 mm` climb-only `2D Offset`** (`pass_start: "outside"`, `links.pass: "keep_down"`, `blend_turns: true`, `1.8–2.0 mm` stepover, `S12500 F450–480` on a `1/4"` 1F endmill).
  4. **Verify single Z-level in posted G-code:** In CamCraft `2D Offset`, setting `top_z` slightly above `bottom_z` (instead of `top_of_stock` with `stepdown > top_z - bottom_z`) can emit a redundant air-cut pass at `top_z`. Always check the posted `.nc` to confirm only **one** cutting Z level is emitted.

### Wet Mirror Facing (Single-Flute Aluminum Endmills)
- **Wide unidirectional climb stepover (`~65–70% D`):** Use `4.0–4.5 mm` stepover for a `1/4"` (`6.35 mm`) single-flute endmill and always cut in the same climb direction, lifting **`Z +1.0 mm`** on every return stroke. Avoid ultra-tight `0.5 mm` stepovers that drag the trailing edge across the finished surface 12× and leave scuff lines.
- **Skim DOC + thin wet lube film (vacuum OFF):** Take a **`0.03–0.05 mm`** finish skim with a light wet lubricant film applied across the face and the **shop vacuum OFF** so chips stay wet and clear without stripping the film.
- **Align cut vector with spindle tram:** Orient the unidirectional facing passes along the axis with the **least spindle tram nod** so adjacent stepovers blend smoothly without witness ridges.

### Single-Form Threadmilling
- **Always generate threadmilling toolpaths in CamCraft** (never hand-script raw threadmill G-code in Python). CamCraft emits helical Z-ramped lead-ins/lead-outs, 180° half-arcs, and orbit-scaled centerline feeds automatically.
- **Progressive radial passes (`≤ 0.09 mm` radial stepover + spring pass):** For single-form 3F carbide threadmills in 6061 aluminum, configure CamCraft for **`≤ 0.09 mm` radial DOC per pass** plus **1 spring pass** (e.g., **M3: 3 + 1 passes**, **M4: 4 + 1 passes**, **M5: 5 + 1 passes**). Never take a 2-pass `0.22–0.30 mm` radial cut — because 60° V-groove area scales as $a_e^2$, a `3×` deeper radial cut creates **`~10×` more chip area** and friction-welds dry aluminum onto the cutter.
- **Constant tooth-tip feed (`~200–220 mm/min`) & safe RPM (`≤ 13,000 RPM`):** Scale centerline feed with orbit radius (`F_center = F_edge × R_orbit / R_cut`, e.g., `F19 → F26 → F34 → F40 → F46` across 5 M5 passes). Check `predict_stability_lobes` and `list_cutting_calibrations` — never command `> 13,000 RPM` on Carvera Air (firmware clamps at `13,000 RPM`), and run dry with vacuum ON at `S9000–S10000` (or the stability-lobe sweet spot `≤ 13,000 RPM`) so multi-tool jobs stay fully autonomous.
- **Blind-hole depth stackup & fastener bottoming margin:** Before drilling/threadmilling blind holes, compute actual fastener engagement `screw_protrusion = L_screw - clamp_thickness_under_head` and program **full-pitch thread depth `≥ screw_protrusion + 1.5 mm`** with **pilot drill depth `≥ thread_bottom + 1.5–2.0 mm`** (absorbing the drill point cone, single-form unthreaded tip, and chamfer). Never size blind thread depth to nominal protrusion alone.
- **Pre-unclamp rule:** Always **test-thread physical screws while the part is still clamped on its work offset**! If any thread feels snug from aluminum springback, run a quick `+0.04 mm` pitch-diameter spring pass before unclamping.

---

## 5. Multi-Op Ordering, Clamping Geometry & Flip Registration (Op 1 → Op 2)

1. **Choose Op ordering from the Op 2 clamping silhouette first (Bottom-First vs. Top-First):**
   - Never default blindly to "top features in Op 1, flip upside-down in Op 2." Before programming Op 1, inspect what faces and edges will actually sit on the parallels and contact the vise jaws in Op 2.
   - **Use Bottom-First Op ordering** whenever a part has **stepped decks, a raised tower/flange, cantilevered ledges, or 3D reliefs on the top face** and a **large flat datum base on the bottom**:
     - **Op 1 (upside-down, flat base up):** Face the flat base datum (including any cosmetic base finish), profile the full outer perimeter `0.50 mm` past finished height (leaving a raw carrier hat in the jaws), and cut symmetric through-slots or datum bores that break through cleanly.
     - **Op 2 (right-side-up, flipped 180° around Y or X):** Seat the **dead-flat, full-footprint machined base directly on parallels or built-in parallel ledges** with uninterrupted parallel walls in the vise jaws. Face off the carrier hat, then machine all stepped decks, towers, pockets, 3D reliefs, threads, and engraving in one rigid setup — eliminating awkward step-clamping, custom risers, or an unnecessary 3rd Op.
   - **Verify three physical clamping clearances before locking in the Op order:**
     1. **Parallel ledge support:** Confirm any Op 1 through-slots, reliefs, or bores stay well clear of the vise parallel ledges so the flipped base seats on uninterrupted flat metal.
     2. **Op 1 jaw-top clearance:** Confirm the Op 1 outer perimeter depth (`finished_height + 0.50 mm`) clears the vise jaw tops by **`≥ 1.5–2.0 mm`** even at the thinnest corner of uneven saw-cut stock.
     3. **Op 2 jaw-top & collar clearance:** Confirm every Op 2 external stepped deck clears the vise jaw tops, and verify tool collar stickout against both the tallest top face and any deep recessed pockets/bores.
2. **Design Op 1 for Op 2 datum transfer:** Machine the outer perimeter (and, when top-first, at least one primary circular through-bore) **`0.50 mm` past finished part thickness** so Op 2 gets crisp parallel clamping walls and a clean XY datum (`boss_center` on finished outer walls or `bore_center` on an exposed through-bore) with zero witness step once the carrier hat comes off.
3. **Two-Probe Z Datum (immune to uneven saw-cut stock):**
   - Clamp the machined Op 1 outer walls resting cleanly on the vise step or parallels.
   - **Never infer parallel ledge Z from jaw-insert-top minus nominal `jaw_height_mm` without physical measurement:** Physical vise step heights can differ from nominal CAD by several tenths of a millimeter. Always **probe the exposed parallel, vise step, or fixture plate directly** (or record the physically measured `measured_step_height_mm` on the jaw pair); treat any unmeasured nominal step offset as rough-only.
   - Zero `G55 Z` at `Z_finished_top = Z_step + finished_part_height` so the finished Op 2 top face is `Z = 0` and all saw-cut hat stock sits at `Z > 0`.
   - Run a **Z Surface Map** (`review_surface_map` → `run_surface_map`) across the uneven saw-cut hat top to measure `Z_max_hat` and set a guaranteed-safe first facing pass Z without air-cutting or crashing into a high corner.
4. **Two-stage Op 2 (`G55`) with mandatory `+0.50 mm` proud caliper checkpoint:**
   - **Stage 2A (Hat removal to `+0.50 mm` proud):** Locate rough `G55` XY (`boss_center` on machined outer walls) and face off the carrier hat from `Z_max_hat` down to **`Z = +0.50 mm` proud** of finished thickness. Stop and **caliper actual part thickness front and back** to verify total height and parallelism, then skim the exact measured delta down to finished height (or `+0.05 mm` if leaving a post-engraving deburr skim).
   - **Stage 2B (Precision XY re-zero + features):** Probe **`boss_center`** on the finished Op 1 outer walls (Bottom-First) or **`bore_center`** inside an exposed Op 1 through-bore (Top-First) for `±0.01 mm` Op 1 ↔ Op 2 registration, then machine all remaining Op 2 features and chamfers.
5. **3D Probe Clearance, Feature Avoidance & `H:16` Recovery:**
   - **Clearance above the highest surrounding rim, not local touch Z:** For `review_general_probe` routines inside or spanning recessed pockets/cavities (`web`, `pocket`, `boss_center`), compute `clearance_mm` from the **lowest touched Z** (e.g., a pocket floor) so `Z_touch + clearance_mm` clears the **highest surrounding wall or rim by `≥ 4–5 mm`**.
   - **Never probe filleted corners or side-cutout zones:** On finished parts with chamfered/filleted corners or side port cutouts, verify every probe touch XY/Z lands on an **uninterrupted flat wall** (set `probe_depth_mm` above cutouts and well clear of corner radii), or combine two offset single-wall probes (`set_origin: false`) instead of `xy_corner`.
   - **`H:16` latched-probe recovery:** If the 3D probe trips `H:16` and stays physically deflected (red LED lit), **do not keep sending `$X` or lateral jogs** — Smoothieware immediately re-faults or drops the TCP session in a reconnect loop. Physically relieve stylus contact (or `$H` straight up only if unobstructed above), confirm the LED returns green, and power-cycle the controller if connection `generation` keeps cycling.

---

## 6. G-Code & CNCdeck Preflight Hygiene

- **Z-only first move:** Always start every program with a Z-only rapid (`G0 Z15.000`) before any XY motion.
- **Mandatory layer-end Z retract (zero floor-drag rapids):** At the end of EVERY facing, step-down, or roughing layer, emit a positive **`G0 Z` retract** (at least `+1.0 mm` above the just-cut floor, or above any adjacent step wall) before rapiding back to the start of the next layer. Never issue a horizontal/diagonal `G0 X... Y...` at cutting Z across a freshly milled surface.
- **Explicit XYZ after `M6`:** Always emit explicit `X`, `Y`, and `Z` on the first move after any `M6` tool change so CNCdeck's preflight path checker tracks 100% of moves (`geometry_complete: true`).
- **Sliced/continuation programs:** Convert any sub-`Z = 0` rapid approaches (`G0 ... Z<0`) entering previously machined pockets into feed-controlled `G1 ... F600` moves (and verify every following cutting move sets its own explicit `F`).
- **End-of-job clearance park:** End every program after `M5` by retracting and parking the gantry cleanly clear of the vise (e.g., `G0 Z45.000` → `G0 X130.000 Y90.000 Z45.000` in work coords for multi-tool programs, or `G53 G0 Z-2.000` → `G53 G0 X-2.000 Y-2.000` on single-tool programs).

---

## 7. Digital Twin Pre-Flight Gate (Before Cutting Metal)

Before running any new or modified aluminum program on the mill, run these CNCdeck MCP tools against the staged program:

1. **RPM Stability Lobes (`predict_stability_lobes`):** Query each cutter's stable RPM pockets against the machine's calibrated structural modes before posting CAM (or let Pareto tune `S` words automatically). Never command `> 13,000 RPM` on Carvera Air (firmware clamps at `13,000 RPM`).
2. **CutSim + Preflight Review (`simulate_cut` + `review_job`):** Confirm `0` blockers and `0` `steep_tight_helix` / `holder_stock_overlap` / `rapid_into_uncut_stock` / `rapid_skims_stock` / `through_cut_into_parallels` / `threadmill_excessive_radial_step` / `threadmill_flat_leadin` / `spindle_rpm_exceeds_limit` warnings.
   - **Mandatory simulated rest-stock & finish-pass completeness check (Op 1 + Op 2 combined):** Before posting or cutting, run CamCraft **`render_stock`** (inspecting every `3D Pocket` `"skipped levels / narrow"` note) and/or CNCdeck `simulate_cut` with `target_model_id` CAD diff across the **combined Op 1 + Op 2 sequence**. Audit every roughing op (`stock_to_leave > 0`) to confirm a paired finish op explicitly covers all mating faces, vertical walls, bosses/pins, stepped outer bezels, narrow port-divider webs, and Op 1 ↔ Op 2 through-window transitions — never assume an earlier roughing pass or partial touchup cleared them.
3. **Adversarial Gauntlet (`run_adversarial_gauntlet`):** Stress-test all 7 real-shop perturbations (nominal baseline, `+0.40 mm` saw-cut tall stock, `0.35°` skewed stock, `+0.05 mm` cutter runout, `-0.25 mm` proud-collar TLO, `+25%` chip-packing helix load, and mid-job Restart-from-Line safety). Address any critical failures before cutting.
4. **Virtual FAI (`run_virtual_fai`):** For critical bores, bosses, walls, or overall heights (especially Op 2 flips), pass the feature list and tolerances to verify predicted 95% CI, Cpk, and dominant error contributor (deflection, thermal drift, or probe/TLO stackup) before cutting metal.
5. **Pareto Optimization (`optimize_pareto_gcode`):** Compare the 4 Pareto candidates (`Fastest Safe`, `Balanced`, `Mirror Quiet`, `Chatter Tuned`) and persist the chosen candidate with `save_program`.
6. **Optional Full Simulator Dress Rehearsal (simulator-only):** Switch the simulator to `configure_simulator_faults(profile: "carvera-air", time_scale: 25, saw_cut_ripple_mm: 0.4)` to dry-run multi-tool jobs, probing, `inject_simulator_fault`, and `power_cycle_simulator` recovery before touching physical stock.

---

## 8. SolidCraft → CamCraft MCP Workflow

- **Never hand-script raw G-code in Python for standard CAM operations:** Always generate and post toolpaths through **CamCraft** (and immediately re-stage the posted `.nc` files into CNCdeck Setup Sheets so stale files are never cut). Hand-written G-code scripts bypass CamCraft's built-in retract, wall-clearance, helical lead-in, and orbit-scaled feed invariants. If CamCraft lacks a needed option, extend or fix CamCraft instead of writing a Python G-code generator.
- **SolidCraft modeling & pre-CAM 3-axis DFM checks:**
  - Use `model.select` (`mode: one`) to pick faces and edges unambiguously by type, direction, feature, or size rather than raw indices, and run `inspect.interference` on multi-body or fixture assemblies before exporting to CAM.
  - **Zero 3-axis undercuts:** Confirm every internal rabbet, step, and mating-insert flange is vertically accessible from its setup's `+Z` direction (verify printed/mating inserts against *machinable* geometry, not raw CAD booleans).
  - **Inside corner radius & real-world PCB clearances:** Account for the finishing cutter radius (`R ≥ D_tool / 2`) on all rectangular interior slots and pockets (oversize or add corner dogbones for square headers/connectors/inserts), and add **`≥ 0.4–0.5 mm` per side** clearance around nominal PCB outlines for panelization breakaway tabs ("mouse bites").
  - **Op 1 ↔ Op 2 through-feature overlap:** Whenever a through-window or through-pocket is roughed in Op 1 with a larger tool and finished in Op 2 with a smaller tool, extend Op 2's finish depth **`≥ 0.3–0.5 mm` past the Op 1 floor/step** so no roughing corner radius or stock-to-leave lip survives in the transition zone.
- **Exporting to CamCraft & CNCdeck:**
  - Export **STEP (`.step`)** with persistent face names whenever a design uses components/assemblies or if direct `.sc` import is rejected — CamCraft preserves the STEP B-rep face table. (Direct `.sc` import applies only to a single root-level B-rep body.)
  - **Upload & bind a matching target STL in CNCdeck** so `#prepare` automatically co-selects the CAD target for CutSim CAD Diff without cross-matching unrelated parts:
    - Use `import_workspace_model` (via `file_path` or `content_base64`) to upload the part STL, and pass its returned `id` as `target_model_id` (with optional `target_pose`) to `save_program`, `prepare_job`, `save_setup_sheet`, or `bind_job_target_model`.
    - Also follow the stem/slug filename convention (`<part_slug>.stl` or `<part_slug>_op1.stl` paired with `<part_slug>_op1.nc` / `<part_slug>_01_Op1.nc`) so local/manual uploads match cleanly and never cross-match unrelated parts sharing `"op1"`.
- **Programming in CamCraft:**
  - **Lock stock orientation, fixturing, and top-level WCS *before* creating toolpaths:** Confirm physical stock dimensions, vise clamping orientation (matching CNCdeck's live `cncdeck://workspace` jaw orientation — long side clamped across the jaws whenever possible), and WCS datum (e.g., front-left top corner `stock_point: {x: "min", y: "min", z: "max"}` matching CNCdeck's native `probe_stock` / `set_g54` origin) upfront using CamCraft's top-level setup/WCS controls (`set_part_axes` / `turn_part` + `set_stock` + `set_wcs` `rotation` / `stock_point`). Never program in an arbitrary orientation and retroactively rotate later if avoidable; if a setup is ever rotated after creating `Drill`/`Bore`/`Thread` ops, always re-run `detect_holes` (stored hole XY lists do not auto-rotate with `turn_part`) and inspect every tool segment's `work_bounds_mm` in `review_job`.
  - **Add `+4–7 mm` stock margin along the `Face` stepover axis (when clear of vise jaws):** CamCraft's `Face` operation overshoots by one tool radius along the raster sweep axis (`X`) but places the first and last stepover-axis (`Y`) passes strictly tangent to the stock box (zero overshoot). Oversizing the setup stock box along the stepover axis prevents thin edge fins on saw-cut blanks during deep hat-removal facing.
  - Set **per-operation spindle speed** directly on each op when tuning RPM to stability lobes rather than duplicating tools in the library.
  - Use **floor stock-to-leave** on 2D Face, Pocket, and Contour for the `+0.50 mm` Op 2 caliper checkpoint and the `+0.05 mm` post-engraving deburr skim.
  - Use **3D edge `Trace`** for curved-rim chamfers where a 3D relief meets a flat face.
  - Pass **`optimal_load`** (not `stepover`) for 2D/3D Adaptive and OffsetRings operations, and configure `links.approach` (`ramp_angle: 2.5–3.5°`, `ramp_feed: 250`, `plunge_feed: 90`, `plunge_height: 0.3–0.5 mm`) on 3D Pocket / OffsetRings so entries stay gentle and avoid excessive air-ramping.
  - **MCP gotchas & schema pitfalls:** Read [camcraft-mcp-notes.md](./references/camcraft-mcp-notes.md) before writing multi-op SolidCraft/CamCraft sequences (covers `.sc` binary archives, `name` vs. `operation` args, `generate({})` before `post`, and DXF/sketch constraints in turned setups).
