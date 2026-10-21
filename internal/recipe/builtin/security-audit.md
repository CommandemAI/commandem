+++
title   = "Security Audit"
tags  = ["security", "audit", "vulnerabilities"]
level = "advanced"
+++
<!-- Security review of the project. -->
Perform a security review of **{{project}}** (`{{cwd}}`).

Look for: injection (shell/SQL/path), authentication and authorization gaps,
secret handling and accidental logging, unsafe deserialization, SSRF and
unbounded egress, and dependency risk. For each issue: the location, the
attack, the impact, and the remediation. Rank by exploitability x impact.
Note explicitly what you could NOT verify from the code alone.
