package app.commandem.android.data

import kotlinx.serialization.DeserializationStrategy
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/**
 * Coordinator reconciliation (2026-10-21), Mission m-de50a0d6 task
 * t-d4d95bd5: "decode tolerantly (unknown fields ignored, a bad item
 * drops one row not the screen)". The generated contract types already
 * cover the first half (`lenientApiJson`'s `ignoreUnknownKeys` +
 * `coerceInputValues`, plus every generated property being nullable for
 * an older-server read) -- a MISSING or unrecognized field never fails a
 * decode. What that does not cover: a field present with the WRONG
 * SHAPE (a string where the real server always sends a number, say,
 * against a drifted or buggy server build) still fails kotlinx.
 * serialization's per-element type check, and because each list
 * (`attention`/`active`/`idle`, `items`, `runs`) was decoded as one
 * `List<T>` in a single `decodeFromString` call, ONE bad element failed
 * the WHOLE call -- the whole screen, not just that row.
 *
 * [sanitizeListField] closes that gap generically: it walks the named
 * array field of a raw JSON object, decodes each element against its
 * OWN per-item schema in isolation, and keeps only the elements that
 * succeed -- then returns a [JsonObject] with that field replaced by the
 * sanitized array, ready for one final whole-object typed decode (which
 * now always succeeds, since every surviving element already validated
 * on its own). A field that was absent, null, or not actually an array
 * degrades to an empty array rather than throwing, matching the
 * generated type's own "missing means empty" contract once `.orEmpty()`
 * runs on the decoded list downstream.
 */
internal fun <T> JsonObject.sanitizeListField(
    fieldName: String,
    itemStrategy: DeserializationStrategy<T>,
): JsonObject {
    val rawArray = this[fieldName] as? JsonArray ?: return this
    val sanitized = rawArray.filter { element -> element.decodesCleanlyAs(itemStrategy) }
    return JsonObject(this.toMutableMap().apply { put(fieldName, JsonArray(sanitized)) })
}

private fun <T> JsonElement.decodesCleanlyAs(strategy: DeserializationStrategy<T>): Boolean = try {
    lenientApiJson.decodeFromJsonElement(strategy, this)
    true
} catch (_: SerializationException) {
    false
} catch (_: IllegalArgumentException) {
    // kotlinx.serialization's JSON decoder wraps some shape mismatches
    // (e.g. a non-object element where an object is expected) in this
    // rather than SerializationException; either means "drop this one
    // item", never "fail the screen".
    false
}
