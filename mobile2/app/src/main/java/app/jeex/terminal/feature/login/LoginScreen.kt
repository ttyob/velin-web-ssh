package app.jeex.terminal.feature.login

import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.OpenInBrowser
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material.icons.rounded.VerifiedUser
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.ConnectionJoinCode
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.core.net.TailnetProfile
import app.jeex.terminal.feature.network.TailnetRuntime
import app.jeex.terminal.ui.theme.LocalAppBackground
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions

@Composable
fun LoginScreen(
    api: JeexApi,
    auth: AuthStore,
    sessionKey: String = "",
    onSignedIn: () -> Unit,
) {
    val context = LocalContext.current
    val viewModel: LoginViewModel = viewModel(
        key = "login_$sessionKey",
        factory = LoginViewModel.factory(api, auth),
    )
    val state by viewModel.state.collectAsStateWithLifecycle()
    var showPassword by remember { mutableStateOf(false) }
    var showTailnetConfig by remember { mutableStateOf(false) }
    var profileRevision by remember { mutableIntStateOf(0) }
    val selectedTailnet = remember(state.server, state.busy, profileRevision) { auth.activeTailnetProfile() }
    var tailnetHostname by remember(selectedTailnet, state.server) { mutableStateOf(selectedTailnet.hostname) }
    var tailnetControlURL by remember(selectedTailnet, state.server) { mutableStateOf(selectedTailnet.controlURL) }
    var tailnetAuthKey by remember(selectedTailnet, state.server) { mutableStateOf(selectedTailnet.authKey) }
    var tailnetEnabled by remember(selectedTailnet, state.server) { mutableStateOf(selectedTailnet.enabled) }
    val savedServers = remember(sessionKey, state.server, state.busy, profileRevision) { auth.listServers() }
    val activeServerId = remember(sessionKey, state.server, state.busy, profileRevision) { auth.activeServerId() }
    val tailnetState by TailnetRuntime.state.collectAsStateWithLifecycle()
    val scanLauncher = rememberLauncherForActivityResult(ScanContract()) { result ->
        val contents = result.contents ?: return@rememberLauncherForActivityResult
        runCatching {
            ConnectionJoinCode.parse(contents, api::normalizeServer)
        }.onSuccess { joined ->
            val existing = auth.listServers().firstOrNull {
                it.serverUrl.trim().trimEnd('/').equals(joined.serverUrl, ignoreCase = true)
            }
            val tailnet = TailnetProfile(
                enabled = joined.tailnetEnabled,
                hostname = joined.tailnetHostname,
                controlURL = joined.controlURL,
                authKey = existing?.tailnet?.authKey.orEmpty(),
            )
            auth.saveTailnetForServer(joined.serverUrl, tailnet, activate = true)
            api.reloadAuthState()
            viewModel.updateServer(joined.serverUrl)
            viewModel.updateUsername("")
            tailnetEnabled = joined.tailnetEnabled
            tailnetHostname = joined.tailnetHostname
            tailnetControlURL = joined.controlURL
            tailnetAuthKey = tailnet.authKey
            profileRevision++
            if (joined.tailnetEnabled) TailnetRuntime.ensureStarted(context) else TailnetRuntime.stop(context)
            Toast.makeText(
                context,
                if (joined.tailnetEnabled) "服务器已添加，请完成 Tailnet 授权" else "服务器已添加",
                Toast.LENGTH_LONG,
            ).show()
        }.onFailure { failure ->
            Toast.makeText(context, failure.message ?: "无法识别服务器二维码", Toast.LENGTH_LONG).show()
        }
    }

    LaunchedEffect(auth.tailnetEnabled, state.server) {
        if (auth.tailnetEnabled) TailnetRuntime.ensureStarted(context)
    }
    LaunchedEffect(auth.tailnetEnabled, tailnetState.connected, tailnetState.serverId) {
        if (!auth.tailnetEnabled || (tailnetState.connected && tailnetState.serverId == auth.activeServerId())) {
            viewModel.resume()
        }
    }

    LaunchedEffect(state.signedIn) {
        if (state.signedIn) {
            viewModel.signedInHandled()
            onSignedIn()
        }
    }

    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    val hasBg = LocalAppBackground.current.hasImage
    val baseCardColor = if (isLight) {
        MaterialTheme.colorScheme.surfaceContainerLowest
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }
    val cardColor = if (hasBg) baseCardColor.copy(alpha = 0.88f) else baseCardColor
    val fieldShape = RoundedCornerShape(12.dp)

    Scaffold(
        containerColor = if (hasBg) Color.Transparent else MaterialTheme.colorScheme.background,
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 32.dp),
            verticalArrangement = Arrangement.Center,
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            // Brand emblem
            Surface(
                shape = RoundedCornerShape(18.dp),
                color = MaterialTheme.colorScheme.primary.copy(alpha = 0.13f),
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.primary.copy(alpha = 0.25f)),
                modifier = Modifier.size(62.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(
                        imageVector = Icons.Rounded.Terminal,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.size(30.dp),
                    )
                }
            }

            Spacer(Modifier.height(16.dp))

            Text(
                text = "Jeex Terminal",
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.SemiBold,
            )
            Text(
                text = "连接到你的 WebSSH 服务端",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 4.dp, bottom = 26.dp),
                textAlign = TextAlign.Center,
            )

            // Unified login card
            Surface(
                shape = RoundedCornerShape(18.dp),
                color = cardColor,
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                modifier = Modifier.widthIn(max = 440.dp).fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth().padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    OutlinedTextField(
                        value = state.server,
                        onValueChange = viewModel::updateServer,
                        label = { Text("服务器地址") },
                        placeholder = { Text("例如 192.168.0.111:8080") },
                        leadingIcon = {
                            Icon(
                                Icons.Rounded.Dns,
                                contentDescription = null,
                                modifier = Modifier.size(20.dp),
                            )
                        },
                        singleLine = true,
                        shape = fieldShape,
                        modifier = Modifier.fillMaxWidth(),
                        keyboardOptions = KeyboardOptions(
                            keyboardType = KeyboardType.Uri,
                            imeAction = ImeAction.Next,
                        ),
                    )
                    if (auth.tailnetEnabled) {
                        Surface(
                            shape = RoundedCornerShape(10.dp),
                            color = MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.55f),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(Modifier.padding(horizontal = 12.dp, vertical = 9.dp)) {
                                Text(
                                    when {
                                        tailnetState.serverId != activeServerId -> "正在准备当前服务器的 Tailnet 网络"
                                        tailnetState.connected -> "Tailnet 已连接${tailnetState.ips.firstOrNull()?.let { " · $it" }.orEmpty()}"
                                        tailnetState.authUrl.isNotBlank() -> "Tailnet 需要登录授权"
                                        tailnetState.error.isNotBlank() -> tailnetState.error
                                        else -> "正在连接 Tailnet…"
                                    },
                                    style = MaterialTheme.typography.labelMedium,
                                    color = MaterialTheme.colorScheme.onSecondaryContainer,
                                )
                                if (tailnetState.authUrl.isNotBlank()) {
                                    TextButton(onClick = {
                                        context.startActivity(
                                            Intent(Intent.ACTION_VIEW, Uri.parse(tailnetState.authUrl))
                                                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                                        )
                                    }) {
                                        Icon(Icons.Rounded.OpenInBrowser, contentDescription = null, modifier = Modifier.size(17.dp))
                                        Spacer(Modifier.width(6.dp))
                                        Text("打开授权链接")
                                    }
                                }
                            }
                        }
                    }
                    Row(
                        modifier = Modifier.align(Alignment.Start),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        TextButton(onClick = { showTailnetConfig = true }) {
                            Icon(Icons.Rounded.Dns, contentDescription = null, modifier = Modifier.size(17.dp))
                            Spacer(Modifier.width(6.dp))
                            Text(if (auth.tailnetEnabled) "Tailnet 设置" else "配置 Tailnet")
                        }
                        TextButton(onClick = {
                            scanLauncher.launch(
                                ScanOptions().apply {
                                    setPrompt("扫描服务端设置页的 Jeex 二维码")
                                    setDesiredBarcodeFormats(ScanOptions.QR_CODE)
                                    setBeepEnabled(false)
                                    setOrientationLocked(true)
                                },
                            )
                        }) {
                            Icon(Icons.Rounded.QrCodeScanner, contentDescription = null, modifier = Modifier.size(17.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("扫码添加")
                        }
                    }
                    OutlinedTextField(
                        value = state.username,
                        onValueChange = viewModel::updateUsername,
                        label = { Text("用户名") },
                        leadingIcon = {
                            Icon(
                                Icons.Rounded.Person,
                                contentDescription = null,
                                modifier = Modifier.size(20.dp),
                            )
                        },
                        singleLine = true,
                        shape = fieldShape,
                        modifier = Modifier.fillMaxWidth(),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
                    )
                    OutlinedTextField(
                        value = state.password,
                        onValueChange = viewModel::updatePassword,
                        label = { Text("密码") },
                        leadingIcon = {
                            Icon(
                                Icons.Rounded.Lock,
                                contentDescription = null,
                                modifier = Modifier.size(20.dp),
                            )
                        },
                        trailingIcon = {
                            IconButton(onClick = { showPassword = !showPassword }) {
                                Icon(
                                    imageVector = if (showPassword) {
                                        Icons.Rounded.VisibilityOff
                                    } else {
                                        Icons.Rounded.Visibility
                                    },
                                    contentDescription = if (showPassword) "隐藏密码" else "显示密码",
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                        },
                        singleLine = true,
                        shape = fieldShape,
                        modifier = Modifier.fillMaxWidth(),
                        visualTransformation = if (showPassword) {
                            VisualTransformation.None
                        } else {
                            PasswordVisualTransformation()
                        },
                        keyboardOptions = KeyboardOptions(
                            keyboardType = KeyboardType.Password,
                            imeAction = if (state.needsTotp) ImeAction.Next else ImeAction.Done,
                        ),
                        keyboardActions = KeyboardActions(
                            onDone = { if (!state.needsTotp && !state.busy) viewModel.submit() },
                        ),
                    )
                    if (state.needsTotp) {
                        OutlinedTextField(
                            value = state.totp,
                            onValueChange = viewModel::updateTotp,
                            label = { Text("两步验证码") },
                            leadingIcon = {
                                Icon(
                                    Icons.Rounded.VerifiedUser,
                                    contentDescription = null,
                                    modifier = Modifier.size(20.dp),
                                )
                            },
                            singleLine = true,
                            shape = fieldShape,
                            modifier = Modifier.fillMaxWidth(),
                            keyboardOptions = KeyboardOptions(
                                keyboardType = KeyboardType.Number,
                                imeAction = ImeAction.Done,
                            ),
                            keyboardActions = KeyboardActions(
                                onDone = { if (!state.busy) viewModel.submit() },
                            ),
                        )
                    }

                    state.error?.let { message ->
                        Surface(
                            shape = RoundedCornerShape(10.dp),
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
                                    color = MaterialTheme.colorScheme.onErrorContainer,
                                    style = MaterialTheme.typography.bodySmall,
                                )
                            }
                        }
                    }

                    Spacer(Modifier.height(2.dp))

                    Button(
                        onClick = viewModel::submit,
                        enabled = !state.busy,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth().height(48.dp),
                    ) {
                        if (state.busy) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                strokeWidth = 2.dp,
                                color = MaterialTheme.colorScheme.onPrimary,
                            )
                            Spacer(Modifier.width(10.dp))
                            Text(
                                text = "登录中…",
                                style = MaterialTheme.typography.labelLarge.copy(fontSize = 15.sp),
                                fontWeight = FontWeight.SemiBold,
                            )
                        } else {
                            Text(
                                text = "登录",
                                style = MaterialTheme.typography.labelLarge.copy(fontSize = 15.sp),
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }
            }

            if (savedServers.size > 1) {
                Spacer(Modifier.height(14.dp))
                Surface(
                    shape = RoundedCornerShape(16.dp),
                    color = cardColor,
                    border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                    modifier = Modifier.widthIn(max = 440.dp).fillMaxWidth(),
                ) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        Text(
                            text = "快速切换已保存的服务器",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                        )
                        savedServers.forEachIndexed { index, profile ->
                            if (index > 0) {
                                HorizontalDivider(
                                    modifier = Modifier.padding(start = 16.dp),
                                    thickness = 0.5.dp,
                                    color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f),
                                )
                            }
                            val isCurrent = profile.id == activeServerId
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable(enabled = !state.busy && !isCurrent) {
                                        viewModel.selectSavedServer(profile)
                                    }
                                    .padding(horizontal = 16.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Icon(
                                    imageVector = if (isCurrent) Icons.Rounded.Check else Icons.Rounded.Dns,
                                    contentDescription = null,
                                    tint = if (isCurrent) {
                                        MaterialTheme.colorScheme.primary
                                    } else {
                                        MaterialTheme.colorScheme.onSurfaceVariant
                                    },
                                    modifier = Modifier.size(18.dp),
                                )
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        text = profile.displayName(),
                                        style = MaterialTheme.typography.bodyMedium,
                                        fontWeight = if (isCurrent) FontWeight.SemiBold else FontWeight.Medium,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Text(
                                        text = if (profile.username.isNotBlank()) {
                                            "${profile.username}@${profile.displayAddress()}"
                                        } else {
                                            profile.displayAddress()
                                        },
                                        style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                if (profile.loggedIn && !isCurrent) {
                                    Text(
                                        text = "免密切换",
                                        style = MaterialTheme.typography.labelSmall,
                                        color = Color(0xFF10B981),
                                    )
                                }
                            }
                        }
                    }
                }
            }

            Spacer(Modifier.height(20.dp))

            Text(
                text = "支持会话恢复 · 终端 · AI 协作与远程文件管理",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.75f),
                textAlign = TextAlign.Center,
            )
        }
    }
    if (showTailnetConfig) {
        AlertDialog(
            onDismissRequest = { showTailnetConfig = false },
            title = { Text("内嵌 Tailnet") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text("启用 Tailnet", modifier = Modifier.weight(1f))
                        Switch(checked = tailnetEnabled, onCheckedChange = { tailnetEnabled = it })
                    }
                    Text(
                        "配置会跟随当前服务器保存，添加多个服务器即可保存多套 Tailnet/Headscale 网络。内嵌节点不需要系统 VPN 权限，开启后可使用 http://jeex-terminal:8377 这类私网地址。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    OutlinedTextField(
                        value = tailnetHostname,
                        onValueChange = { tailnetHostname = it.take(63) },
                        label = { Text("节点名称") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = tailnetControlURL,
                        onValueChange = { tailnetControlURL = it },
                        label = { Text("控制面地址（可选）") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = tailnetAuthKey,
                        onValueChange = { tailnetAuthKey = it },
                        label = { Text("Auth Key（可留空登录）") },
                        visualTransformation = PasswordVisualTransformation(),
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            },
            confirmButton = {
                Button(onClick = {
                    val profile = TailnetProfile(
                        enabled = tailnetEnabled,
                        hostname = tailnetHostname,
                        controlURL = tailnetControlURL,
                        authKey = tailnetAuthKey,
                    )
                    val normalized = api.normalizeServer(state.server)
                    if (normalized.isNotBlank()) {
                        auth.saveTailnetForServer(normalized, profile, activate = true)
                    } else {
                        auth.saveActiveTailnet(profile)
                    }
                    profileRevision++
                    showTailnetConfig = false
                    if (tailnetEnabled) TailnetRuntime.ensureStarted(context) else TailnetRuntime.stop(context)
                }) { Text("保存并连接") }
            },
            dismissButton = {
                TextButton(onClick = { showTailnetConfig = false }) { Text("取消") }
            },
        )
    }
}
