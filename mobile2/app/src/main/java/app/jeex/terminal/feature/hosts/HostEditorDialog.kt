package app.jeex.terminal.feature.hosts

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.Credential
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SaveHostRequest

@Composable
internal fun HostEditorDialog(
    initial: Host?,
    existingGroups: List<String>,
    credentials: List<Credential>,
    busy: Boolean,
    onDismiss: () -> Unit,
    onSave: (SaveHostRequest) -> Unit,
) {
    val fieldShape = RoundedCornerShape(12.dp)
    var protocol by remember(initial?.id) {
        mutableStateOf(initial?.protocol?.ifBlank { "ssh" }?.lowercase() ?: "ssh")
    }
    var name by remember(initial?.id) { mutableStateOf(initial?.name.orEmpty()) }
    var address by remember(initial?.id) { mutableStateOf(initial?.address.orEmpty()) }
    var port by remember(initial?.id) {
        mutableStateOf(if ((initial?.port ?: 0) > 0) initial!!.port.toString() else "22")
    }
    var username by remember(initial?.id) { mutableStateOf(initial?.username?.ifBlank { if (initial == null) "root" else "" } ?: "root") }
    var groupName by remember(initial?.id) { mutableStateOf(initial?.groupName.orEmpty()) }
    var authMode by remember(initial?.id) {
        val raw = initial?.authMode?.ifBlank { "" }.orEmpty()
        val resolved = when {
            raw.isNotEmpty() -> raw
            initial?.credentialId?.isNotBlank() == true -> "credential"
            initial?.hasPassword == true -> "password"
            initial == null -> "password"
            else -> "prompt"
        }
        mutableStateOf(resolved)
    }
    var password by remember(initial?.id) { mutableStateOf("") }
    var showPassword by remember { mutableStateOf(false) }
    var credentialId by remember(initial?.id) { mutableStateOf(initial?.credentialId.orEmpty()) }
    var credentialMenu by remember { mutableStateOf(false) }
    var sessionMode by remember(initial?.id) {
        mutableStateOf(initial?.sessionMode?.ifBlank { "tmux" } ?: "tmux")
    }
    var initialDirectory by remember(initial?.id) { mutableStateOf(initial?.initialDirectory.orEmpty()) }
    var notes by remember(initial?.id) { mutableStateOf(initial?.notes.orEmpty()) }

    val availableCredentials = remember(credentials, protocol) {
        if (protocol == "ssh") credentials else credentials.filter { it.kind == "password" }
    }
    val selectedCredential = availableCredentials.firstOrNull { it.id == credentialId }

    fun switchProtocol(next: String) {
        val prevDefault = when (protocol) {
            "rdp" -> "3389"
            "vnc" -> "5900"
            else -> "22"
        }
        val nextDefault = when (next) {
            "rdp" -> "3389"
            "vnc" -> "5900"
            else -> "22"
        }
        if (port.isBlank() || port == prevDefault) port = nextDefault
        if (next != "ssh" && authMode == "managed_key") authMode = "password"
        protocol = next
    }

    val parsedPort = port.trim().toIntOrNull() ?: 0
    val passwordOk = authMode != "password" || password.isNotEmpty() || initial?.hasPassword == true
    val credentialOk = authMode != "credential" || selectedCredential != null
    val valid = name.trim().isNotEmpty() &&
        address.trim().isNotEmpty() &&
        parsedPort in 1..65535 &&
        (protocol == "vnc" || username.trim().isNotEmpty()) &&
        passwordOk &&
        credentialOk

    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        shape = RoundedCornerShape(18.dp),
        title = { Text(if (initial == null) "添加主机" else "编辑主机") },
        text = {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf("ssh" to "SSH", "rdp" to "RDP", "vnc" to "VNC").forEach { (id, label) ->
                        FilterChip(
                            selected = protocol == id,
                            onClick = { switchProtocol(id) },
                            label = { Text(label) },
                        )
                    }
                }

                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text("主机名称") },
                    placeholder = { Text("例如 生产服务器 / 家庭 NAS") },
                    singleLine = true,
                    shape = fieldShape,
                    modifier = Modifier.fillMaxWidth(),
                )

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = address,
                        onValueChange = { address = it },
                        label = { Text("地址 / IP") },
                        placeholder = { Text("192.168.1.10") },
                        singleLine = true,
                        shape = fieldShape,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                        modifier = Modifier.weight(1f),
                    )
                    OutlinedTextField(
                        value = port,
                        onValueChange = { port = it.filter(Char::isDigit).take(5) },
                        label = { Text("端口") },
                        singleLine = true,
                        shape = fieldShape,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        modifier = Modifier.fillMaxWidth(0.32f),
                    )
                }

                OutlinedTextField(
                    value = username,
                    onValueChange = { username = it },
                    label = { Text(if (protocol == "vnc") "用户名（可选）" else "用户名") },
                    singleLine = true,
                    shape = fieldShape,
                    modifier = Modifier.fillMaxWidth(),
                )

                // Auth mode selector
                Row(
                    modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    FilterChip(
                        selected = authMode == "password",
                        onClick = { authMode = "password" },
                        label = { Text("密码") },
                    )
                    FilterChip(
                        selected = authMode == "credential",
                        onClick = { authMode = "credential" },
                        label = { Text("凭据") },
                    )
                    if (protocol == "ssh") {
                        FilterChip(
                            selected = authMode == "managed_key",
                            onClick = { authMode = "managed_key" },
                            label = { Text("专用密钥") },
                        )
                    }
                    FilterChip(
                        selected = authMode == "prompt",
                        onClick = { authMode = "prompt" },
                        label = { Text("临时输入") },
                    )
                }

                when (authMode) {
                    "password" -> {
                        OutlinedTextField(
                            value = password,
                            onValueChange = { password = it },
                            label = {
                                Text(if (initial?.hasPassword == true) "密码（留空保持原密码）" else "连接密码")
                            },
                            singleLine = true,
                            shape = fieldShape,
                            visualTransformation = if (showPassword) {
                                VisualTransformation.None
                            } else {
                                PasswordVisualTransformation()
                            },
                            trailingIcon = {
                                IconButton(onClick = { showPassword = !showPassword }) {
                                    Icon(
                                        imageVector = if (showPassword) Icons.Rounded.VisibilityOff else Icons.Rounded.Visibility,
                                        contentDescription = null,
                                        modifier = Modifier.size(19.dp),
                                    )
                                }
                            },
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }

                    "credential" -> {
                        Box {
                            AssistChip(
                                onClick = { if (availableCredentials.isNotEmpty()) credentialMenu = true },
                                label = {
                                    Text(
                                        selectedCredential?.let { "凭据：${it.name}" }
                                            ?: if (availableCredentials.isEmpty()) "暂无可用凭据" else "点击选择凭据",
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                },
                            )
                            if (credentialMenu) {
                                DropdownMenu(expanded = true, onDismissRequest = { credentialMenu = false }) {
                                    availableCredentials.forEach { cred ->
                                        DropdownMenuItem(
                                            text = { Text("${cred.name} (${cred.kind})") },
                                            onClick = {
                                                credentialId = cred.id
                                                credentialMenu = false
                                            },
                                        )
                                    }
                                }
                            }
                        }
                    }

                    "managed_key" -> {
                        Text(
                            text = "使用服务端托管的专用 SSH 密钥认证",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }

                OutlinedTextField(
                    value = groupName,
                    onValueChange = { groupName = it },
                    label = { Text("分组（可选）") },
                    singleLine = true,
                    shape = fieldShape,
                    modifier = Modifier.fillMaxWidth(),
                )

                if (existingGroups.isNotEmpty()) {
                    Row(
                        modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        existingGroups.forEach { g ->
                            AssistChip(
                                onClick = { groupName = g },
                                label = { Text(g) },
                            )
                        }
                    }
                }

                if (protocol == "ssh") {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilterChip(
                            selected = sessionMode == "tmux",
                            onClick = { sessionMode = "tmux" },
                            label = { Text("tmux 可恢复") },
                        )
                        FilterChip(
                            selected = sessionMode == "normal",
                            onClick = { sessionMode = "normal" },
                            label = { Text("普通会话") },
                        )
                    }

                    OutlinedTextField(
                        value = initialDirectory,
                        onValueChange = { initialDirectory = it },
                        label = { Text("初始目录（可选）") },
                        placeholder = { Text("例如 /www/wwwroot") },
                        singleLine = true,
                        shape = fieldShape,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                OutlinedTextField(
                    value = notes,
                    onValueChange = { notes = it },
                    label = { Text("备注（可选）") },
                    maxLines = 2,
                    shape = fieldShape,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        },
        confirmButton = {
            TextButton(
                enabled = valid && !busy,
                onClick = {
                    onSave(
                        SaveHostRequest(
                            name = name.trim(),
                            address = address.trim(),
                            port = parsedPort,
                            protocol = protocol,
                            username = username.trim(),
                            groupName = groupName.trim(),
                            notes = notes.trim(),
                            authMode = authMode,
                            credentialId = if (authMode == "credential") credentialId else "",
                            password = if (authMode == "password") password else "",
                            sessionMode = sessionMode,
                            initialDirectory = if (protocol == "ssh") initialDirectory.trim() else "",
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
