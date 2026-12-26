# Designing for FDM Printing

Starting points for a 0.4 mm nozzle and 0.2 mm layers. Printers and filaments
differ, so make anything that has to fit a parameter and offer a test-fit
preset. Lengths are in mm.

## Orientation

Choose which way up the part prints first; most other choices follow.

- **Strength:** layers pull apart far more easily than plastic breaks along
  them. Run bending and pulling loads along the layers. A hook, clip or bracket
  is usually its side profile drawn flat on the bed and extruded: strong, and no
  supports.
- **Supports:** prefer a shape and orientation that need none, with a broad flat
  face down.
- **Holes** are roundest and most accurate with a vertical axis.
- **Looks:** top and side faces look best; the bottom copies the bed plate.

## Overhangs and bridges

- Faces up to **45° from vertical** print without support. Put a 45° chamfer or
  gusset under a shelf, boss or lip instead of a flat overhang.
- A flat **bridge** between two supports prints cleanly up to about 10, and sags
  more the longer it is.
- Edges on the bed get a **chamfer, not a fillet**: a fillet starts as a steep
  overhang.
- A **horizontal hole** sags at the top. Up to about 8 it is usually fine; above
  that, or for a fit, use a teardrop: the circle plus a 45° roof to a point at
  `radius * 1.41` above the centre, or flat-topped just above the circle.
- A **counterbore facing the bed** has an unsupported ceiling. Turn the head
  side up, or close the hole with a one-layer (0.2) membrane that bridges and is
  pushed out after printing; say so in the parameter description or README.

## Walls, floors and ribs

One line is about 0.45 wide.

| Feature        | Minimum | Ordinary   | Carries a load |
| :------------- | :------ | :--------- | :------------- |
| Wall           | 0.9     | 1.2 to 1.8 | 2.4 or more    |
| Floor or roof  | 0.8     | 1.2        | 2 or more      |
| Rib or gusset  | 0.9     | 1.2 to 1.8 | as the wall    |
| Upright pin, Ø | 3       | 5          | use a screw    |

- Set these as the `min` of the parameters, and clamp what is derived from them,
  such as a fillet radius that must stay under half a wall.
- For stiffness, add ribs, gussets or depth rather than a solid block. Fillet
  the inside corner where an arm meets its base: that is where it breaks.

## Fits

Holes come out smaller than drawn (often 0.1 to 0.3 on the diameter) and outer
sizes a little larger. **Clearance here is the gap on each side**: a socket for
a 10 peg with 0.2 clearance is 10.4. Say which you mean in the field's
description.

| Fit            | Clearance    | Behaves                          |
| :------------- | :----------- | :------------------------------- |
| Press          | 0 to 0.1     | Forced together, stays           |
| Snug           | 0.1 to 0.15  | Pushed together by hand          |
| Sliding        | 0.15 to 0.25 | Moves by hand (default 0.2)      |
| Loose          | 0.3 to 0.5   | Drops in                         |
| Print-in-place | 0.3 to 0.5   | Printed assembled without fusing |

- **Print-in-place** also needs a vertical gap of at least 0.4 (two layers), no
  supports inside the joint and chamfers where the joint meets the bed. Look at
  the gap with `preview --section`.
- **Elephant's foot:** the first layers squash outward by 0.1 to 0.3. Chamfer
  bed edges by 0.4, and give mating pegs and holes a lead-in chamfer.
- **A test-fit preset** prints only the mating feature: a ring, a slice.

## Screws, nuts and inserts

With the reference library, take sizes from its `machine_screw`, `nut` and
`heat_set_insert` specs, and hole cutters and printed threads from
`helpers/fasteners.py`, not from here.

| Screw | Clearance hole | Self-tapping pilot | Socket head Ø x h | 90° flat head Ø | Nut across flats x h |
| :---- | :------------- | :----------------- | :---------------- | :-------------- | :------------------- |
| M2    | 2.2            | 1.7                | 3.8 x 2           | 3.8             | 4 x 1.6              |
| M2.5  | 2.7            | 2.1                | 4.5 x 2.5         | 4.7             | 5 x 2                |
| M3    | 3.4            | 2.6                | 5.5 x 3           | 6               | 5.5 x 2.4            |
| M4    | 4.5            | 3.4                | 7 x 4             | 8               | 7 x 3.2              |
| M5    | 5.5            | 4.3                | 8.5 x 5           | 10              | 8 x 4                |

- **Counterbore:** head diameter + 0.8, head height + 0.4 deep. **Countersink:**
  head diameter + 0.6. Leave at least 2 of material under the head.
- **Screws into a wall or wood:** ask which. A usual default is a #8 (the spec's
  `no8`) or 4 mm countersunk wood screw: 4.5 hole, 8.5 countersink.
- A screwdriver needs a **straight path** to every head.
- **Self-tapping** into plastic: at least two diameters of thread, 2 of wall
  around it. For screws that come out often, use a nut or insert.
- **Captive nut:** pocket across flats + 0.3, height + 0.3, placed so the screw
  pulls the nut against solid plastic.
- **Heat-set insert:** inserts differ, so take the hole from its maker.
  Typically M2 3.2, M3 4.0, M4 5.6, M5 6.4; depth 1 more than the insert, at
  least 1.6 of wall (2 is better).

## Magnets

- Pocket diameter: 0.1 over the magnet to press it in, 0.3 over to glue it.
  Depth: 0.2 over its thickness. Face the pocket up where you can.
- Magnets often measure under nominal: use a spec the user can add theirs to.

## Snap fits and flexing parts

- A cantilever's strain is about `1.5 * thickness * deflection / length**2`.
  Keep it under 0.015 in PLA, 0.03 in PETG, ABS or nylon. Longer helps most.
- Print the beam so it bends **within** its layers, never across them. Fillet
  the root by at least half the thickness, and give the hook a 30° to 45°
  lead-in.

## Text

Bold sans-serif, letters at least 5 high with strokes of 0.6 or more, raised or
engraved 0.6. Engraved text on the top face is cleanest; on a side wall keep it
0.5 deep.

## Size, warping and material

- Common beds (X x Y x Z): 180 x 180 x 180 (A1 mini), 220 x 220 x 250 (Ender 3),
  250 x 210 x 220 (Prusa MK4S), 256 x 256 x 256 (Bambu A1, P1, X1). Ask which
  printer when a part passes 180. To split a larger one, give each piece a flat
  face to print on, join them with screws, pins or dovetails, and return them
  laid apart.
- A part taller than about five times its narrowest base width wobbles or comes
  loose: lay it down or widen the base.
- Large flat parts and sharp corners lift. Round the corners seen from above and
  avoid thick solid slabs, above all for ABS and ASA.
- **PLA** is stiff but softens near 55 °C and creeps under constant load: not
  for cars or sun. **PETG** is tougher, to about 70 °C. **ASA** and **ABS** take
  about 90 °C (ASA outdoors) and shrink, so check long fits. **TPU** flexes:
  thicker walls, and little or no clearance where it should grip.
