import vocab from "../../../contract/vocab.json";

// Owner-approved product vocabulary (Mission m-004f079c Stage 6). The labels
// come from contract/vocab.json concept_labels, bundled at build time, so a
// screen never carries its own spelling of a concept.
type ConceptId = keyof typeof vocab.concept_labels;

export function conceptLabel(id: ConceptId, plural = false): string {
  const entry = vocab.concept_labels[id];
  return plural ? entry.plural : entry.singular;
}
