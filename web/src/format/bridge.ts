// How a Bridge tile and card count are worded. Pure, so the one rule that
// matters is unit-tested without a DOM: unknown is never drawn as zero, and
// a failed read never looks like an empty one (the shared dashboard rule in
// the Mac app's BridgeDashboard.countTile).
import type { BridgeResponse, BridgeTile } from "../api/types";

/** Where the Bridge read stands. "stale" is a failed poll over older data. */
export type BridgeReadPhase = "loading" | "failed" | "ok" | "stale";

export type TileTone = "needs" | "failed" | "neutral" | "quiet" | "unknown" | "loading";

export interface TileDef {
  id: "waiting" | "running" | "queued" | "failed";
  label: string;
}

/** The fixed tile row. Labels match the Mac Bridge; the server sends the
 * same ones, and these stand in while nothing has been read. */
export const BRIDGE_TILES: TileDef[] = [
  { id: "waiting", label: "Decisions" },
  { id: "running", label: "Running" },
  { id: "queued", label: "Queued" },
  { id: "failed", label: "Failed, last 24h" },
];

export interface TileView {
  id: string;
  label: string;
  value: string;
  detail: string;
  help: string;
  tone: TileTone;
}

export const UNKNOWN = "Unknown";
export const LOADING = "...";

/** A count the server vouched for, or null. A null, missing or non-numeric
 * value is unknown whatever `state` says, and state "unknown" is unknown
 * whatever `value` says: neither side alone can turn unknown into 0. */
export function knownCount(tile: Pick<BridgeTile, "state" | "value"> | undefined): number | null {
  if (!tile || tile.state === "unknown") return null;
  if (tile.state !== "ok" && tile.state !== "partial") return null;
  return typeof tile.value === "number" && Number.isFinite(tile.value) && tile.value >= 0 ? tile.value : null;
}

export function tileView(def: TileDef, tile: BridgeTile | undefined, phase: BridgeReadPhase, error?: string | null): TileView {
  const label = tile?.label || def.label;
  if (!tile) {
    if (phase === "loading") {
      return { id: def.id, label, value: LOADING, detail: "Reading", help: "Not read yet.", tone: "loading" };
    }
    return {
      id: def.id,
      label,
      value: UNKNOWN,
      detail: "Could not be read",
      help: error ? `The Bridge could not be read: ${error}` : "The server did not report this count.",
      tone: "unknown",
    };
  }
  const n = knownCount(tile);
  if (n === null) {
    const why = tile.reason ? ` ${tile.reason}` : "";
    return {
      id: def.id,
      label,
      value: UNKNOWN,
      detail: tile.state === "unknown" && tile.detail ? tile.detail : "Could not be read",
      help: `${tile.help ?? ""}${why}`.trim() || "The count is unknown, not zero.",
      tone: "unknown",
    };
  }
  const partial = tile.state === "partial";
  const tone: TileTone = n === 0 && !partial ? "quiet" : def.id === "waiting" ? "needs" : def.id === "failed" ? "failed" : "neutral";
  return {
    id: def.id,
    label,
    value: partial ? `${n}+` : String(n),
    detail: tile.detail,
    help: `${tile.help ?? ""}${partial && tile.reason ? ` ${tile.reason}` : ""}`.trim(),
    tone,
  };
}

export function bridgeTileViews(data: BridgeResponse | null, phase: BridgeReadPhase, error?: string | null): TileView[] {
  return BRIDGE_TILES.map((def) => tileView(def, data?.tiles?.find((t) => t.id === def.id), phase, error));
}

/** A card's count chip, or null when there is nothing to say. A null count
 * is spelled out as unknown; a zero is simply left off the card. */
export function cardCountLabel(noun: string, count: number | null | undefined, singular?: string): string | null {
  if (count === null || count === undefined) return `${noun}: unknown`;
  if (count === 0) return null;
  return `${count} ${count === 1 && singular ? singular : noun}`;
}

/** The notes above the cards: every tile that is not an exact count says
 * why, once. Running and Queued share a source, so their reason is merged. */
export function bridgeNotes(data: BridgeResponse | null): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const tile of data?.tiles ?? []) {
    if (tile.state === "ok" || !tile.reason) continue;
    const shared = tile.id === "running" || tile.id === "queued";
    const key = shared ? "runs" : tile.id;
    if (seen.has(key)) continue;
    seen.add(key);
    const subject = shared ? "Running and Queued" : tile.label;
    out.push(
      tile.state === "partial"
        ? `${subject} may be incomplete. ${tile.reason}`
        : `${subject} ${shared ? "are" : "is"} unknown, not zero. ${tile.reason}`,
    );
  }
  return out;
}
