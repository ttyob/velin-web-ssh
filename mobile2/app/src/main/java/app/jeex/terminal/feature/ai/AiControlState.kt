package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiControlResult
import app.jeex.terminal.core.model.AiControls

// Older non-Claude servers only supplied success. Claude must provide an
// explicit acknowledgement; its old success response merely echoed input.
internal fun aiControlConfirmed(result: AiControlResult): Boolean =
    result.confirmed || (result.cli in setOf("codex", "agy") && result.success)

internal fun aiControlsAfterResult(current: AiControls, result: AiControlResult): AiControls {
    if (!aiControlConfirmed(result)) return current.copy(reason = result.reason.ifBlank {
        "命令已提交，尚未确认生效；请查看终端回执"
    })
    val model = result.model.ifBlank { current.model }
    val effort = result.effort.ifBlank { current.effort }
    val efforts = current.models.firstOrNull { it.id == model }?.efforts?.takeIf { it.isNotEmpty() }
        ?: current.efforts
    return current.copy(model = model, effort = effort, efforts = efforts,
        reason = result.reason, effortConfirmed = result.cli == "claude" && result.effort.isNotBlank(),
        effortSource = result.confirmationSource, effectiveEffortConfirmed = result.effectiveEffortConfirmed)
}

internal fun aiControlStatusMessage(result: AiControlResult, action: String): String {
    if (result.reason.isNotBlank()) return result.reason
    if (!aiControlConfirmed(result)) return "命令已提交，尚未确认生效；请查看终端回执"
    return when (action) {
        "effort" -> if (result.cli == "claude") "CLI 已确认推理强度选择，代理实际请求等级尚未验证"
            else "CLI 已接受推理强度设置"
        "model" -> "CLI 已接受模型设置"
        else -> "已请求压缩上下文"
    }
}
