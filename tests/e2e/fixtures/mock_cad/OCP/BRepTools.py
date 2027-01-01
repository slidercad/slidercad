"""Test-only mock OCP.BRepTools module. A mock shape keeps no mesh to clean."""


class BRepTools:
    @staticmethod
    def Clean_s(shape) -> None:
        pass
