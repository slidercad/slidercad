"""Reusable Gridfinity Pred-compatible Label Holder component package."""

from .gridfinity_label_holder import (
    LABEL_ROOF_THICKNESS,
    GridfinityLabelHolderParams,
    LabelRoom,
    compute_label_pocket_specs,
    compute_label_shelf_intervals,
    create,
    create_label_slot_cutouts,
)

__all__ = [
    "LABEL_ROOF_THICKNESS",
    "GridfinityLabelHolderParams",
    "LabelRoom",
    "compute_label_pocket_specs",
    "compute_label_shelf_intervals",
    "create",
    "create_label_slot_cutouts",
]
