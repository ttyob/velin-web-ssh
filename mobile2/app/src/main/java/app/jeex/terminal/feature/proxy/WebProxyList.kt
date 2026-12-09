package app.jeex.terminal.feature.proxy

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Language
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.OpenInBrowser
import androidx.compose.material.icons.rounded.OpenInNew
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SaveWebServiceRequest
import app.jeex.terminal.core.model.WebService
import app.jeex.terminal.ui.EmptyBlock

private val ProxyCardShape = RoundedCornerShape(14.dp)
private val ProxyIconShape = RoundedCornerShape(12.dp)
private val ProxyBadgeShape = RoundedCornerShape(6.dp)
private val ProxyActionShape = RoundedCornerShape(10.dp)
private val HttpsAccentLight = Color(0xFF0F8A5F)
private val HttpsAccentDark = Color(0xFF34D399)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WebProxyListContent(
    services: List<WebService>,
    hostsById: Map<String, Host>,
    refreshing: Boolean,
    busyServiceId: String?,
    isLight: Boolean,
    cardColor: Color,
    borderColor: Color,
    actionBtnColor: Color,
    onRefresh: () -> Unit,
    onOpen: (WebService, Boolean) -> Unit,
    onEdit: (WebService) -> Unit,
    onDelete: (WebService) -> Unit,
) {
    PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = onRefresh,
        modifier = Modifier.fillMaxSize(),
    ) {
        if (services.isEmpty()) {
            EmptyBlock("没有反向代理服务", "点击右上角 + 添加内网 Web 反向代理")
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 6.dp, bottom = 16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                items(services, key = { it.id }, contentType = { "web_service" }) { service ->
                    WebServiceCard(
                        service = service,
                        host = hostsById[service.hostId],
                        busy = busyServiceId == service.id,
                        isLight = isLight,
                        cardColor = cardColor,
                        borderColor = borderColor,
                        actionBtnColor = actionBtnColor,
                        onOpen = { onOpen(service, false) },
                        onOpenExternal = { onOpen(service, true) },
                        onEdit = { onEdit(service) },
                        onDelete = { onDelete(service) },
                    )
                }
            }
        }
    }
}

@Composable
private fun WebServiceCard(
    service: WebService,
    host: Host?,
    busy: Boolean,
    isLight: Boolean,
    cardColor: Color,
    borderColor: Color,
    actionBtnColor: Color,
    onOpen: () -> Unit,
    onOpenExternal: () -> Unit,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    val context = LocalContext.current
    var menu by remember(service.id) { mutableStateOf(false) }
    val isHttps = service.targetURL.startsWith("https://", ignoreCase = true)
    val accent = if (isHttps) {
        if (isLight) HttpsAccentLight else HttpsAccentDark
    } else {
        MaterialTheme.colorScheme.primary
    }
    val modeLabel = if (service.proxyMode == "host_port" && service.listenPort > 0) {
        "端口 ${service.listenPort}"
    } else {
        "路径代理"
    }
    val hostName = host?.name?.ifBlank { host.address } ?: "主机已删除"
    val shortTarget = remember(service.targetURL) {
        service.targetURL.removePrefix("https://").removePrefix("http://")
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(ProxyCardShape)
            .background(cardColor)
            .border(1.dp, borderColor, ProxyCardShape)
            .clickable(enabled = !busy, onClick = onOpen)
            .padding(start = 14.dp, end = 8.dp, top = 12.dp, bottom = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(40.dp)
                .background(accent.copy(alpha = 0.12f), ProxyIconShape),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = Icons.Rounded.Language,
                contentDescription = null,
                tint = accent,
                modifier = Modifier.size(20.dp),
            )
        }

        Column(
            modifier = Modifier.weight(1f).padding(start = 12.dp, end = 6.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = service.name.ifBlank { shortTarget },
                    style = MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp),
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Box(
                    modifier = Modifier
                        .background(accent.copy(alpha = 0.12f), ProxyBadgeShape)
                        .padding(horizontal = 6.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = modeLabel,
                        style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp, lineHeight = 12.sp),
                        fontWeight = FontWeight.SemiBold,
                        color = accent,
                    )
                }
                if (service.pageMode == "vite") {
                    Box(
                        modifier = Modifier
                            .background(MaterialTheme.colorScheme.surfaceContainerHigh, ProxyBadgeShape)
                            .padding(horizontal = 5.dp, vertical = 2.dp),
                    ) {
                        Text(
                            text = "Vite",
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp, lineHeight = 12.sp),
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }

            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = shortTarget,
                    style = MaterialTheme.typography.bodySmall.copy(
                        fontFamily = FontFamily.Monospace,
                        fontSize = 12.sp,
                    ),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Text(
                    text = "·",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.6f),
                )
                Text(
                    text = hostName,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.85f),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }

        Box(
            modifier = Modifier
                .size(34.dp)
                .clip(ProxyActionShape)
                .background(actionBtnColor)
                .clickable(enabled = !busy, onClick = onOpen),
            contentAlignment = Alignment.Center,
        ) {
            if (busy) {
                CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
            } else {
                Icon(
                    imageVector = Icons.AutoMirrored.Rounded.OpenInNew,
                    contentDescription = "打开服务",
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(17.dp),
                )
            }
        }

        Spacer(Modifier.width(2.dp))

        Box(Modifier.size(36.dp), contentAlignment = Alignment.Center) {
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(ProxyActionShape)
                    .clickable(enabled = !busy) { menu = true },
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Rounded.MoreVert,
                    contentDescription = "更多反代操作",
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(20.dp),
                )
            }
            if (menu && !busy) {
                DropdownMenu(expanded = true, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(
                        text = { Text("应用内打开") },
                        leadingIcon = { Icon(Icons.AutoMirrored.Rounded.OpenInNew, contentDescription = null) },
                        onClick = { menu = false; onOpen() },
                    )
                    if (service.proxyMode == "host_port") {
                        DropdownMenuItem(
                            text = { Text("外部浏览器打开") },
                            leadingIcon = { Icon(Icons.Rounded.OpenInBrowser, contentDescription = null) },
                            onClick = { menu = false; onOpenExternal() },
                        )
                    }
                    DropdownMenuItem(
                        text = { Text("编辑") },
                        leadingIcon = { Icon(Icons.Rounded.Edit, contentDescription = null) },
                        onClick = { menu = false; onEdit() },
                    )
                    DropdownMenuItem(
                        text = { Text("复制目标地址") },
                        leadingIcon = { Icon(Icons.Rounded.ContentCopy, contentDescription = null) },
                        onClick = {
                            menu = false
                            (context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager)
                                .setPrimaryClip(ClipData.newPlainText("targetURL", service.targetURL))
                            Toast.makeText(context, "已复制目标地址", Toast.LENGTH_SHORT).show()
                        },
                    )
                    DropdownMenuItem(
                        text = { Text("删除", color = MaterialTheme.colorScheme.error) },
                        leadingIcon = {
                            Icon(Icons.Rounded.Delete, contentDescription = null, tint = MaterialTheme.colorScheme.error)
                        },
                        onClick = { menu = false; onDelete() },
                    )
                }
            }
        }
    }
}

@Composable
fun WebServiceEditorDialog(
    initial: WebService?,
    hosts: List<Host>,
    busy: Boolean,
    onDismiss: () -> Unit,
    onSave: (SaveWebServiceRequest) -> Unit,
) {
    val eligibleHosts = remember(hosts) {
        hosts.filter { h ->
            (h.protocol.isBlank() || h.protocol.equals("ssh", ignoreCase = true)) &&
                (h.authMode == "managed_key" || h.credentialId.isNotBlank() || h.hasPassword)
        }
    }
    var selectedHost by remember(initial?.id, eligibleHosts) {
        mutableStateOf(
            eligibleHosts.firstOrNull { it.id == initial?.hostId } ?: eligibleHosts.firstOrNull(),
        )
    }
    var hostMenu by remember { mutableStateOf(false) }
    var name by remember(initial?.id) { mutableStateOf(initial?.name.orEmpty()) }
    var targetUrl by remember(initial?.id) {
        mutableStateOf(initial?.targetURL?.ifBlank { "http://127.0.0.1:" } ?: "http://127.0.0.1:")
    }
    var proxyMode by remember(initial?.id) { mutableStateOf(initial?.proxyMode?.ifBlank { "path" } ?: "path") }
    var listenPort by remember(initial?.id) {
        mutableStateOf(if ((initial?.listenPort ?: 0) > 0) initial!!.listenPort.toString() else "")
    }
    var pageMode by remember(initial?.id) { mutableStateOf(initial?.pageMode?.ifBlank { "html" } ?: "html") }
    var upstreamHost by remember(initial?.id) { mutableStateOf(initial?.upstreamHost.orEmpty()) }
    var skipTls by remember(initial?.id) { mutableStateOf(initial?.skipTLSVerify ?: false) }

    val parsedPort = listenPort.trim().toIntOrNull() ?: 0
    val valid = selectedHost != null &&
        name.trim().isNotEmpty() &&
        targetUrl.trim().isNotEmpty() &&
        (proxyMode != "host_port" || parsedPort in 1..65535)

    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        shape = RoundedCornerShape(18.dp),
        title = { Text(if (initial == null) "添加反向代理" else "编辑反向代理") },
        text = {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Box {
                    AssistChip(
                        onClick = { if (eligibleHosts.isNotEmpty()) hostMenu = true },
                        label = {
                            Text(
                                selectedHost?.let { "主机：${it.name.ifBlank { it.address }}" }
                                    ?: "无可用免交互 SSH 主机",
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        },
                    )
                    if (hostMenu) {
                        DropdownMenu(expanded = true, onDismissRequest = { hostMenu = false }) {
                            eligibleHosts.forEach { h ->
                                DropdownMenuItem(
                                    text = { Text(h.name.ifBlank { h.address }) },
                                    onClick = { selectedHost = h; hostMenu = false },
                                )
                            }
                        }
                    }
                }

                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text("服务名称") },
                    placeholder = { Text("例如 宝塔 / Grafana / 管理后台") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth(),
                )

                OutlinedTextField(
                    value = targetUrl,
                    onValueChange = { targetUrl = it },
                    label = { Text("内网目标地址") },
                    placeholder = { Text("http://127.0.0.1:8080") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                    modifier = Modifier.fillMaxWidth(),
                )

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(
                        selected = proxyMode == "path",
                        onClick = { proxyMode = "path" },
                        label = { Text("路径代理") },
                    )
                    FilterChip(
                        selected = proxyMode == "host_port",
                        onClick = { proxyMode = "host_port" },
                        label = { Text("主机端口") },
                    )
                }

                if (proxyMode == "host_port") {
                    OutlinedTextField(
                        value = listenPort,
                        onValueChange = { listenPort = it.filter(Char::isDigit) },
                        label = { Text("监听端口") },
                        placeholder = { Text("1024 - 65535") },
                        singleLine = true,
                        shape = RoundedCornerShape(12.dp),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(
                        selected = pageMode == "html",
                        onClick = { pageMode = "html" },
                        label = { Text("普通 HTML") },
                    )
                    FilterChip(
                        selected = pageMode == "vite",
                        onClick = { pageMode = "vite" },
                        label = { Text("Vite 开发页") },
                    )
                }

                OutlinedTextField(
                    value = upstreamHost,
                    onValueChange = { upstreamHost = it },
                    label = { Text("自定义 Host 头（可选）") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth(),
                )

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = "忽略 HTTPS 自签证书校验",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Switch(checked = skipTls, onCheckedChange = { skipTls = it })
                }
            }
        },
        confirmButton = {
            TextButton(
                enabled = valid && !busy,
                onClick = {
                    val host = selectedHost ?: return@TextButton
                    onSave(
                        SaveWebServiceRequest(
                            hostId = host.id,
                            name = name.trim(),
                            proxyMode = proxyMode,
                            pageMode = pageMode,
                            listenPort = if (proxyMode == "host_port") parsedPort else 0,
                            targetURL = targetUrl.trim(),
                            upstreamHost = upstreamHost.trim(),
                            skipTLSVerify = skipTls,
                        ),
                    )
                },
            ) { Text(if (busy) "保存中…" else "保存") }
        },
        dismissButton = {
            TextButton(enabled = !busy, onClick = onDismiss) { Text("取消") }
        },
    )
}

fun openExternalUrl(context: Context, url: String) {
    runCatching {
        context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)))
    }.onFailure {
        Toast.makeText(context, "无法打开外部浏览器", Toast.LENGTH_SHORT).show()
    }
}
