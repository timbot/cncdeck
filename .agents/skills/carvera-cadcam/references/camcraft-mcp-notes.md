# CamCraft & SolidCraft MCP Quick Reference

High-frequency MCP gotchas to avoid wasted retries when driving SolidCraft and CamCraft programmatically.

## SolidCraft MCP
- **`.sc` files are binary ZIP archives:** Never call `read_file` on a `.sc` file. Query features, sketches, and bodies via `inspect_design` or `call_command` (e.g., `timeline.inspect`).
- **Confirm SolidCraft GUI is running before mutating:** If the SolidCraft desktop app is not open, MCP calls connect to an empty headless session (missing loaded features, invisible to the user). Verify `inspect_design` shows the expected bodies/timeline before issuing edits.
- **Unambiguous selection:** Use `model.select` (`mode: one`) by type, direction, feature, or size rather than raw face/edge indices, and run `inspect.interference` before exporting STEP/STL.

## CamCraft MCP
- **`optimal_load`, never `stepover`, on Adaptive & OffsetRings:** Both 2D/3D `Adaptive` and `OffsetRings` reject `stepover`. Pass `optimal_load` (`stepover / D_tool`, `≤ 0.5`) and omit `stepover`.
- **Argument naming (`name` vs. `operation`):**
  - `edit_operation`, `generate`, `delete_operation`, `reorder_operation`, `rename_operation`, and `set_operation_coolant` take **`name`**.
  - `set_operation_geometry` and `get_operation_geometry` take **`operation`**.
- **Regenerate the whole setup before `post`:** Calling `edit_operation` or `generate({"name": "..."})` on one op invalidates downstream ops (`inputs moved since generation`). Always call `generate({})` (no `name`) and `verify({})` before `post`.
- **DXF / sketch boundary restrictions:**
  - DXF sketch boundaries are rejected in setups that use `turn_part` (part alignment) — either program in the un-turned frame, pick solid model boundaries instead, or use a clean touchup setup whose stock/part isn't turned.
  - Operations driven purely by a DXF profile without a solid model cannot reference model-dependent boundaries or stock-silhouette ops; pick the solid model or appropriate 2D chain source.
  - Per-chain `side` and `reverse` in `set_operation_geometry` require individual **`sketch_chain`** IDs, not `sketch_layer:outline` or B-rep `chain:...` IDs.
  - Before `delete_setup`, delete any DXF profiles placed inside that setup first.
- **Staged facing & single-level `2D Offset`:**
  - `Face` with `floor_stock` requires `top_z` to be explicitly set, and staged facing requires a positive `stepdown`.
  - For a single-level finish skim in `2D Offset`, set `top_z` to `top_of_stock` with `stepdown > (top_z - bottom_z)` (and ensure `top_z` resolves above `bottom_z`), then verify the posted `.nc` emits only one cutting Z level.
- **Whole-model `Contour` sectioning:** If whole-model `Contour` stops partway down (`cannot section deeper`), pick the explicit silhouette/wall chain rather than relying on whole-model sectioning.
- **Post-turn hole re-detection:** Stored hole XY lists in `Drill` / `Bore` / `Thread` ops do not auto-rotate when `turn_part` is applied after creation — always re-run `detect_holes` and check `work_bounds_mm` in `review_job`.
