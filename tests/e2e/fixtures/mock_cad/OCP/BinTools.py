"""Test-only mock OCP.BinTools module: a shape written out is its bounding box."""

import enum


class BinTools_FormatVersion(enum.Enum):
    BinTools_FormatVersion_CURRENT = 4


class BinTools:
    @staticmethod
    def Write_s(shape, stream, with_triangles, with_normals, version) -> None:
        stream.write(repr(shape.bbox).encode())
