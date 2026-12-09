# Parametric Gridfinity Bin with Pred-Compatible Printable Label Holder

A modular, component-based 3D CAD generator written in Python using `build123d`. Designed for universal compatibility with Zack Freedman's open-source **Gridfinity** modular storage system and community creator **Pred**'s printable snap-in label standard ([Printables #592545](https://www.printables.com/model/592545-gridfinity-bin-with-printable-label-by-pred-parame)).

---

## Modular Component Architecture

Each geometric feature is implemented as an independent, standalone component function in [`gridfinity_bin.py`](gridfinity_bin.py) and composed cleanly in [`create_gridfinity_bin()`](gridfinity_bin.py):

1. **[`create_base_feet(params)`](gridfinity_bin.py)** *(via [`components/gridfinity_base`](../components/gridfinity_base/))*:
   - Builds the $N \times M$ array of 3-stage Gridfinity stacking feet ($0.8\,\text{mm}$ $45^\circ$ bottom chamfer, $1.8\,\text{mm}$ vertical step, $2.15\,\text{mm}$ $45^\circ$ upper chamfer).
   - Cuts optional corner magnet pockets at $26\,\text{mm}$ spacing, sized from the `magnet_disc` spec ($\varnothing 6.1 \times 2.2\,\text{mm}$ for the default $6\times 2\,\text{mm}$ magnet), and mounting screw through-holes (or disable `base` for a flat-bottom bin starting at $z = 0$).
2. **[`create_bin_body(params)`](gridfinity_bin.py)**:
   - Generates the outer bin shell from $z = 4.75\,\text{mm}$ up to $z = \text{grid\_z} \times \text{unit\_z}$.
   - Incorporates optional asymmetric drawer-spacer overhangs (`overhang.front`, `overhang.back`, `overhang.left`, `overhang.right`) with angled underside chamfers (`overhang.chamfer_angle`, $45^\circ$ by default; short bins with large overhangs flatten it to fit).
   - Cuts the $C_x \times C_y$ interior compartments and dividing walls.
3. **[`create_stacking_lip(params)`](gridfinity_bin.py)** *(via [`components/gridfinity_stacking_lip`](../components/gridfinity_stacking_lip/))*:
   - Generates a complete, unbroken concentric top stacking rim around all 4 straight walls and all 4 rounded corners.
   - Includes the internal $45^\circ$ support step below $z = \text{body\_h}$ (transitioning from `wall_thickness` to the $2.6\,\text{mm}$ lip depth) and the standard $0.7\,\text{mm} / 1.8\,\text{mm} / 1.9\,\text{mm}$ stacking profile above $z = \text{body\_h}$.
4. **[`create_compartment_scoops(params)`](gridfinity_bin.py)**:
   - Supports two scoop modes via `scoop.style`:
     - `"directional"` *(default)*: Generates true circular tangent finger-scoop ramps along any combination of `scoop.front_radius`, `scoop.back_radius`, `scoop.left_radius`, and `scoop.right_radius` (set any radius to `0.0` to disable that wall), adapting automatically to both vertical walls and angled overhang walls.
     - `"bowl"`: Generates a 360° all-around floor fillet of radius `scoop.bowl_radius` with cylindrical wall ramps and smooth spherical/toroidal corners around all 4 sides of every compartment so small parts slide out from any direction.
5. **[`create_label_holders(params)`](gridfinity_bin.py)** *(via [`components/gridfinity_label_holder`](../components/gridfinity_label_holder/))*:
   - Generates a continuous horizontal Pred-style label shelf deck at $z = \text{body\_h}$ supported by evenly spaced diagonal support fins (`label.fin_count`, `label.fin_max_span`, `label.fin_thickness`, `label.overhang_angle`) that bridge cleanly while preserving interior bin space underneath.
   - Cuts a two-tier recessed snap-in label socket into the top of the shelf matching standard 3D-printable Pred labels ($11.8\,\text{mm}$ deep, $36.8\,\text{mm}$ wide per 1U) with self-contained undercut side-tab slots ($1.2\,\text{mm}$ tall beneath a $0.6\,\text{mm}$ top retention roof flush with $z = \text{body\_h}$), locking down both outer and inner label tabs without interfering with upper bin stacking.
   - Supports flexible label placement and sizing:
     - `placement`:
       - `"center"` *(default)*: Centers the `units` label across the bin width.
       - `"left"`: Left-aligns the `units` label (starting at column 1).
       - `"right"`: Right-aligns the `units` label (ending at column `grid_x`).
       - `"per_column"`: Places one standard 1U label per $42\,\text{mm}$ grid column along X.
     - `units`: Number of grid units wide ($1, 2, 3\dots$) for custom labels (width $= U \times 42.0 - 5.2\,\text{mm}$).
     - `column`: Optional 1-indexed column start ($1\dots\text{grid\_x}$) to place a custom label at an exact unit column, overriding `"center"`/`"left"`/`"right"`.
     - `shelf_full_width`: If `False` *(default)*, the shelf deck only spans the width of the label with dedicated outer boundary fins at open edges, maximizing open vertical clearance in the rest of the bin; if `True`, the shelf deck spans the full compartment row width.

---

## Parameters Reference (`GridfinityBinParams`)

All geometric parameters are defined in [`GridfinityBinParams`](gridfinity_bin.py):

| Parameter | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `core.grid_x` | `int` | `2` | Number of grid units along X (width) |
| `core.grid_y` | `int` | `2` | Number of grid units along Y (length/depth) |
| `core.grid_z` | `int` | `6` | Number of height units along Z |
| `core.unit_size` | `float` | `42.0` | Base XY grid pitch in mm (standard Gridfinity = $42.0\,\text{mm}$) |
| `core.unit_z` | `float` | `7.0` | Height Z unit pitch in mm (standard Gridfinity = $7.0\,\text{mm}$) |
| `core.grid_clearance` | `float` | `0.5` | Total XY clearance gap between bins in mm ($0.25\,\text{mm}$/side) |
| `core.wall_thickness` | `float` | `1.2` | Exterior wall thickness in mm (3 perimeters w/ $0.4\,\text{mm}$ nozzle) |
| `core.floor_thickness` | `float` | `2.0` | Solid floor thickness above base feet sockets in mm |
| `core.corner_radius` | `float` | `3.75` | Outer vertical corner radius in mm ($4.0\,\text{mm} - 0.25\,\text{mm}$ inset) |
| `base` (`GridfinityBaseParams \| None`) | `group(...)` | Enabled | Base feet component (`components/gridfinity_base`; disable for a flat-bottom bin starting at $z = 0$) |
| `base.magnets` | `bool` | `False` | Cuts 4 corner magnet pockets per foot cell |
| `base.magnet` (`MagnetDiscParams`) | `group(...)` | $6\times 2\,\text{mm}$ | Magnet size from the [`magnet_disc`](../specs/magnet_disc/) spec; add your own measured size there |
| `base.magnet_clearance` | `float` | `0.1` | Extra pocket diameter over the magnet in mm |
| `base.magnet_recess` | `float` | `0.2` | Extra pocket depth in mm, so magnets sit just below the foot |
| `base.screws` | `bool` | `False` | Cuts through-holes for mounting screws |
| `base.screw_diameter` | `float` | `3.0` | Screw through-hole diameter in mm |
| `stacking_lip` (`GridfinityStackingLipParams \| None`) | `group(...)` | Enabled | Stacking lip component (`components/gridfinity_stacking_lip`) |
| `stacking_lip.top_flat` | `float` | `0.6` | Flat top rim width in mm; the lip height follows as `4.4 - top_flat` (3.8 mm by default) to keep the 45° seating chamfer |
| `label` (`GridfinityLabelHolderParams \| None`) | `group(...)` | Enabled | Pred-compatible label holder component (`components/gridfinity_label_holder`) |
| `label.shelf_full_width` | `bool` | `False` | If False, shelf deck is sized to label; if True, spans full row width |
| `label.placement` | `str` | `"center"` | `"center"`, `"left"`, `"right"`, or `"per_column"` |
| `label.units` | `int` | `1` | Width of label in grid units ($1, 2, 3\dots$, clamped to `grid_x`) |
| `label.column` | `int \| None` | `None` | Specific 1-indexed column start ($1\dots\text{grid\_x}$) |
| `label.wall` | `str` | `"back"` | Compartment wall (`"back"` or `"front"`) where label shelf mounts |
| `label.width_margin` | `float` | `5.2` | Margin subtracted from unit width for pocket X span ($36.8\,\text{mm}$ per 1U) |
| `label.height` | `float` | `11.8` | Label plate depth (Y) in mm (fits $\sim 11.3$–$11.5\,\text{mm}$ label with clearance) |
| `label.thickness` | `float` | `1.2` | Recessed pocket & tab slot height (Z) in mm (allows for $0.6\,\text{mm}$ roof bridge sag) |
| `label.shelf_depth` | `float` | `14.5` | Total inward depth (Y) of the supporting shelf overhang in mm |
| `label.shelf_thickness` | `float` | `2.6` | Vertical thickness of shelf deck in mm ($0.6$ roof + $1.2$ slot + $0.8$ floor) |
| `label.fin_count` | `int \| None` | `None` | Manual fin count override per compartment (`None` = auto-calculate) |
| `label.fin_max_span` | `float` | `12.0` | Max unsupported bridge span in mm when `fin_count` is `None` |
| `label.fin_thickness` | `float` | `0.8` | Thickness (X) of each diagonal support fin in mm |
| `label.overhang_angle` | `float` | `35.0` | Support fin angle underneath the label shelf in degrees |
| `label.tab_width` | `float` | `6.8` | Width (Y) of side snap-in retention tab slots in mm |
| `label.tab_extension` | `float` | `0.8` | Extension (X) of side retention tab notches per side in mm |
| `scoop.enabled` | `bool` | `True` | Master toggle: enables/disables all ergonomic finger scoops |
| `scoop.style` | `str` | `"directional"` | `"directional"` (per-wall radii) or `"bowl"` (360° all-around floor fillet) |
| `scoop.bowl_radius` | `float` | `8.0` | 360° all-around floor fillet radius in mm when `scoop.style="bowl"` |
| `scoop.front_radius`| `float` | `12.0` | Front ($-Y$) concave finger scoop radius in mm (`0.0` to disable) |
| `scoop.back_radius` | `float` | `6.0` | Back ($+Y$) concave finger scoop radius in mm (`0.0` to disable) |
| `scoop.left_radius` | `float` | `0.0` | Left ($-X$) concave finger scoop radius in mm (`0.0` to disable) |
| `scoop.right_radius`| `float` | `0.0` | Right ($+X$) concave finger scoop radius in mm (`0.0` to disable) |
| `dividers.enabled` | `bool` | `False` | Master toggle: enables/disables interior dividing walls |
| `dividers.x` | `int` | `1` | Number of interior divider walls along X (`0` = undivided) |
| `dividers.y` | `int` | `0` | Number of interior divider walls along Y (`0` = undivided) |
| `dividers.thickness` | `float`| `1.2` | Wall thickness of internal dividing walls in mm |
| `overhang.enabled` | `bool` | `False` | Master toggle: enables/disables drawer spacer gap overhangs |
| `overhang.front`| `float` | `0.0` | Body extension past front ($-Y$) grid boundary in mm |
| `overhang.back` | `float` | `0.0` | Body extension past back ($+Y$) grid boundary in mm |
| `overhang.left` | `float` | `0.0` | Body extension past left ($-X$) grid boundary in mm |
| `overhang.right`| `float` | `0.0` | Body extension past right ($+X$) grid boundary in mm |
| `overhang.chamfer_angle` | `float` | `45.0` | Underside transition angle; flattened automatically if the bin is too short for it |

---

## Export Configuration

Standalone exports write to the gitignored repo-root `exports/` folder and are controlled by the top-level variables in [`gridfinity_bin.py`](gridfinity_bin.py):

```python
EXPORT_STL: bool = False  # Save .stl to repo-root exports/ (default: False)
EXPORT_STEP: bool = False  # Save .step to repo-root exports/ (default: False)
```
