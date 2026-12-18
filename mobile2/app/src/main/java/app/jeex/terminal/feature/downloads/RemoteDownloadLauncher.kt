package app.jeex.terminal.feature.downloads

import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import app.jeex.terminal.JeexApplication
import app.jeex.terminal.core.net.JeexApi
import kotlinx.coroutines.launch

class RemoteDownloadLauncher internal constructor(
    private val dispatch: (
        request: DownloadRequest,
        onStarted: () -> Unit,
        onSuccess: (StoredDownload) -> Unit,
        onError: (Throwable) -> Unit,
    ) -> Unit,
) {
    fun download(
        request: DownloadRequest,
        onStarted: () -> Unit = {},
        onSuccess: (StoredDownload) -> Unit = {},
        onError: (Throwable) -> Unit = {},
    ) = dispatch(request, onStarted, onSuccess, onError)
}

private data class PendingDownload(
    val request: DownloadRequest,
    val onStarted: () -> Unit,
    val onSuccess: (StoredDownload) -> Unit,
    val onError: (Throwable) -> Unit,
)

@Composable
fun rememberRemoteDownloadLauncher(api: JeexApi): RemoteDownloadLauncher {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val repository = remember(context, api) {
        (context.applicationContext as JeexApplication).container.downloads
    }
    var pending by remember { mutableStateOf<PendingDownload?>(null) }

    fun perform(download: PendingDownload) {
        download.onStarted()
        scope.launch {
            runCatching { repository.downloadRemote(download.request) }
                .onSuccess(download.onSuccess)
                .onFailure(download.onError)
        }
    }

    val permissionLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        val download = pending
        pending = null
        if (granted && download != null) {
            perform(download)
        } else {
            download?.onError?.invoke(DownloadPermissionRequiredException())
        }
    }

    val launch: (
        DownloadRequest,
        () -> Unit,
        (StoredDownload) -> Unit,
        (Throwable) -> Unit,
    ) -> Unit = { request, onStarted, onSuccess, onError ->
        val download = PendingDownload(request, onStarted, onSuccess, onError)
        if (needsLegacyStoragePermission(context)) {
            pending = download
            permissionLauncher.launch(Manifest.permission.WRITE_EXTERNAL_STORAGE)
        } else {
            perform(download)
        }
    }
    return remember(launch) { RemoteDownloadLauncher(launch) }
}
