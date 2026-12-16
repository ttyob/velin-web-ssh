package app.jeex.terminal.feature.settings

import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.OpenInBrowser
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.ConnectionJoinCode
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.core.net.ServerProfile
import app.jeex.terminal.core.net.TailnetProfile
import app.jeex.terminal.feature.network.TailnetRuntime
import app.jeex.terminal.feature.network.TailnetUiState
import app.jeex.terminal.feature.network.routeLabel
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

@Composable
internal fun ServerManagementPage(
    api: JeexApi,
    auth: AuthStore,
    onServerSwitched: (needsLogin: Boolean) -> Unit,
    showAddDialog: Boolean,
    onDismissAddDialog: () -> Unit,
    onOpenAddDialog: () -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var servers by remember { mutableStateOf(auth.listServers()) }
    var activeId by remember { mutableStateOf(auth.activeServerId()) }
    var switchingId by remember { mutableStateOf<String?>(null) }
    var switchError by remember { mutableStateOf<String?>(null) }
    var editingProfile by remember { mutableStateOf<ServerProfile?>(null) }
    var deletingProfile by remember { mutableStateOf<ServerProfile?>(null) }
    val tailnetState by TailnetRuntime.state.collectAsStateWithLifecycle()

    fun reloadList() {
        servers = auth.listServers()
        activeId = auth.activeServerId()
    }

    fun switchTo(target: ServerProfile) {
        if (switchingId != null) return
        val previousId = activeId
        val previousProfile = auth.activeServer()
        val canRestorePrevious = previousId.isNotBlank() && previousId != target.id
        fun restorePreviousConnection() {
            if (canRestorePrevious) {
                auth.switchToServer(previousId)
                api.reloadAuthState()
                if (previousProfile?.tailnet?.enabled == true) TailnetRuntime.ensureStarted(context)
                else TailnetRuntime.stop(context)
            }
        }
        switchError = null
        switchingId = target.id
        scope.launch {
            val selected = auth.switchToServer(target.id) ?: run {
                switchingId = null
                switchError = "服务器配置已不存在"
                reloadList()
                return@launch
            }
            reloadList()
            api.reloadAuthState()
            if (selected.tailnet.enabled) {
                TailnetRuntime.ensureStarted(context)
                val ready = withTimeoutOrNull(30_000L) {
                    TailnetRuntime.state.first {
                        it.serverId == target.id && (
                            it.connected || it.error.isNotBlank() || it.authUrl.isNotBlank()
                        )
                    }
                }
                if (ready?.authUrl?.isNotBlank() == true) {
                    switchingId = null
                    Toast.makeText(context, "请在浏览器完成 Tailnet 登录授权", Toast.LENGTH_LONG).show()
                    onServerSwitched(true)
                    return@launch
                }
                if (ready?.connected != true) {
                    restorePreviousConnection()
                    reloadList()
                    switchingId = null
                    switchError = ready?.error?.takeIf { it.isNotBlank() } ?: "Tailnet 连接超时"
                    return@launch
                }
            } else {
                TailnetRuntime.stop(context)
            }
            if (!selected.loggedIn) {
                switchingId = null
                onServerSwitched(true)
                return@launch
            }
            try {
                val user = api.me()
                auth.lastUsername = user.username
                auth.loggedIn = true
                auth.commitCurrentSession()
                switchingId = null
                Toast.makeText(context, "已切换到 ${selected.displayName()}", Toast.LENGTH_SHORT).show()
                onServerSwitched(false)
            } catch (err: ApiException) {
                if (err.status == 401) {
                    auth.clearSession()
                    api.reloadAuthState()
                    switchingId = null
                    Toast.makeText(context, "该服务器登录已失效，请重新登录", Toast.LENGTH_SHORT).show()
                    onServerSwitched(true)
                } else {
                    restorePreviousConnection()
                    reloadList()
                    switchingId = null
                    switchError = "无法连接到 ${selected.displayName()}：${err.message}"
                }
            } catch (err: Exception) {
                restorePreviousConnection()
                reloadList()
                switchingId = null
                switchError = "无法连接到 ${selected.displayName()}：${err.message ?: "请检查网络"}"
            }
        }
    }

    if (servers.isEmpty()) {
        GroupedCard {
            Column(
                modifier = Modifier.fillMaxWidth().padding(20.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.Dns,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(32.dp),
                )
                Text(
                    text = "还没有保存的服务器",
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Medium,
                )
                Button(onClick = onOpenAddDialog) {
                    Icon(Icons.Rounded.Add, contentDescription = null, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                    Text("添加服务器")
                }
            }
        }
    } else {
        GroupedCard {
            servers.forEachIndexed { index, profile ->
                if (index > 0) InsetRowDivider(startPadding = 54.dp)
                val isActive = profile.id == activeId
                val isSwitching = profile.id == switchingId
                ServerProfileRow(
                    profile = profile,
                    active = isActive,
                    switching = isSwitching,
                    enabled = switchingId == null,
                    onClick = { switchTo(profile) },
                    onEdit = { editingProfile = profile },
                    onDelete = if (isActive) null else { { deletingProfile = profile } },
                )
            }
        }
    }

    val visibleTailnet = servers.firstOrNull {
        it.id == tailnetState.serverId && it.tailnet.enabled
    } ?: servers.firstOrNull { it.id == activeId && it.tailnet.enabled }
    if (visibleTailnet != null) {
        TailnetConnectionCard(
            profile = visibleTailnet,
            state = tailnetState,
            onOpenAuth = {
                val authUrl = tailnetState.authUrl
                if (authUrl.isNotBlank()) {
                    runCatching {
                        context.startActivity(
                            Intent(Intent.ACTION_VIEW, Uri.parse(authUrl))
                                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                        )
                    }.onFailure {
                        Toast.makeText(context, "无法打开 Tailnet 授权页面", Toast.LENGTH_SHORT).show()
                    }
                }
            },
        )
    }

    switchError?.let { message ->
        Surface(
            shape = RoundedCornerShape(12.dp),
            color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.6f),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.ErrorOutline,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.error,
                    modifier = Modifier.size(16.dp),
                )
                Text(
                    text = message,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onErrorContainer,
                )
            }
        }
    }

    OutlinedButton(
        onClick = onOpenAddDialog,
        enabled = switchingId == null,
        shape = RoundedCornerShape(12.dp),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Icon(Icons.Rounded.Add, contentDescription = null, modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(6.dp))
        Text("添加服务器")
    }

    Text(
        text = "每台服务器都会独立加密保存一套 Tailnet/Headscale 配置；添加多台服务器即可保存多个网络。同一时间只连接当前服务器对应的网络，切换服务器时会自动重建节点。已登录的服务器无需重新输入密码。",
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(horizontal = 4.dp),
    )

    if (showAddDialog) {
        ServerEditorDialog(
            api = api,
            initial = null,
            onDismiss = onDismissAddDialog,
            onSave = { name, normalizedUrl, username, tailnet, switchNow ->
                val created = auth.addServer(
                    name = name,
                    normalizedUrl = normalizedUrl,
                    username = username,
                    tailnet = tailnet,
                )
                onDismissAddDialog()
                reloadList()
                if (switchNow) {
                    switchTo(created)
                } else {
                    Toast.makeText(context, "已添加 ${created.displayName()}", Toast.LENGTH_SHORT).show()
                }
            },
        )
    }

    editingProfile?.let { current ->
        ServerEditorDialog(
            api = api,
            initial = current,
            onDismiss = { editingProfile = null },
            onSave = { name, normalizedUrl, username, tailnet, _ ->
                val urlChanged = !current.serverUrl.trim().trimEnd('/')
                    .equals(normalizedUrl.trim().trimEnd('/'), ignoreCase = true)
                val wasActive = current.id == activeId
                val updated = auth.updateServer(
                    id = current.id,
                    name = name,
                    normalizedUrl = normalizedUrl,
                    username = username,
                    tailnet = tailnet,
                ) ?: return@ServerEditorDialog
                editingProfile = null
                reloadList()
                if (wasActive) {
                    api.reloadAuthState()
                    if (updated.tailnet.enabled) {
                        TailnetRuntime.ensureStarted(context)
                    } else {
                        TailnetRuntime.stop(context)
                    }
                }
                if (wasActive && urlChanged) {
                    Toast.makeText(context, "服务器地址已变更，请重新登录", Toast.LENGTH_SHORT).show()
                    onServerSwitched(true)
                } else {
                    Toast.makeText(context, "已保存服务器配置", Toast.LENGTH_SHORT).show()
                }
            },
        )
    }

    deletingProfile?.let { target ->
        AlertDialog(
            onDismissRequest = { deletingProfile = null },
            title = { Text("删除服务器") },
            text = {
                Text("确定删除「${target.displayName()}」及其本地保存的登录状态吗？此操作不会影响远端服务器。")
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        auth.deleteServer(target.id)
                        deletingProfile = null
                        reloadList()
                        Toast.makeText(context, "已删除", Toast.LENGTH_SHORT).show()
                    },
                ) {
                    Text("删除", color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = {
                TextButton(onClick = { deletingProfile = null }) {
                    Text("取消")
                }
            },
        )
    }
}

@Composable
private fun TailnetConnectionCard(
    profile: ServerProfile,
    state: TailnetUiState,
    onOpenAuth: () -> Unit,
) {
    val belongsToProfile = state.serverId == profile.id
    val route = state.targetPeer?.routeLabel()
    val status = when {
        !belongsToProfile -> "正在为当前服务器准备网络"
        state.connected -> listOfNotNull(
            "已连接",
            route,
            state.targetPeer?.ips?.firstOrNull() ?: state.ips.firstOrNull(),
        ).joinToString(" · ")
        state.authUrl.isNotBlank() -> "等待浏览器登录授权"
        state.error.isNotBlank() -> state.error
        state.running -> "正在连接 Tailnet"
        else -> "准备连接 Tailnet"
    }
    val statusColor = when {
        state.connected && belongsToProfile -> Color(0xFF10B981)
        (state.error.isNotBlank() || state.authUrl.isNotBlank()) && belongsToProfile ->
            MaterialTheme.colorScheme.error
        else -> MaterialTheme.colorScheme.onSurfaceVariant
    }

    GroupedCard {
        Column(
            modifier = Modifier.fillMaxWidth().padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(9.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    modifier = Modifier
                        .size(9.dp)
                        .background(statusColor, CircleShape),
                )
                Column(
                    modifier = Modifier.weight(1f).padding(start = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = "当前网络 · ${profile.tailnet.hostname}",
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = profile.tailnet.networkLabel(),
                        style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Text(
                text = status,
                style = MaterialTheme.typography.bodySmall,
                color = statusColor,
            )
            if (belongsToProfile && state.authUrl.isNotBlank()) {
                TextButton(onClick = onOpenAuth) {
                    Icon(
                        imageVector = Icons.Rounded.OpenInBrowser,
                        contentDescription = null,
                        modifier = Modifier.size(17.dp),
                    )
                    Spacer(Modifier.width(7.dp))
                    Text("打开 Tailscale 登录授权")
                }
            }
        }
    }
}

@Composable
private fun ServerProfileRow(
    profile: ServerProfile,
    active: Boolean,
    switching: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
    onEdit: () -> Unit,
    onDelete: (() -> Unit)?,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(enabled = enabled && !active, onClick = onClick)
            .padding(start = 14.dp, end = 6.dp, top = 11.dp, bottom = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(32.dp)
                .background(
                    color = if (active) {
                        MaterialTheme.colorScheme.primary.copy(alpha = 0.16f)
                    } else {
                        MaterialTheme.colorScheme.surfaceContainerHigh
                    },
                    shape = CircleShape,
                ),
            contentAlignment = Alignment.Center,
        ) {
            when {
                switching -> CircularProgressIndicator(
                    modifier = Modifier.size(16.dp),
                    strokeWidth = 2.dp,
                )
                active -> Icon(
                    imageVector = Icons.Rounded.Check,
                    contentDescription = "当前服务器",
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(18.dp),
                )
                else -> Icon(
                    imageVector = Icons.Rounded.Dns,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(17.dp),
                )
            }
        }

        Column(
            modifier = Modifier.weight(1f).padding(start = 12.dp, end = 4.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = profile.displayName(),
                    style = MaterialTheme.typography.bodyLarge.copy(fontSize = 15.sp),
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                val badgeText = when {
                    active -> "当前"
                    profile.loggedIn -> "已登录"
                    else -> "未登录"
                }
                val badgeBg = when {
                    active -> MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
                    profile.loggedIn -> Color(0xFF10B981).copy(alpha = 0.14f)
                    else -> MaterialTheme.colorScheme.surfaceContainerHigh
                }
                val badgeFg = when {
                    active -> MaterialTheme.colorScheme.primary
                    profile.loggedIn -> Color(0xFF10B981)
                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                }
                Surface(
                    shape = RoundedCornerShape(6.dp),
                    color = badgeBg,
                ) {
                    Text(
                        text = badgeText,
                        style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp),
                        color = badgeFg,
                        modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                    )
                }
            }
            val subtitle = buildString {
                if (profile.username.isNotBlank()) {
                    append(profile.username)
                    append("@")
                }
                append(profile.displayAddress())
                if (profile.tailnet.enabled) {
                    append(" · Tailnet ")
                    append(profile.tailnet.hostname)
                }
            }
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }

        IconButton(
            onClick = onEdit,
            enabled = enabled,
            modifier = Modifier.size(36.dp),
        ) {
            Icon(
                imageVector = Icons.Rounded.Edit,
                contentDescription = "编辑服务器",
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(18.dp),
            )
        }

        if (onDelete != null) {
            IconButton(
                onClick = onDelete,
                enabled = enabled,
                modifier = Modifier.size(36.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.DeleteOutline,
                    contentDescription = "删除服务器",
                    tint = MaterialTheme.colorScheme.error.copy(alpha = 0.85f),
                    modifier = Modifier.size(18.dp),
                )
            }
        }
    }
}

@Composable
private fun ServerEditorDialog(
    api: JeexApi,
    initial: ServerProfile?,
    onDismiss: () -> Unit,
    onSave: (name: String, normalizedUrl: String, username: String, tailnet: TailnetProfile, switchNow: Boolean) -> Unit,
) {
    var name by remember(initial) { mutableStateOf(initial?.name.orEmpty()) }
    var server by remember(initial) { mutableStateOf(initial?.serverUrl.orEmpty()) }
    var username by remember(initial) { mutableStateOf(initial?.username.orEmpty()) }
    var tailnetEnabled by remember(initial) { mutableStateOf(initial?.tailnet?.enabled == true) }
    var tailnetHostname by remember(initial) { mutableStateOf(initial?.tailnet?.hostname ?: "jeex-android") }
    var tailnetControlURL by remember(initial) { mutableStateOf(initial?.tailnet?.controlURL.orEmpty()) }
    var tailnetAuthKey by remember(initial) { mutableStateOf(initial?.tailnet?.authKey.orEmpty()) }
    var error by remember { mutableStateOf<String?>(null) }
    val scanLauncher = rememberLauncherForActivityResult(ScanContract()) { result ->
        val contents = result.contents ?: return@rememberLauncherForActivityResult
        runCatching { ConnectionJoinCode.parse(contents, api::normalizeServer) }
            .onSuccess { joined ->
                val sameServer = server.trim().trimEnd('/').equals(joined.serverUrl, ignoreCase = true)
                name = joined.name
                server = joined.serverUrl
                tailnetEnabled = joined.tailnetEnabled
                tailnetHostname = joined.tailnetHostname
                tailnetControlURL = joined.controlURL
                if (!sameServer) tailnetAuthKey = ""
                error = null
            }
            .onFailure { failure ->
                error = failure.message ?: "无法识别服务器二维码"
            }
    }

    fun validateAndSubmit(switchNow: Boolean) {
        val normalized = api.normalizeServer(server)
        if (normalized.isBlank()) {
            error = "请输入有效的服务器地址，例如 192.168.0.111:8377"
            return
        }
        onSave(
            name.trim(),
            normalized,
            username.trim(),
            TailnetProfile(tailnetEnabled, tailnetHostname, tailnetControlURL, tailnetAuthKey),
            switchNow,
        )
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(if (initial == null) "添加服务器" else "编辑服务器") },
        text = {
            Column(
                modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                OutlinedButton(
                    onClick = {
                        scanLauncher.launch(
                            ScanOptions().apply {
                                setPrompt("扫描服务端设置页的 Jeex 二维码")
                                setDesiredBarcodeFormats(ScanOptions.QR_CODE)
                                setBeepEnabled(false)
                                setOrientationLocked(true)
                            },
                        )
                    },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Icon(Icons.Rounded.QrCodeScanner, contentDescription = null, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(7.dp))
                    Text("扫描服务器二维码")
                }
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it; error = null },
                    label = { Text("备注名称（可选）") },
                    placeholder = { Text("例如 家里 NAS / 公司跳板") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
                )
                OutlinedTextField(
                    value = server,
                    onValueChange = { server = it; error = null },
                    label = { Text("服务器地址") },
                    placeholder = { Text("例如 192.168.0.111:8377") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Uri,
                        imeAction = ImeAction.Next,
                    ),
                )
                OutlinedTextField(
                    value = username,
                    onValueChange = { username = it; error = null },
                    label = { Text("默认用户名（可选）") },
                    placeholder = { Text("admin") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                )
                HorizontalDivider()
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("通过 Tailnet 连接", style = MaterialTheme.typography.bodyMedium)
                        Text(
                            "该网络配置只跟随当前服务器",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Switch(checked = tailnetEnabled, onCheckedChange = { tailnetEnabled = it })
                }
                if (tailnetEnabled) {
                    OutlinedTextField(
                        value = tailnetHostname,
                        onValueChange = { tailnetHostname = it.take(63) },
                        label = { Text("Tailnet 节点名称") },
                        placeholder = { Text("jeex-android") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = tailnetControlURL,
                        onValueChange = { tailnetControlURL = it },
                        label = { Text("控制面地址（可选）") },
                        placeholder = { Text("官方 Tailscale 留空") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = tailnetAuthKey,
                        onValueChange = { tailnetAuthKey = it },
                        label = { Text("Auth Key（可留空交互登录）") },
                        visualTransformation = PasswordVisualTransformation(),
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
                error?.let { msg ->
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = msg,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
            }
        },
        confirmButton = {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                if (initial == null) {
                    TextButton(onClick = { validateAndSubmit(switchNow = false) }) {
                        Text("仅保存")
                    }
                    Button(onClick = { validateAndSubmit(switchNow = true) }) {
                        Text("保存并登录")
                    }
                } else {
                    Button(onClick = { validateAndSubmit(switchNow = false) }) {
                        Text("保存")
                    }
                }
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("取消")
            }
        },
    )
}
