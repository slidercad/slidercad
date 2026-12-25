from dataclasses import dataclass, field
import build123d as b3d


@dataclass
class StdlibDataclassParams:
    """Plain stdlib dataclass model without the slidercad package."""

    width: float = field(
        default=12.0,
        metadata={"description": "Box width", "unit": "mm", "min": 2.0, "max": 100.0},
    )
    depth: float = field(
        default=18.0,
        metadata={"description": "Box depth", "unit": "mm", "min": 2.0, "max": 100.0},
    )
    height: float = field(
        default=6.0,
        metadata={"description": "Box height", "unit": "mm", "min": 1.0, "max": 50.0},
    )


def export_filename(params: StdlibDataclassParams) -> str:
    return f"stdlib_box_{int(round(params.width))}x{int(round(params.depth))}mm"


def create_stdlib_dataclass(params: StdlibDataclassParams):
    part = b3d.Box(params.width, params.depth, params.height)
    part.label = "StdlibBox"
    return part
