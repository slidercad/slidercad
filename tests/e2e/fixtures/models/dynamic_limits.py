from dataclasses import dataclass

import build123d as b3d
from slidercad import group, param
from specs.hinge_screw.hinge_screw import HingeScrewParams


@dataclass
class DynamicLimitsParams:
    """Model whose limits, visibility and spec presets depend on its other values."""

    depth: float = param(20.0, description="Depth", unit="mm", min=2.0, max=100.0)
    width: float = param(8.0, description="Width", unit="mm", min=1.0, max=lambda p: p.depth / 2)
    solid: bool = param(False, description="Solid")
    count: int = param(3, description="Count", min=1, max=10, when=lambda p: not p.solid)
    ear_width: float = param(6.0, description="Hinge ear width", unit="mm", min=2.0, max=30.0)
    screw: HingeScrewParams = group(
        HingeScrewParams,
        preset="small",
        compatible=lambda s, p: s.head_diameter <= p.ear_width or "Head too wide for the hinge ear",
    )
    # Auto: None means "let the model choose", and the function names the preset it stands for.
    auto_screw: HingeScrewParams | None = group(
        HingeScrewParams,
        preset=lambda p: "wide" if p.depth > 10 else "small",
        enabled=False,
    )


def create_dynamic_limits(params: DynamicLimitsParams):
    return b3d.Box(min(params.width, params.depth / 2), params.depth, 5)
