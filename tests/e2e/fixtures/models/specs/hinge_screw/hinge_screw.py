"""Head size of a hinge screw, for the dynamic-limits e2e test."""

__role__ = "spec"

from dataclasses import dataclass

from slidercad import param


@dataclass
class HingeScrewParams:
    """Head size of a hinge screw."""

    head_diameter: float = param(description="Head diameter", unit="mm", min=1.0, max=20.0)
    length: float = param(description="Shank length", unit="mm", min=2.0, max=40.0)
