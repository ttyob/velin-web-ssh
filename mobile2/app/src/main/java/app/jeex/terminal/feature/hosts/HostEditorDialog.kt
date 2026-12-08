package app.jeex.terminal.feature.hosts

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Key
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.UnfoldMore
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.jeex.terminal.core.model.Credential
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SaveHostRequest

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun HostEditorDialog(
    initial: Host?,
    existingGroups: List<String>,
    credentials: List<Credential>,
    busy: Boolean,
    onDismiss: () -> Unit,
    onSave: (SaveHostRequest) -> Unit,
) {
    val isDark = MaterialTheme.colorScheme.background.luminance() < 0.5f
    val sheetBg = if (isDark) {
        MaterialTheme.colorScheme.surface
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }
    val cardBg = if (isDark) {
        MaterialTheme.colorScheme.surfaceContainerLow
    } else {
        MaterialTheme.colorScheme.surfaceContainerLowest
    }
    val dividerColor = MaterialTheme.colorScheme.outlineVariant.copy(alpha = if (isDark) 0.32f else 0.45f)

    var protocol by remember(initial?.id) {
        mutableStateOf(initial?.protocol?.ifBlank { "ssh" }?.lowercase() ?: "ssh")
    }
    var name by remember(initial?.id) { mutableStateOf(initial?.name.orEmpty()) }
    var address by remember(initial?.id) { mutableStateOf(initial?.address.orEmpty()) }
    var port by remember(initial?.id) {
        mutableStateOf(if ((initial?.port ?: 0) > 0) initial!!.port.toString() else "22")
    }
    var username by remember(initial?.id) {
        val defaultUser = if (initial == null) "root" else initial.username
        mutableStateOf(defaultUser)
    }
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
    var advancedExpanded by remember(initial?.id) { mutableStateOf(false) }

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

    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    fun submit() {
        if (!valid || busy) return
        onSave(
            SaveHostRequest(
                name = name.trim(),
                protocol = protocol,
                address = address.trim(),
                port = parsedPort,
                username = username.trim(),
                authMode = authMode,
                password = if (authMode == "password") password else "",
                credentialId = if (authMode == "credential") credentialId else "",
                groupName = groupName.trim(),
                sessionMode = if (protocol == "ssh") sessionMode else "normal",
                initialDirectory = if (protocol == "ssh") initialDirectory.trim() else "",
                notes = notes.trim(),
            ),
        )
    }

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        containerColor = sheetBg,
        dragHandle = {
            Box(
                modifier = Modifier
                    .padding(top = 10.dp, bottom = 4.dp)
                    .size(width = 36.dp, height = 4.dp)
                    .clip(RoundedCornerShape(50))
                    .background(MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.65f)),
            )
        },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .imePadding()
                .navigationBarsPadding(),
        ) {
            // Sticky top action bar: Cancel | Title | Save
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TextButton(
                    onClick = onDismiss,
                    enabled = !busy,
                ) {
                    Text(
                        text = "取消",
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Text(
                    text = if (initial == null) "新建主机" else "编辑主机",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.weight(1f),
                )
                Surface(
                    onClick = { submit() },
                    enabled = valid && !busy,
                    shape = RoundedCornerShape(50),
                    color = if (valid && !busy) {
                        MaterialTheme.colorScheme.primary
                    } else {
                        MaterialTheme.colorScheme.onSurface.copy(alpha = 0.08f)
                    },
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 7.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (busy) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(15.dp),
                                strokeWidth = 2.dp,
                                color = MaterialTheme.colorScheme.onPrimary,
                            )
                        } else {
                            Text(
                                text = "保存",
                                style = MaterialTheme.typography.labelLarge,
                                fontWeight = FontWeight.Medium,
                                color = if (valid) {
                                    MaterialTheme.colorScheme.onPrimary
                                } else {
                                    MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.45f)
                                },
                            )
                        }
                    }
                }
            }

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                // Protocol segmented control
                SegmentedPillRow(
                    options = listOf("ssh" to "SSH", "rdp" to "RDP", "vnc" to "VNC"),
                    selected = protocol,
                    isDark = isDark,
                    onSelect = { switchProtocol(it) },
                )

                // Group 1: Connection details
                EditorInsetCard(cardBg = cardBg, dividerColor = dividerColor) {
                    EditorFieldRow(
                        label = "名称",
                        value = name,
                        onValueChange = { name = it },
                        placeholder = "例如 生产服务器 / 家庭 NAS",
                    )
                    HorizontalDivider(
                        modifier = Modifier.padding(start = 16.dp),
                        thickness = 0.5.dp,
                        color = dividerColor,
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(Modifier.weight(1f)) {
                            EditorFieldRow(
                                label = "地址",
                                value = address,
                                onValueChange = { address = it },
                                placeholder = "IP 或域名",
                                monospace = true,
                                keyboardType = KeyboardType.Uri,
                            )
                        }
                        Box(
                            modifier = Modifier
                                .height(26.dp)
                                .width(0.5.dp)
                                .background(dividerColor),
                        )
                        Row(
                            modifier = Modifier
                                .width(102.dp)
                                .padding(horizontal = 10.dp, vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = "端口",
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            Spacer(Modifier.width(6.dp))
                            BasicTextField(
                                value = port,
                                onValueChange = { port = it.filter(Char::isDigit).take(5) },
                                singleLine = true,
                                textStyle = MaterialTheme.typography.bodyMedium.copy(
                                    fontFamily = FontFamily.Monospace,
                                    color = MaterialTheme.colorScheme.onSurface,
                                ),
                                cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                    HorizontalDivider(
                        modifier = Modifier.padding(start = 16.dp),
                        thickness = 0.5.dp,
                        color = dividerColor,
                    )
                    EditorFieldRow(
                        label = "用户名",
                        value = username,
                        onValueChange = { username = it },
                        placeholder = if (protocol == "vnc") "可选" else "root",
                        monospace = true,
                    )
                }

                // Group 2: Authentication
                EditorInsetCard(cardBg = cardBg, dividerColor = dividerColor) {
                    val authOptions = buildList {
                        add("password" to "密码")
                        add("credential" to "凭据")
                        if (protocol == "ssh") add("managed_key" to "密钥")
                        add("prompt" to "临时")
                    }
                    Box(Modifier.padding(horizontal = 12.dp, vertical = 10.dp)) {
                        SegmentedPillRow(
                            options = authOptions,
                            selected = authMode,
                            isDark = isDark,
                            compact = true,
                            onSelect = { authMode = it },
                        )
                    }
                    HorizontalDivider(thickness = 0.5.dp, color = dividerColor)
                    when (authMode) {
                        "password" -> {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(start = 16.dp, end = 6.dp, top = 4.dp, bottom = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = "密码",
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.width(62.dp),
                                )
                                BasicTextField(
                                    value = password,
                                    onValueChange = { password = it },
                                    singleLine = true,
                                    visualTransformation = if (showPassword) {
                                        VisualTransformation.None
                                    } else {
                                        PasswordVisualTransformation()
                                    },
                                    textStyle = MaterialTheme.typography.bodyMedium.copy(
                                        color = MaterialTheme.colorScheme.onSurface,
                                    ),
                                    cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                                    decorationBox = { inner ->
                                        Box(contentAlignment = Alignment.CenterStart) {
                                            if (password.isEmpty()) {
                                                Text(
                                                    text = if (initial?.hasPassword == true) "留空保持原密码" else "输入连接密码",
                                                    style = MaterialTheme.typography.bodyMedium,
                                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.55f),
                                                )
                                            }
                                            inner()
                                        }
                                    },
                                    modifier = Modifier.weight(1f),
                                )
                                IconButton(
                                    onClick = { showPassword = !showPassword },
                                    modifier = Modifier.size(36.dp),
                                ) {
                                    Icon(
                                        imageVector = if (showPassword) Icons.Rounded.VisibilityOff else Icons.Rounded.Visibility,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                        modifier = Modifier.size(18.dp),
                                    )
                                }
                            }
                        }

                        "credential" -> {
                            Box {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clickable(enabled = availableCredentials.isNotEmpty()) {
                                            credentialMenu = true
                                        }
                                        .padding(horizontal = 16.dp, vertical = 13.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text(
                                        text = "凭据",
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        modifier = Modifier.width(62.dp),
                                    )
                                    Text(
                                        text = selectedCredential?.let { "${it.name} (${it.kind})" }
                                            ?: if (availableCredentials.isEmpty()) "暂无可用凭据" else "点击选择凭据",
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = if (selectedCredential != null) {
                                            MaterialTheme.colorScheme.onSurface
                                        } else {
                                            MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.65f)
                                        },
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f),
                                    )
                                    Icon(
                                        imageVector = Icons.Rounded.UnfoldMore,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                        modifier = Modifier.size(18.dp),
                                    )
                                }
                                if (credentialMenu) {
                                    DropdownMenu(
                                        expanded = true,
                                        onDismissRequest = { credentialMenu = false },
                                    ) {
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
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 13.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.Key,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.primary,
                                    modifier = Modifier.size(16.dp),
                                )
                                Text(
                                    text = "使用服务端托管的专用 SSH 密钥认证",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }

                        else -> {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 13.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = "每次连接时手动输入密码，不在服务端保存",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }

                // Group 3: Collapsible Advanced & Organization options
                val summaryParts = buildList {
                    if (groupName.isNotBlank()) add(groupName.trim())
                    if (protocol == "ssh") add(if (sessionMode == "tmux") "tmux" else "普通")
                    if (protocol == "ssh" && initialDirectory.isNotBlank()) add("目录")
                    if (notes.isNotBlank()) add("备注")
                }
                val summaryText = if (summaryParts.isEmpty()) {
                    "分组 · 备注"
                } else {
                    summaryParts.joinToString(" · ")
                }

                EditorInsetCard(cardBg = cardBg, dividerColor = dividerColor) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable { advancedExpanded = !advancedExpanded }
                            .padding(horizontal = 16.dp, vertical = 13.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Tune,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.size(17.dp),
                        )
                        Spacer(Modifier.width(8.dp))
                        Text(
                            text = "更多选项",
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = FontWeight.Medium,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                        Spacer(Modifier.width(8.dp))
                        Text(
                            text = summaryText,
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            textAlign = TextAlign.End,
                            modifier = Modifier.weight(1f),
                        )
                        Spacer(Modifier.width(4.dp))
                        Icon(
                            imageVector = if (advancedExpanded) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                            contentDescription = if (advancedExpanded) "收起" else "展开",
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.size(18.dp),
                        )
                    }

                    AnimatedVisibility(
                        visible = advancedExpanded,
                        enter = expandVertically() + fadeIn(),
                        exit = shrinkVertically() + fadeOut(),
                    ) {
                        Column(Modifier.fillMaxWidth()) {
                            HorizontalDivider(thickness = 0.5.dp, color = dividerColor)
                            EditorFieldRow(
                                label = "分组",
                                value = groupName,
                                onValueChange = { groupName = it },
                                placeholder = "默认不分组",
                            )
                            if (existingGroups.isNotEmpty()) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .horizontalScroll(rememberScrollState())
                                        .padding(start = 78.dp, end = 14.dp, bottom = 10.dp),
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    existingGroups.forEach { g ->
                                        val selected = groupName.trim() == g
                                        Surface(
                                            onClick = { groupName = if (selected) "" else g },
                                            shape = RoundedCornerShape(50),
                                            color = if (selected) {
                                                MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
                                            } else {
                                                MaterialTheme.colorScheme.onSurface.copy(alpha = 0.06f)
                                            },
                                            border = if (selected) {
                                                BorderStroke(0.8.dp, MaterialTheme.colorScheme.primary.copy(alpha = 0.45f))
                                            } else null,
                                        ) {
                                            Text(
                                                text = g,
                                                style = MaterialTheme.typography.labelSmall,
                                                color = if (selected) {
                                                    MaterialTheme.colorScheme.primary
                                                } else {
                                                    MaterialTheme.colorScheme.onSurfaceVariant
                                                },
                                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                                            )
                                        }
                                    }
                                }
                            }

                            if (protocol == "ssh") {
                                HorizontalDivider(
                                    modifier = Modifier.padding(start = 16.dp),
                                    thickness = 0.5.dp,
                                    color = dividerColor,
                                )
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 16.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text(
                                        text = "会话",
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        modifier = Modifier.width(62.dp),
                                    )
                                    Box(Modifier.weight(1f)) {
                                        SegmentedPillRow(
                                            options = listOf("tmux" to "tmux 可恢复", "normal" to "普通会话"),
                                            selected = sessionMode,
                                            isDark = isDark,
                                            compact = true,
                                            onSelect = { sessionMode = it },
                                        )
                                    }
                                }

                                HorizontalDivider(
                                    modifier = Modifier.padding(start = 16.dp),
                                    thickness = 0.5.dp,
                                    color = dividerColor,
                                )
                                EditorFieldRow(
                                    label = "目录",
                                    value = initialDirectory,
                                    onValueChange = { initialDirectory = it },
                                    placeholder = "例如 /www/wwwroot",
                                    monospace = true,
                                )
                            }

                            HorizontalDivider(
                                modifier = Modifier.padding(start = 16.dp),
                                thickness = 0.5.dp,
                                color = dividerColor,
                            )
                            EditorFieldRow(
                                label = "备注",
                                value = notes,
                                onValueChange = { notes = it },
                                placeholder = "可选备注信息",
                                singleLine = false,
                                maxLines = 3,
                            )
                        }
                    }
                }

                Spacer(Modifier.height(6.dp))
            }
        }
    }
}

@Composable
private fun EditorInsetCard(
    cardBg: Color,
    dividerColor: Color,
    content: @Composable () -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(16.dp),
        color = cardBg,
        border = BorderStroke(0.5.dp, dividerColor),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.fillMaxWidth()) {
            content()
        }
    }
}

@Composable
private fun EditorFieldRow(
    label: String,
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    monospace: Boolean = false,
    singleLine: Boolean = true,
    maxLines: Int = 1,
    keyboardType: KeyboardType = KeyboardType.Text,
) {
    val textStyle = MaterialTheme.typography.bodyMedium.copy(
        fontFamily = if (monospace) FontFamily.Monospace else FontFamily.Default,
        color = MaterialTheme.colorScheme.onSurface,
        lineHeight = 20.sp,
    )
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 46.dp)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = if (singleLine) Alignment.CenterVertically else Alignment.Top,
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.width(62.dp),
        )
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = singleLine,
            maxLines = maxLines,
            textStyle = textStyle,
            cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
            keyboardOptions = KeyboardOptions(keyboardType = keyboardType),
            decorationBox = { inner ->
                Box(
                    modifier = Modifier.fillMaxWidth(),
                    contentAlignment = if (singleLine) Alignment.CenterStart else Alignment.TopStart,
                ) {
                    if (value.isEmpty()) {
                        Text(
                            text = placeholder,
                            style = textStyle,
                            color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.52f),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    inner()
                }
            },
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun SegmentedPillRow(
    options: List<Pair<String, String>>,
    selected: String,
    isDark: Boolean,
    compact: Boolean = false,
    onSelect: (String) -> Unit,
) {
    val trackBg = MaterialTheme.colorScheme.onSurface.copy(alpha = if (isDark) 0.10f else 0.06f)
    val activeBg = if (isDark) {
        MaterialTheme.colorScheme.surfaceContainerHighest
    } else {
        Color.White
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(if (compact) 11.dp else 13.dp))
            .background(trackBg)
            .padding(3.dp),
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        options.forEach { (id, label) ->
            val isSelected = selected == id
            Surface(
                onClick = { onSelect(id) },
                shape = RoundedCornerShape(if (compact) 8.dp else 10.dp),
                color = if (isSelected) activeBg else Color.Transparent,
                shadowElevation = if (isSelected && !isDark) 1.5.dp else 0.dp,
                modifier = Modifier.weight(1f),
            ) {
                Text(
                    text = label,
                    style = if (compact) MaterialTheme.typography.labelMedium else MaterialTheme.typography.labelLarge,
                    fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Normal,
                    color = if (isSelected) {
                        MaterialTheme.colorScheme.primary
                    } else {
                        MaterialTheme.colorScheme.onSurfaceVariant
                    },
                    textAlign = TextAlign.Center,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(
                        horizontal = 6.dp,
                        vertical = if (compact) 6.dp else 8.dp,
                    ),
                )
            }
        }
    }
}
