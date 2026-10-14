import React from "react";

/** Every interactive control in this app renders through this component so
 * none can ship icon-only (the measured "unlabeled emoji buttons" finding,
 * design doc section 5.2): `label` is always visible text, and `title` (if
 * given) becomes the accessible name override for a dense icon+label
 * button. check_web_a11y.cjs asserts every <button> has one or the other. */
export function ActionButton(props: {
  label: string;
  onClick: () => void;
  disabled?: boolean;
  disabledReason?: string;
  variant?: "primary" | "secondary" | "danger";
  title?: string;
}): React.ReactElement {
  const { label, onClick, disabled, disabledReason, variant = "secondary", title } = props;
  return (
    <button
      type="button"
      className={`btn btn-${variant}`}
      onClick={onClick}
      disabled={disabled}
      title={disabled && disabledReason ? disabledReason : title}
      aria-label={label}
    >
      {label}
    </button>
  );
}
