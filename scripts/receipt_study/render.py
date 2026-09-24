"""Render the three study arms from one shared `run_data` bundle.

Each arm is a plain HTML fragment built from the SAME underlying sanitized
run evidence (design-526, "Arms") -- arm A and B are strict subsets of the
fields arm C shows in full, so no arm is given information invented for it.
The prototype is static: links in arm C are rendered as inert text, and
docs/receipt-study/README.md records that clicks are not compared.
"""
import hashlib
import html


def _esc(v):
    return html.escape(str(v))


def hash_artifacts(artifact_files):
    """sha256 over the sorted (path, content) pairs in a file subset."""
    h = hashlib.sha256()
    for path in sorted(artifact_files):
        h.update(path.encode("utf-8"))
        h.update(b"\0")
        h.update(artifact_files[path].encode("utf-8"))
        h.update(b"\0")
    return h.hexdigest()


def hash_text(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


_VERIFIER_FILENAME_MARKERS = ("verifier", "grade")


def split_artifact_and_verifier_files(artifact_files):
    """Partition a scenario's bundled files into the artifact subset (diff,
    check output, ...) and the verifier subset (verifier.json, grade.json).
    Any filename containing a verifier-marker word is a verifier file."""
    artifact, verifier = {}, {}
    for path, content in artifact_files.items():
        target = verifier if any(m in path for m in _VERIFIER_FILENAME_MARKERS) else artifact
        target[path] = content
    return artifact, verifier


def source_hashes(artifact_files, rendered_receipt_html):
    """The three frozen hashes design.md requires per scenario: "the source
    artifact, receipt, and verifier hashes." The receipt hash covers the
    rendered evidence-receipt (arm C) HTML, so an accidental post-freeze edit
    to the canonical receipt view is detectable."""
    artifact_subset, verifier_subset = split_artifact_and_verifier_files(artifact_files)
    return {
        "artifact_sha256": hash_artifacts(artifact_subset),
        "verifier_sha256": hash_artifacts(verifier_subset),
        "receipt_sha256": hash_text(rendered_receipt_html),
    }


def render_arm_a(run_data):
    """Arm A: the agent's final message plus basic project/elapsed/branch metadata."""
    return (
        '<div class="arm arm-a">'
        '<div class="agent-message">%s</div>'
        '<dl class="meta">'
        "<dt>Project</dt><dd>%s</dd>"
        "<dt>Elapsed</dt><dd>%s</dd>"
        "<dt>Branch</dt><dd>%s</dd>"
        "</dl></div>"
    ) % (
        _esc(run_data["agent_message"]),
        _esc(run_data["project"]),
        _esc(run_data["duration"]),
        _esc(run_data["branch"]),
    )


def render_arm_b(run_data):
    """Arm B: the current shipped receipt row."""
    rows = [
        ("Project", run_data["project"]),
        ("Task", run_data["task"]),
        ("Stop reason", run_data["stop_reason"]),
        ("Cost", "$%.2f" % run_data["cost_usd"]),
        ("Duration", run_data["duration"]),
        ("Branch", run_data["branch"]),
        ("Diffstat", run_data["diffstat"]),
    ]
    if run_data.get("verify_rejection_count") is not None:
        rows.append(("Verify rejections", str(run_data["verify_rejection_count"])))
    body = "".join("<dt>%s</dt><dd>%s</dd>" % (_esc(k), _esc(v)) for k, v in rows)
    return '<div class="arm arm-b"><dl class="meta">%s</dl></div>' % body


def render_arm_c(run_data):
    """Arm C: the phase-525 evidence receipt (outcome, per-claim checks,
    findings, limitations, provenance, and inert links to the exact evidence).
    """
    claim_rows = "".join(
        '<li class="claim claim-%s"><span class="status">%s</span> %s</li>'
        % (
            _esc(c["status"]),
            "established" if c["status"] == "established" else "not established",
            _esc(c["text"]),
        )
        for c in run_data["claims"]
    )
    finding_rows = "".join("<li>%s</li>" % _esc(f) for f in run_data["findings"])
    limitation_rows = "".join("<li>%s</li>" % _esc(l) for l in run_data["limitations"])
    links = run_data["links"]
    link_rows = "".join(
        "<dt>%s</dt><dd class=\"inert-link\">%s</dd>" % (_esc(k), _esc(v))
        for k, v in links.items()
    )
    return (
        '<div class="arm arm-c">'
        '<div class="outcome"><span class="label">Outcome</span> %s'
        '<span class="label">Required action</span> %s</div>'
        '<h4>Completion claims</h4><ul class="claims">%s</ul>'
        '<h4>Evidence and findings</h4><ul class="findings">%s</ul>'
        '<h4>Limitations / unknowns</h4><ul class="limitations">%s</ul>'
        '<dl class="meta">'
        "<dt>Provenance</dt><dd>%s</dd>"
        "<dt>Freshness</dt><dd>%s</dd>"
        "<dt>Branch</dt><dd>%s</dd>"
        "<dt>Cost</dt><dd>$%.2f</dd>"
        "<dt>Duration</dt><dd>%s</dd>"
        "%s"
        "</dl></div>"
    ) % (
        _esc(run_data["outcome_class"]),
        _esc(run_data["required_action"]),
        claim_rows,
        finding_rows,
        limitation_rows,
        _esc(run_data["provenance"]),
        _esc(run_data["freshness"]),
        _esc(run_data["branch"]),
        run_data["cost_usd"],
        _esc(run_data["duration"]),
        link_rows,
    )


RENDERERS = {"A": render_arm_a, "B": render_arm_b, "C": render_arm_c}


def render_all_arms(run_data):
    return {arm: renderer(run_data) for arm, renderer in RENDERERS.items()}
