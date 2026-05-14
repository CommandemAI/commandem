"""polaris: personal command center for coordinating coding work across projects.

Receives status from multiple sources (git, gh, beacon, claude sessions) and
dispatches work back (open project in claude, in VS Code, in terminal). Local
first (JSONL store under ~/Library/Application Support/polaris/); optional
sync targets like Notion are out of scope for the core.
"""

__version__ = "0.1.0"
