import React from "react";

/** Brand-only leaf; inherited heading/button fonts and accessible spelling stay intact. */
export function BrandWordmark(): React.ReactElement {
  return <span className="brand-wordmark" aria-label="Commandem">Command<span className="wordmark-suffix">em</span></span>;
}
