+++
title   = "Plan a Refactor"
tags  = ["refactor", "architecture", "planning"]
level = "intermediate"
+++
<!-- Propose a staged, low-risk refactor plan. -->
Propose a refactor plan for **{{project}}** (`{{cwd}}`).

{{input}}

Identify the highest-leverage structural improvement, then break it into
small, independently-shippable, behavior-preserving steps. For each step give
the change, the files touched, the risk, and how to verify it (a test or a
check). Order the steps so the tree is releasable after each one. Flag
anything that cannot be done without a behavior change.
