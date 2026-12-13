package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiControlResult
import app.jeex.terminal.core.model.AiControls

internal data class AiControlIdentity(
    val sessionId: String = "",
    val cli: String = "",
    val directory: String = "",
    val record: String = "",
)

internal fun AiControls.identity(): AiControlIdentity = AiControlIdentity(
    sessionId = sessionId,
    cli = cli,
    directory = directory,
    record = record,
)

internal fun AiControlResult.identity(): AiControlIdentity = AiControlIdentity(
    sessionId = sessionId,
    cli = cli,
    directory = directory,
    record = record,
)

private fun normalizedControlPath(value: String): String {
    val trimmed = value.trim()
    return if (trimmed == "/") "/" else trimmed.trimEnd('/')
}

private fun recordName(value: String): String = value.trim().substringAfterLast('/')

/** Empty server fields are unknown, not evidence that the conversation is unchanged. */
internal fun aiControlSourceChanged(
    previousCLI: String,
    previousDirectory: String,
    previousRecord: String,
    nextCLI: String,
    nextDirectory: String,
    nextRecord: String,
): Boolean {
    val cliChanged = nextCLI.isNotBlank() && previousCLI.isNotBlank() &&
        !nextCLI.equals(previousCLI, ignoreCase = true)
    val previousPath = normalizedControlPath(previousDirectory)
    val nextPath = normalizedControlPath(nextDirectory)
    val directoryChanged = nextPath.isNotEmpty() && previousPath.isNotEmpty() && nextPath != previousPath
    val previousFile = recordName(previousRecord)
    val nextFile = recordName(nextRecord)
    val recordChanged = nextFile.isNotEmpty() && previousFile.isNotEmpty() && nextFile != previousFile
    return cliChanged || directoryChanged || recordChanged
}

/**
 * New servers include exact ownership on model responses. Empty fields keep
 * compatibility with older servers, while any supplied field must match the
 * conversation that made the request. This prevents a delayed response from
 * one terminal or directory being painted into another conversation.
 */
internal fun aiControlIdentityMismatch(
    actual: AiControlIdentity,
    expected: AiControlIdentity,
): String? {
    val actualSession = actual.sessionId.trim()
    if (actualSession.isNotEmpty() && expected.sessionId.isNotBlank() &&
        actualSession != expected.sessionId
    ) {
        return "模型信息属于其他终端会话，已忽略旧结果"
    }
    val actualCLI = actual.cli.trim()
    if (actualCLI.isNotEmpty() && expected.cli.isNotBlank() &&
        !actualCLI.equals(expected.cli.trim(), ignoreCase = true)
    ) {
        return "模型信息对应的 AI CLI 已变化，正在重新读取"
    }
    val actualDirectory = normalizedControlPath(actual.directory)
    val expectedDirectory = normalizedControlPath(expected.directory)
    if (actualDirectory.isNotEmpty() && expectedDirectory.isNotEmpty() &&
        actualDirectory != expectedDirectory
    ) {
        return "模型信息对应的目录已变化，正在重新读取"
    }
    val actualRecord = recordName(actual.record)
    val expectedRecord = recordName(expected.record)
    if (actualRecord.isNotEmpty() && expectedRecord.isNotEmpty() && actualRecord != expectedRecord) {
        return "模型信息对应的对话记录已变化，正在重新读取"
    }
    return null
}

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
