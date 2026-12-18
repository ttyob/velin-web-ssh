package app.jeex.terminal.feature.downloads

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import android.widget.Toast

sealed interface OpenDownloadResult {
    data object Started : OpenDownloadResult
    data object InstallPermissionRequired : OpenDownloadResult
    data object Missing : OpenDownloadResult
    data object NoApplication : OpenDownloadResult
    data class Failed(val message: String) : OpenDownloadResult
}

fun openDownloadedFile(context: Context, record: StoredDownload): OpenDownloadResult {
    if (record.mimeType == "application/vnd.android.package-archive" &&
        !context.packageManager.canRequestPackageInstalls()
    ) {
        val settings = Intent(
            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
            Uri.parse("package:${context.packageName}"),
        ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { context.startActivity(settings) }
        return OpenDownloadResult.InstallPermissionRequired
    }

    val uri = runCatching { Uri.parse(record.contentUri) }.getOrNull()
        ?: return OpenDownloadResult.Missing
    if (record.localPath.isNotBlank() && !java.io.File(record.localPath).isFile) {
        return OpenDownloadResult.Missing
    }
    if (record.localPath.isBlank()) {
        val exists = runCatching {
            context.contentResolver.openAssetFileDescriptor(uri, "r")?.use { true } ?: false
        }.getOrDefault(false)
        if (!exists) return OpenDownloadResult.Missing
    }

    val intent = Intent(Intent.ACTION_VIEW).apply {
        setDataAndType(uri, record.mimeType.ifBlank { "application/octet-stream" })
        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    return runCatching {
        context.startActivity(Intent.createChooser(intent, "打开 ${record.displayName}").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        OpenDownloadResult.Started
    }.getOrElse { failure ->
        if (failure is android.content.ActivityNotFoundException) OpenDownloadResult.NoApplication
        else OpenDownloadResult.Failed(failure.message ?: "无法打开文件")
    }
}

fun showOpenDownloadMessage(context: Context, result: OpenDownloadResult) {
    val message = when (result) {
        OpenDownloadResult.Started -> return
        OpenDownloadResult.InstallPermissionRequired -> "请先允许安装未知应用，再重新打开安装包"
        OpenDownloadResult.Missing -> "本地文件已被移动或删除"
        OpenDownloadResult.NoApplication -> "没有找到可以打开此文件的应用"
        is OpenDownloadResult.Failed -> result.message
    }
    Toast.makeText(context, message, Toast.LENGTH_LONG).show()
}
