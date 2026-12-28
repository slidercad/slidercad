# Gridfinity Bin

Storage bin for Zack Freedman's Gridfinity system, with a slot for a printed snap-in label. Labels made for [Pred's bins](https://www.printables.com/model/592545-gridfinity-bin-with-printable-label-by-pred-parame) fit it.

## Features

- Any size in standard grid units, with a stacking lip
- Snap-in labels, one for the bin or one for each column
- Scooped walls, or a floor rounded on all sides, so small parts slide out
- Dividers in both directions
- Magnet pockets and screw holes in the feet, or a flat bottom
- Walls that widen over the base to use the gap at the edge of a drawer

## Measuring and Fit

If labels are hard to snap in or buckle upward, raise the label holder's **Thickness** or **Height**, or lower **Width Margin**.

For magnets, turn on **Base Magnet Pockets** and pick a size under **Magnet**. If yours measure differently from the listed size, add their real size to the [Magnet Disc](../specs/magnet_disc/) spec and pick that.

## Parameters

### Label Holder

**Column** starts the label at an exact grid column and overrides the left, center or right setting in **Placement**.

The shelf is normally only as wide as the label, which leaves the rest of the bin open. Turn on **Shelf Full Width** to run it across the whole compartment.

### Scoop

Each radius stops where the compartment has no more room. Scoops on opposite walls share the floor, so turning one off (0) leaves more room for the other.

With an overhang, a **bowl** is made of a ramp against each of the four walls, so its corners have a crease instead of a round.

### Overhang

A baseplate rarely fills a drawer exactly. Overhang widens the upper part of the bin on the sides you choose, so it fills the leftover gap while the feet stay on the grid. Measure the gap from the edge of the baseplate to the side of the drawer, and leave a little room for the bin to lift out.

The widening happens along a slope under the bin. **Chamfer Angle** stops at the steepest slope the bin has room for. A short bin with a large overhang has no room even for 30°, so the setting is hidden, and the slope is flatter and may need supports.
