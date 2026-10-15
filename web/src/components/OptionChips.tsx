import React, { useState } from "react";
import type { ParsedOptions } from "../format/options";

/** Pure join logic for a multi-select send, extracted so it is testable
 * without simulating DOM events (this project has no jsdom dependency;
 * node:test + react-dom/server covers STATIC shape, this covers the
 * actual selection behavior). Verbatim join, never markdown-interpreted,
 * matching the CLAUDE.md directive's "never prose questions" intent. */
export function joinSelectedOptions(options: string[], checked: ReadonlySet<number>): string {
  return options.filter((_, i) => checked.has(i)).join(", ");
}

/** Renders a parsed ` ```options `/` ```options-multi ` block as tappable
 * chips (single-select: tapping sends that exact line) or checkboxes
 * (multi-select: ticking any number, then "Use N selected" joins and
 * sends them together) -- docs/design-web-client.md section 2.6, the
 * web client's answer to the CLAUDE.md "ask with options, never prose
 * questions" directive. `onSend` receives the exact option text(s)
 * verbatim, joined with ", " for a multi-select send (never
 * markdown-interpreted, matching the directive). */
export function OptionChips(props: {
  parsed: ParsedOptions;
  onSend: (text: string) => void;
  disabled?: boolean;
}): React.ReactElement {
  const { parsed, onSend, disabled } = props;
  const [checked, setChecked] = useState<Set<number>>(new Set());

  if (parsed.kind === "single") {
    return (
      <div className="option-chips" role="group" aria-label="Choose one">
        {parsed.options.map((opt, i) => (
          <button
            key={i}
            type="button"
            className="option-chip"
            disabled={disabled}
            onClick={() => onSend(opt)}
          >
            {opt}
          </button>
        ))}
      </div>
    );
  }

  function toggle(i: number) {
    setChecked((prev) => {
      const next = new Set(prev);
      if (next.has(i)) next.delete(i);
      else next.add(i);
      return next;
    });
  }

  return (
    <div className="option-chips option-chips-multi" role="group" aria-label="Choose any that apply">
      {parsed.options.map((opt, i) => (
        <label key={i} className="option-checkbox">
          <input
            type="checkbox"
            checked={checked.has(i)}
            disabled={disabled}
            onChange={() => toggle(i)}
          />
          <span>{opt}</span>
        </label>
      ))}
      <button
        type="button"
        className="btn btn-primary option-use-selected"
        disabled={disabled || checked.size === 0}
        aria-label={`Use ${checked.size} selected option${checked.size === 1 ? "" : "s"}`}
        onClick={() => onSend(joinSelectedOptions(parsed.options, checked))}
      >
        Use {checked.size} selected
      </button>
    </div>
  );
}
