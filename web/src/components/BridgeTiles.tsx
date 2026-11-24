import React from "react";
import type { TileView } from "../format/bridge";

/** The Bridge tile row: one button per count. A tile is always a labelled
 * button (label, value and detail are all visible text), and its `title`
 * carries the "why am I seeing this" help. The grid wraps; it never scrolls
 * sideways and never clips a tile. */
export function BridgeTiles(props: { tiles: TileView[]; onOpen: (id: string) => void }): React.ReactElement {
  return (
    <div className="dash-tiles" role="group" aria-label="Bridge summary">
      {props.tiles.map((tile) => (
        <button
          key={tile.id}
          type="button"
          className={`dash-tile dash-tile-${tile.tone}`}
          data-tile={tile.id}
          title={tile.help}
          aria-label={`${tile.label}: ${tile.value}. ${tile.detail}`}
          onClick={() => props.onOpen(tile.id)}
        >
          <span className="dash-tile-label">{tile.label}</span>
          <span className="dash-tile-value">{tile.value}</span>
          <span className="dash-tile-detail">{tile.detail}</span>
        </button>
      ))}
    </div>
  );
}
