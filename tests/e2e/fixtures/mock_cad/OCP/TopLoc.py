"""Test-only mock OCP.TopLoc module. A mock shape is always where it was made."""


class TopLoc_Location:
    def IsIdentity(self) -> bool:
        return True
