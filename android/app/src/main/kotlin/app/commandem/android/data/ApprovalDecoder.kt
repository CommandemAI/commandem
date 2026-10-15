package app.commandem.android.data

import app.commandem.android.contract.approvals.Approval as WireApproval
import app.commandem.android.contract.approvals.Approvals as WireApprovals
import app.commandem.android.model.Approval
import app.commandem.android.model.ApprovalsResponse

/**
 * Decodes GET /api/approvals through the GENERATED API-contract type
 * (app.commandem.android.contract.approvals), per [SessionsDecoder]'s doc
 * comment. Approving/denying (POST /api/approvals/decision) is a
 * [CommandemApi.approvalDecision] call, not a decoder -- the request/
 * response shapes are small enough that [CommandemApi] builds/reads them
 * directly off the generated types without a separate domain wrapper (see
 * CommandemApi.kt's approvalDecision).
 */
object ApprovalsDecoder {
    fun decode(raw: String): ApprovalsResponse {
        val wire = lenientApiJson.decodeFromString(WireApprovals.serializer(), raw)
        return ApprovalsResponse(
            approvals = (wire.approvals ?: emptyList()).map { it.toDomain() },
            count = wire.count?.toInt() ?: 0,
        )
    }

    private fun WireApproval.toDomain() = Approval(
        id = id.orEmpty(),
        project = project.orEmpty(),
        tool = tool.orEmpty(),
        preview = preview.orEmpty(),
        diff = diff,
        pattern = pattern,
        kind = kind,
        runId = runID,
        createdAt = parseGoInstant(createdAt),
    )
}
