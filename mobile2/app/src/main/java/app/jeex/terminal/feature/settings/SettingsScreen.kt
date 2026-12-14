package app.jeex.terminal.feature.settings

import app.jeex.terminal.feature.pip.LocalSessionPictureInPicture
import app.jeex.terminal.feature.pip.autoPictureInPicture
import app.jeex.terminal.feature.pip.saveAutoPictureInPicture
import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import android.widget.Toast
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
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
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.BrightnessAuto
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.DarkMode
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Devices
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.Fingerprint
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.Key
import androidx.compose.material.icons.rounded.LightMode
import androidx.compose.material.icons.rounded.NotificationsActive
import androidx.compose.material.icons.rounded.OpenInBrowser
import androidx.compose.material.icons.rounded.Palette
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Remove
import androidx.compose.material.icons.rounded.SystemUpdate
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Slider
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.fragment.app.FragmentActivity
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import app.jeex.terminal.BuildConfig
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.feature.ai.AiMonitorState
import app.jeex.terminal.feature.ai.AiMonitorProcessBridge
import app.jeex.terminal.feature.ai.AiTaskMonitorService
import app.jeex.terminal.feature.ai.aiNotificationsPermissionGranted
import app.jeex.terminal.feature.network.TailnetRuntime
import app.jeex.terminal.feature.network.TailnetUiState
import app.jeex.terminal.feature.security.AppLockConfig
import app.jeex.terminal.feature.security.RelockPolicy
import app.jeex.terminal.feature.security.canUseSystemAuth
import app.jeex.terminal.feature.security.hashAppLockPin
import app.jeex.terminal.feature.security.launchSystemAuth
import app.jeex.terminal.feature.update.GITHUB_RELEASES_PAGE
import app.jeex.terminal.feature.update.InstallLaunchResult
import app.jeex.terminal.feature.update.UpdateInfo
import app.jeex.terminal.feature.update.checkGitHubUpdate
import app.jeex.terminal.feature.update.downloadApkUpdate
import app.jeex.terminal.feature.update.formatApkSize
import app.jeex.terminal.feature.update.installDownloadedApk
import app.jeex.terminal.ui.theme.AppBackgroundState
import java.io.File
import app.jeex.terminal.ui.theme.LocalAppBackground
import app.jeex.terminal.ui.theme.MAX_BG_SCRIM
import app.jeex.terminal.ui.theme.MIN_BG_SCRIM
import app.jeex.terminal.ui.theme.ThemeMode
import app.jeex.terminal.ui.theme.ThemePalette
import app.jeex.terminal.ui.theme.clearAppBackground
import app.jeex.terminal.ui.theme.importAppBackground
import app.jeex.terminal.ui.theme.palettePreview
import app.jeex.terminal.ui.theme.rememberBackgroundImageBitmap
import app.jeex.terminal.ui.theme.saveAppBackgroundScrim
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

private enum class SettingsPage(val title: String) {
    Root("设置"),
    Servers("服务器管理"),
    Appearance("外观与主题"),
    Background("应用背景图"),
    Terminal("终端显示"),
    Tailnet("Tailnet 网络"),
    Monitor("后台提醒"),
    SmallWindow("会话小窗"),
    Security("启动安全校验"),
    Update("客户端更新"),
    ServerUpdate("服务端更新"),
    About("关于"),
}

private fun notificationsAllowed(context: Context): Boolean {
    return aiNotificationsPermissionGranted(context)
}

private fun tailnetStatusLabel(enabled: Boolean, state: TailnetUiState): String = when {
    !enabled -> "未开启"
    state.connected -> "已连接 ${state.ips.firstOrNull().orEmpty()}".trim()
    state.authUrl.isNotBlank() -> "等待浏览器登录授权"
    state.error.isNotBlank() -> state.error
    state.running -> "正在连接 Tailnet"
    else -> "准备启动 Tailnet"
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(
    api: JeexApi,
    auth: AuthStore,
    onSignedOut: () -> Unit,
    onServerSwitched: (needsLogin: Boolean) -> Unit = {},
    themeMode: ThemeMode,
    onThemeModeChange: (ThemeMode) -> Unit,
    themePalette: ThemePalette,
    onThemePaletteChange: (ThemePalette) -> Unit,
    appBackground: AppBackgroundState,
    onAppBackgroundChange: (AppBackgroundState) -> Unit,
    appLock: AppLockConfig,
    onAppLockChange: (AppLockConfig) -> Unit,
) {
    val context = LocalContext.current
    val activity = context as? FragmentActivity
    val prefs = remember {
        context.getSharedPreferences("jeex_terminal", Context.MODE_PRIVATE)
    }
    var page by remember { mutableStateOf(SettingsPage.Root) }
    var fontSize by remember { mutableIntStateOf(prefs.getInt("fontSize", 14)) }
    var busy by remember { mutableStateOf(false) }
    var bgBusy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var showPinDialog by remember { mutableStateOf(false) }
    var showPasswordDialog by remember { mutableStateOf(false) }
    var showDevicesSheet by remember { mutableStateOf(false) }
    var showAddServerDialog by remember { mutableStateOf(false) }
    var updateInfo by remember { mutableStateOf<UpdateInfo?>(null) }
    var checkingUpdate by remember { mutableStateOf(false) }
    var updateError by remember { mutableStateOf<String?>(null) }
    var downloadingApk by remember { mutableStateOf(false) }
    var downloadedBytes by remember { mutableLongStateOf(0L) }
    var totalApkBytes by remember { mutableLongStateOf(0L) }
    var downloadedApkFile by remember { mutableStateOf<File?>(null) }
    val scope = rememberCoroutineScope()
    val monitorRunning by AiMonitorState.running.collectAsState()
    val monitorConnected by AiMonitorState.connected.collectAsState()
    val monitorAwaiting by AiMonitorState.awaiting.collectAsState()
    val monitorError by AiMonitorState.error.collectAsState()
    // running is process-local and is false while a killed foreground service
    // is being recreated. The switch must reflect the persisted user choice.
    var autoPip by remember { mutableStateOf(autoPictureInPicture(context)) }
    val pipController = LocalSessionPictureInPicture.current
    val pipSupported = pipController?.supported == true
    var monitorEnabled by remember { mutableStateOf(auth.aiMonitorEnabled) }
    var notifyAwaiting by remember { mutableStateOf(auth.aiNotifyAwaiting) }
    var notifyFinished by remember { mutableStateOf(auth.aiNotifyFinished) }
    var notifyInterrupted by remember { mutableStateOf(auth.aiNotifyInterrupted) }
    var tailnetEnabled by remember { mutableStateOf(auth.tailnetEnabled) }
    var tailnetHostname by remember { mutableStateOf(auth.tailnetHostname) }
    var tailnetControlURL by remember { mutableStateOf(auth.tailnetControlURL) }
    var tailnetAuthKey by remember { mutableStateOf(auth.tailnetAuthKey) }
    var showTailnetAuthKey by remember { mutableStateOf(false) }
    var tailnetSaving by remember { mutableStateOf(false) }
    val tailnetState by TailnetRuntime.state.collectAsState()
    var notificationsGranted by remember { mutableStateOf(notificationsAllowed(context)) }
    var pendingMonitorEnable by remember { mutableStateOf(false) }
    var pendingTailnetEnable by remember { mutableStateOf(false) }
    val notificationPermission = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        notificationsGranted = granted
        val shouldStart = pendingMonitorEnable
        val shouldStartTailnet = pendingTailnetEnable
        pendingMonitorEnable = false
        pendingTailnetEnable = false
        if (!granted) {
            if (shouldStartTailnet) {
                auth.tailnetEnabled = false
                tailnetEnabled = false
            }
            Toast.makeText(context, "没有通知权限，后台服务无法保持运行", Toast.LENGTH_LONG).show()
        } else if (shouldStart) {
            monitorEnabled = true
            AiMonitorState.error.value = null
            AiTaskMonitorService.start(context)
        }
        if (granted && shouldStartTailnet) {
            TailnetRuntime.ensureStarted(context)
            Toast.makeText(context, "已启动内嵌 Tailnet", Toast.LENGTH_SHORT).show()
        }
    }

    LaunchedEffect(monitorError) {
        if (monitorError != null && !auth.aiMonitorEnabled) {
            monitorEnabled = false
        }
    }

    fun startMonitor() {
        notificationsGranted = notificationsAllowed(context)
        if (!notificationsGranted) {
            pendingMonitorEnable = true
            notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
            return
        }
        monitorEnabled = true
        AiMonitorState.error.value = null
        AiTaskMonitorService.start(context)
    }

    fun saveTailnet(nextEnabled: Boolean) {
        val hostname = tailnetHostname.trim()
        if (hostname.isBlank()) {
            Toast.makeText(context, "请填写 Tailnet 节点名称", Toast.LENGTH_SHORT).show()
            return
        }
        auth.tailnetHostname = hostname
        auth.tailnetControlURL = tailnetControlURL
        auth.tailnetAuthKey = tailnetAuthKey
        auth.tailnetEnabled = nextEnabled
        tailnetEnabled = nextEnabled
        tailnetSaving = true
        if (!nextEnabled) {
            TailnetRuntime.stop(context)
            tailnetSaving = false
            Toast.makeText(context, "Tailnet 已停止", Toast.LENGTH_SHORT).show()
            return
        }
        notificationsGranted = notificationsAllowed(context)
        if (!notificationsGranted && Build.VERSION.SDK_INT >= 33) {
            pendingTailnetEnable = true
            notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
            tailnetSaving = false
            return
        }
        TailnetRuntime.ensureStarted(context)
        tailnetSaving = false
        Toast.makeText(context, "正在启动内嵌 Tailnet", Toast.LENGTH_SHORT).show()
    }

    fun runCheckUpdate() {
        if (checkingUpdate || downloadingApk) return
        scope.launch {
            checkingUpdate = true
            updateError = null
            val result = checkGitHubUpdate(BuildConfig.VERSION_NAME)
            checkingUpdate = false
            result.onSuccess { info ->
                updateInfo = info
            }.onFailure { err ->
                updateError = err.message ?: "检查更新失败"
            }
        }
    }

    LaunchedEffect(page) {
        if (page == SettingsPage.Update && updateInfo == null && !checkingUpdate) {
            runCheckUpdate()
        }
    }

    BackHandler(enabled = page != SettingsPage.Root) {
        page = SettingsPage.Root
    }

    val pickBackground = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.GetContent(),
    ) { uri ->
        if (uri == null || bgBusy) return@rememberLauncherForActivityResult
        scope.launch {
            bgBusy = true
            val result = importAppBackground(context, uri, appBackground.scrimAlpha)
            bgBusy = false
            result.onSuccess { updated ->
                onAppBackgroundChange(updated)
                Toast.makeText(context, "背景图已更新", Toast.LENGTH_SHORT).show()
            }.onFailure { failure ->
                Toast.makeText(context, failure.message ?: "设置背景图失败", Toast.LENGTH_SHORT).show()
            }
        }
    }

    val systemDark = isSystemInDarkTheme()
    val effectiveDark = when (themeMode) {
        ThemeMode.Light -> false
        ThemeMode.Dark -> true
        ThemeMode.System -> systemDark
    }

    fun saveFontSize(value: Int) {
        val next = value.coerceIn(7, 30)
        fontSize = next
        prefs.edit().putInt("fontSize", next).apply()
    }

    val displayUser = auth.lastUsername.ifBlank { "未知用户" }
    val displayServer = auth.serverUrl
        .removePrefix("https://")
        .removePrefix("http://")
        .ifBlank { "未设置服务器" }

    val hasBg = LocalAppBackground.current.hasImage
    val containerBg = if (hasBg) Color.Transparent else MaterialTheme.colorScheme.background

    Scaffold(
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        containerColor = containerBg,
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(containerColor = containerBg),
                title = {
                    Text(
                        text = page.title,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                    )
                },
                navigationIcon = {
                    if (page != SettingsPage.Root) {
                        IconButton(onClick = { page = SettingsPage.Root }) {
                            Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回设置")
                        }
                    }
                },
                actions = {
                    if (page == SettingsPage.Servers) {
                        IconButton(onClick = { showAddServerDialog = true }) {
                            Icon(Icons.Rounded.Add, contentDescription = "添加服务器")
                        }
                    }
                },
            )
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(start = 16.dp, end = 16.dp, top = 6.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(18.dp),
        ) {
            when (page) {
                SettingsPage.Servers -> {
                    ServerManagementPage(
                        api = api,
                        auth = auth,
                        onServerSwitched = onServerSwitched,
                        showAddDialog = showAddServerDialog,
                        onDismissAddDialog = { showAddServerDialog = false },
                        onOpenAddDialog = { showAddServerDialog = true },
                    )
                }

                SettingsPage.Root -> {
                    val savedServers = remember(page, auth.serverUrl, auth.lastUsername) {
                        auth.listServers()
                    }
                    val activeServer = savedServers.firstOrNull { it.id == auth.activeServerId() }
                    val activeServerTitle = activeServer?.displayName()?.takeIf { it.isNotBlank() } ?: displayServer
                    // Apple-style profile header card (tap to manage/switch servers)
                    GroupedCard {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable { page = SettingsPage.Servers }
                                .padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(48.dp)
                                    .background(
                                        color = MaterialTheme.colorScheme.primary.copy(alpha = 0.14f),
                                        shape = CircleShape,
                                    ),
                                contentAlignment = Alignment.Center,
                            ) {
                                val initial = auth.lastUsername.trim().firstOrNull()?.uppercaseChar()
                                if (initial != null) {
                                    Text(
                                        text = initial.toString(),
                                        style = MaterialTheme.typography.titleLarge,
                                        fontWeight = FontWeight.SemiBold,
                                        color = MaterialTheme.colorScheme.primary,
                                    )
                                } else {
                                    Icon(
                                        imageVector = Icons.Rounded.Person,
                                        contentDescription = null,
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(24.dp),
                                    )
                                }
                            }
                            Column(
                                modifier = Modifier.weight(1f).padding(start = 14.dp),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = displayUser,
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Text(
                                    text = displayServer,
                                    style = MaterialTheme.typography.bodySmall.copy(
                                        fontFamily = FontFamily.Monospace,
                                    ),
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = if (savedServers.size > 1) "${savedServers.size} 台" else "切换",
                                    style = MaterialTheme.typography.labelMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                                Icon(
                                    imageVector = Icons.Rounded.ChevronRight,
                                    contentDescription = "服务器管理",
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.6f),
                                    modifier = Modifier.size(19.dp),
                                )
                            }
                        }
                    }

                    // Group 0: Server Management
                    GroupedCard {
                        SettingsListRow(
                            icon = Icons.Rounded.Dns,
                            iconBg = Color(0xFF0284C7),
                            title = "服务器管理",
                            value = activeServerTitle,
                            onClick = { page = SettingsPage.Servers },
                        )
                        InsetRowDivider()
                        SettingsListRow(
                            icon = Icons.Rounded.Devices,
                            iconBg = Color(0xFF14B8A6),
                            title = "Tailnet 网络",
                            value = when {
                                tailnetState.connected -> "已连接"
                                tailnetEnabled -> "正在连接"
                                else -> "未开启"
                            },
                            onClick = { page = SettingsPage.Tailnet },
                        )
                    }

                    // Group 1: Display & Personalization
                    GroupedCard {
                        SettingsListRow(
                            icon = Icons.Rounded.Palette,
                            iconBg = Color(0xFFE0528A),
                            title = "外观与主题",
                            value = "${themePalette.label} · ${themeMode.label}",
                            onClick = { page = SettingsPage.Appearance },
                        )
                        InsetRowDivider()
                        SettingsListRow(
                            icon = Icons.Rounded.Image,
                            iconBg = Color(0xFF0EA5E9),
                            title = "应用背景图",
                            value = if (appBackground.hasImage) "已启用" else "默认",
                            onClick = { page = SettingsPage.Background },
                        )
                        InsetRowDivider()
                        SettingsListRow(
                            icon = Icons.Rounded.Terminal,
                            iconBg = Color(0xFF6366F1),
                            title = "终端显示",
                            value = "${fontSize}sp",
                            onClick = { page = SettingsPage.Terminal },
                        )
                        InsetRowDivider()
                        SettingsListRow(
                            icon = Icons.Rounded.Terminal,
                            iconBg = Color(0xFF0EA5E9),
                            title = "会话小窗",
                            value = if (autoPip) "自动进入" else "手动进入",
                            onClick = { page = SettingsPage.SmallWindow },
                        )
                        InsetRowDivider()
                        SettingsListRow(
                            icon = Icons.Rounded.NotificationsActive,
                            iconBg = Color(0xFF8B5CF6),
                            title = "后台提醒",
                            value = if (monitorRunning) "已开启" else "未开启",
                            onClick = { page = SettingsPage.Monitor },
                        )
                    }

                    // Group 2: Security
                    GroupedCard {
                        SettingsListRow(
                            icon = Icons.Rounded.Fingerprint,
                            iconBg = Color(0xFF10B981),
                            title = "启动安全校验",
                            value = if (appLock.enabled) "已开启" else "未开启",
                            onClick = { page = SettingsPage.Security },
                        )
                    }

                    // Group 3: Updates & About
                    GroupedCard {
                        SettingsListRow(
                            icon = Icons.Rounded.SystemUpdate,
                            iconBg = Color(0xFF3B82F6),
                            title = "客户端更新",
                            value = when {
                                updateInfo?.hasUpdate == true -> "发现 v${updateInfo!!.latestVersion}"
                                else -> "v${BuildConfig.VERSION_NAME}"
                            },
                            onClick = { page = SettingsPage.Update },
                        )
                        InsetRowDivider()
                        SettingsListRow(
                            icon = Icons.Rounded.Dns,
                            iconBg = Color(0xFF10B981),
                            title = "服务端更新",
                            value = "检查 / 升级",
                            onClick = { page = SettingsPage.ServerUpdate },
                        )
                        InsetRowDivider()
                        SettingsListRow(
                            icon = Icons.Rounded.Info,
                            iconBg = Color(0xFF64748B),
                            title = "关于 Jeex Terminal",
                            value = "v${BuildConfig.VERSION_NAME}",
                            onClick = { page = SettingsPage.About },
                        )
                    }

                    error?.let { message ->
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

                    // Apple-style standalone centered destructive sign-out card
                    GroupedCard {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable(enabled = !busy) {
                                    scope.launch {
                                        busy = true
                                        try {
                                            api.logout()
                                            onSignedOut()
                                        } catch (failure: Exception) {
                                            error = failure.message ?: "退出登录失败"
                                        } finally {
                                            busy = false
                                        }
                                    }
                                }
                                .padding(vertical = 14.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            if (busy) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(18.dp),
                                    strokeWidth = 2.dp,
                                    color = MaterialTheme.colorScheme.error,
                                )
                            } else {
                                Text(
                                    text = "退出登录",
                                    style = MaterialTheme.typography.bodyLarge,
                                    fontWeight = FontWeight.Medium,
                                    color = MaterialTheme.colorScheme.error,
                                )
                            }
                        }
                    }
                }

                SettingsPage.Appearance -> {
                    GroupedSection(header = "明暗模式") {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(12.dp),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            ThemeMode.entries.forEach { mode ->
                                ThemeModeSegment(
                                    mode = mode,
                                    selected = themeMode == mode,
                                    onClick = { onThemeModeChange(mode) },
                                    modifier = Modifier.weight(1f),
                                )
                            }
                        }
                    }

                    GroupedSection(
                        header = if (effectiveDark) "主题配色（当前预览：深色）" else "主题配色（当前预览：浅色）",
                        footer = "终端画布保持深色背景，保证命令输出与光标清晰可见。",
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(12.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            ThemePalette.entries.chunked(2).forEach { rowItems ->
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    rowItems.forEach { palette ->
                                        PaletteCard(
                                            palette = palette,
                                            darkTheme = effectiveDark,
                                            selected = themePalette == palette,
                                            onClick = { onThemePaletteChange(palette) },
                                            modifier = Modifier.weight(1f),
                                        )
                                    }
                                    if (rowItems.size == 1) Spacer(Modifier.weight(1f))
                                }
                            }
                        }
                    }
                }

                SettingsPage.Background -> {
                    val bgThumb = rememberBackgroundImageBitmap(appBackground)
                    GroupedSection(
                        header = "壁纸预览",
                        footer = "图片将压缩保存在应用私有目录，不会上传到服务器。",
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(170.dp)
                                    .clip(RoundedCornerShape(12.dp))
                                    .background(MaterialTheme.colorScheme.surfaceContainerHigh)
                                    .border(
                                        1.dp,
                                        MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f),
                                        RoundedCornerShape(12.dp),
                                    ),
                                contentAlignment = Alignment.Center,
                            ) {
                                if (bgThumb != null) {
                                    Image(
                                        bitmap = bgThumb,
                                        contentDescription = "当前背景图",
                                        contentScale = ContentScale.Crop,
                                        modifier = Modifier.fillMaxSize(),
                                    )
                                    Box(
                                        modifier = Modifier
                                            .fillMaxSize()
                                            .background(
                                                MaterialTheme.colorScheme.background.copy(
                                                    alpha = appBackground.scrimAlpha,
                                                ),
                                            ),
                                    )
                                    Text(
                                        text = "遮罩效果预览",
                                        style = MaterialTheme.typography.titleSmall,
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                } else {
                                    Column(
                                        horizontalAlignment = Alignment.CenterHorizontally,
                                        verticalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        Icon(
                                            imageVector = Icons.Rounded.Image,
                                            contentDescription = null,
                                            tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.6f),
                                            modifier = Modifier.size(32.dp),
                                        )
                                        Text(
                                            text = "尚未设置背景图",
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }
                                }
                            }

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Surface(
                                    onClick = { if (!bgBusy) pickBackground.launch("image/*") },
                                    enabled = !bgBusy,
                                    shape = RoundedCornerShape(11.dp),
                                    color = MaterialTheme.colorScheme.primary,
                                    contentColor = MaterialTheme.colorScheme.onPrimary,
                                    modifier = Modifier.weight(1f).height(42.dp),
                                ) {
                                    Box(contentAlignment = Alignment.Center) {
                                        if (bgBusy) {
                                            CircularProgressIndicator(
                                                modifier = Modifier.size(16.dp),
                                                strokeWidth = 2.dp,
                                                color = MaterialTheme.colorScheme.onPrimary,
                                            )
                                        } else {
                                            Text(
                                                text = if (appBackground.hasImage) "更换图片" else "从相册选择",
                                                style = MaterialTheme.typography.labelLarge,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                        }
                                    }
                                }

                                if (appBackground.hasImage) {
                                    Surface(
                                        onClick = {
                                            if (bgBusy) return@Surface
                                            scope.launch {
                                                bgBusy = true
                                                val cleared = clearAppBackground(context, appBackground.scrimAlpha)
                                                bgBusy = false
                                                onAppBackgroundChange(cleared)
                                                Toast.makeText(context, "已恢复默认背景", Toast.LENGTH_SHORT).show()
                                            }
                                        },
                                        enabled = !bgBusy,
                                        shape = RoundedCornerShape(11.dp),
                                        color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.5f),
                                        contentColor = MaterialTheme.colorScheme.error,
                                        modifier = Modifier.height(42.dp),
                                    ) {
                                        Row(
                                            modifier = Modifier.padding(horizontal = 14.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                                        ) {
                                            Icon(Icons.Rounded.DeleteOutline, contentDescription = null, modifier = Modifier.size(17.dp))
                                            Text("清除", style = MaterialTheme.typography.labelLarge)
                                        }
                                    }
                                }
                            }

                            if (appBackground.hasImage) {
                                Column {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                    ) {
                                        Text(
                                            text = "遮罩浓度",
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                        Text(
                                            text = "${(appBackground.scrimAlpha * 100f).roundToInt()}%",
                                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }
                                    Slider(
                                        value = appBackground.scrimAlpha,
                                        onValueChange = { value ->
                                            onAppBackgroundChange(appBackground.copy(scrimAlpha = value))
                                        },
                                        onValueChangeFinished = {
                                            saveAppBackgroundScrim(context, appBackground.scrimAlpha)
                                        },
                                        valueRange = MIN_BG_SCRIM..MAX_BG_SCRIM,
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                }
                            }
                        }
                    }
                }

                SettingsPage.Terminal -> {
                    GroupedSection(
                        header = "字体大小",
                        footer = "重新打开终端后生效，也可以在终端菜单里临时缩放。",
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = "默认字号",
                                    style = MaterialTheme.typography.bodyLarge,
                                    modifier = Modifier.weight(1f),
                                )
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    StepperButton(
                                        icon = Icons.Rounded.Remove,
                                        contentDescription = "减小字号",
                                        enabled = fontSize > 7,
                                        onClick = { saveFontSize(fontSize - 1) },
                                    )
                                    Text(
                                        text = "${fontSize}sp",
                                        style = MaterialTheme.typography.titleSmall.copy(fontFamily = FontFamily.Monospace),
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.width(42.dp),
                                        textAlign = TextAlign.Center,
                                    )
                                    StepperButton(
                                        icon = Icons.Rounded.Add,
                                        contentDescription = "增大字号",
                                        enabled = fontSize < 30,
                                        onClick = { saveFontSize(fontSize + 1) },
                                    )
                                }
                            }

                            Surface(
                                shape = RoundedCornerShape(10.dp),
                                color = Color(0xFF0E1117),
                                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f)),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Text(
                                    text = "$displayUser@jeex:~$ ls -la",
                                    style = MaterialTheme.typography.bodyMedium.copy(
                                        fontFamily = FontFamily.Monospace,
                                        fontSize = fontSize.coerceIn(10, 22).sp,
                                    ),
                                    color = Color(0xFFD8E6F3),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 12.dp),
                                )
                            }
                        }
                    }
                }

                SettingsPage.SmallWindow -> {
                    GroupedSection(
                        header = "画中画",
                        footer = "在终端或 AI 对话中，按 Home 或切换应用时自动进入小窗。小窗用于查看输出，展开小窗可返回完整页面；返回键仍正常返回。也可从会话菜单手动进入。",
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f).padding(end = 12.dp)) {
                                Text("切到后台自动小窗", style = MaterialTheme.typography.bodyLarge)
                                Text(
                                    if (pipSupported) "仅对当前终端或 AI 对话生效，默认关闭" else "当前设备不支持画中画",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Switch(
                                checked = autoPip,
                                enabled = pipSupported,
                                onCheckedChange = { autoPip = it; saveAutoPictureInPicture(context, it) },
                            )
                        }
                        if (!pipController?.lastError.isNullOrBlank()) {
                            InsetRowDivider()
                            Text(
                                text = pipController.lastError.orEmpty(),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.error,
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 10.dp),
                            )
                        }
                        if (pipSupported) {
                            InsetRowDivider()
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 7.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    "Android 或厂商系统可能单独关闭本应用的画中画权限",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.weight(1f),
                                )
                                TextButton(onClick = {
                                    val intent = Intent(
                                        "android.settings.PICTURE_IN_PICTURE_SETTINGS",
                                        Uri.parse("package:${context.packageName}"),
                                    )
                                    runCatching { context.startActivity(intent) }.onFailure {
                                        context.startActivity(
                                            Intent(
                                                Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                                                Uri.parse("package:${context.packageName}"),
                                            ),
                                        )
                                    }
                                }) { Text("系统设置") }
                            }
                        }
                    }
                }

                SettingsPage.Tailnet -> {
                    GroupedSection(
                        header = "内嵌 Tailnet",
                        footer = "Tailscale 以用户态运行在 Jeex 内，不需要 Root、VPN 权限或公网端口。开启后会以前台服务维持一个私网节点，只把当前服务器域名的 HTTP/WebSocket 请求交给该节点。",
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f).padding(end = 12.dp)) {
                                Text("启用 Tailnet 连接", style = MaterialTheme.typography.bodyLarge)
                                Text(
                                    tailnetStatusLabel(tailnetEnabled, tailnetState),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Switch(
                                checked = tailnetEnabled,
                                enabled = !tailnetSaving,
                                onCheckedChange = { saveTailnet(it) },
                            )
                        }
                    }

                    GroupedSection(
                        header = "节点配置",
                        footer = "官方 Tailscale 控制面可将控制面地址留空；Headscale 请填写可访问的控制面 URL。Auth Key 会保存在 Android 加密偏好中。",
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            OutlinedTextField(
                                value = tailnetHostname,
                                onValueChange = { tailnetHostname = it.take(63) },
                                label = { Text("节点名称") },
                                supportingText = { Text("例如 jeex-android") },
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            OutlinedTextField(
                                value = tailnetControlURL,
                                onValueChange = { tailnetControlURL = it },
                                label = { Text("控制面地址（可选）") },
                                supportingText = { Text("官方 Tailscale 留空；Headscale 填写 https://...") },
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            OutlinedTextField(
                                value = tailnetAuthKey,
                                onValueChange = { tailnetAuthKey = it },
                                label = { Text("Auth Key（可选）") },
                                supportingText = { Text("留空时可在状态区打开 Tailscale 登录授权链接") },
                                visualTransformation = if (showTailnetAuthKey) VisualTransformation.None else PasswordVisualTransformation(),
                                trailingIcon = {
                                    IconButton(onClick = { showTailnetAuthKey = !showTailnetAuthKey }) {
                                        Icon(Icons.Rounded.Key, contentDescription = if (showTailnetAuthKey) "隐藏 Auth Key" else "显示 Auth Key")
                                    }
                                },
                                singleLine = true,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            Button(
                                onClick = { saveTailnet(tailnetEnabled) },
                                enabled = !tailnetSaving,
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Text(if (tailnetEnabled) "保存并重新连接" else "保存配置")
                            }
                        }
                    }

                    GroupedSection(
                        header = "运行状态",
                        footer = "服务器 Tailscale 开启后，Android 服务器地址可填写 http://$tailnetHostname:8377，或使用服务端返回的 Tailnet IP/MagicDNS 地址。",
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            InfoRow("状态", tailnetState.state.ifBlank { "Stopped" })
                            InfoRow("Tailnet IP", tailnetState.ips.joinToString(", ").ifBlank { "--" }, mono = true)
                            InfoRow("本地代理", tailnetState.proxyAddress.ifBlank { "--" }, mono = true)
                            if (tailnetState.error.isNotBlank()) {
                                Text(tailnetState.error, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
                            }
                            if (tailnetState.authUrl.isNotBlank()) {
                                TextButton(onClick = {
                                    context.startActivity(
                                        Intent(Intent.ACTION_VIEW, Uri.parse(tailnetState.authUrl))
                                            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                                    )
                                }) {
                                    Icon(Icons.Rounded.OpenInBrowser, contentDescription = null, modifier = Modifier.size(17.dp))
                                    Spacer(Modifier.width(7.dp))
                                    Text("打开 Tailscale 登录授权")
                                }
                            }
                        }
                    }
                }

                SettingsPage.Monitor -> {
                    GroupedSection(
                        header = "后台任务提醒",
                        footer = "开启后会以前台服务维持任务连接，并尽量保持一条常驻通知，直到你手动关闭。系统或厂商仍可能根据后台策略停止连接。",
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(28.dp)
                                    .background(Color(0xFF8B5CF6), RoundedCornerShape(7.dp)),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    Icons.Rounded.NotificationsActive,
                                    contentDescription = null,
                                    tint = Color.White,
                                    modifier = Modifier.size(17.dp),
                                )
                            }
                            Column(
                                modifier = Modifier.weight(1f).padding(start = 12.dp, end = 8.dp),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    "常驻通知与后台提醒",
                                    style = MaterialTheme.typography.bodyLarge.copy(fontSize = 15.sp),
                                )
                                Text(
                                    when {
                                        monitorConnected -> "已连接任务中心"
                                        monitorRunning -> "连接中断，正在重试…"
                                        monitorEnabled -> "正在恢复后台连接…"
                                        else -> "默认关闭，按需开启"
                                    },
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Switch(
                                checked = monitorEnabled,
                                onCheckedChange = { next ->
                                    if (next) {
                                        startMonitor()
                                    } else {
                                        monitorEnabled = false
                                        AiTaskMonitorService.stop(context)
                                    }
                                },
                            )
                        }
                        if (monitorRunning && monitorAwaiting > 0) {
                            InsetRowDivider()
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Icon(
                                    Icons.Rounded.NotificationsActive,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.tertiary,
                                    modifier = Modifier.size(16.dp),
                                )
                                Text(
                                    "${monitorAwaiting} 个会话等待确认",
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                        }
                    }

                    GroupedSection(
                        header = "提醒类型",
                        footer = "三类提醒使用独立通知渠道。关闭某一类不会停止后台 WebSocket，也不会影响其他提醒。",
                    ) {
                        AiNotificationPreferenceRow(
                            title = "等待确认",
                            description = "AI 请求命令、文件修改或其他批准时提醒",
                            checked = notifyAwaiting,
                            onCheckedChange = {
                                notifyAwaiting = it
                                auth.aiNotifyAwaiting = it
                                AiMonitorProcessBridge.syncAuth(context)
                            },
                        )
                        InsetRowDivider()
                        AiNotificationPreferenceRow(
                            title = "任务完成",
                            description = "任务从执行中变为空闲时提醒",
                            checked = notifyFinished,
                            onCheckedChange = {
                                notifyFinished = it
                                auth.aiNotifyFinished = it
                                AiMonitorProcessBridge.syncAuth(context)
                            },
                        )
                        InsetRowDivider()
                        AiNotificationPreferenceRow(
                            title = "中断和退出",
                            description = "CLI 退出、终端断开或会话不可用时提醒",
                            checked = notifyInterrupted,
                            onCheckedChange = {
                                notifyInterrupted = it
                                auth.aiNotifyInterrupted = it
                                AiMonitorProcessBridge.syncAuth(context)
                            },
                        )
                    }

                    BatteryOptimizationSection()

                    monitorError?.takeIf { it.isNotBlank() }?.let { message ->
                        GroupedSection(header = "状态") {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Icon(
                                    Icons.Rounded.ErrorOutline,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.error,
                                    modifier = Modifier.size(16.dp),
                                )
                                Text(
                                    message,
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }

                    GroupedSection(
                        header = "通知权限",
                        footer = "Android 13 及以上需要允许通知，锁屏提醒才会出现在通知栏。",
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                if (notificationsGranted) "已允许通知" else "通知被关闭",
                                style = MaterialTheme.typography.bodyLarge.copy(fontSize = 15.sp),
                                modifier = Modifier.weight(1f),
                            )
                            if (!notificationsGranted) {
                                TextButton(
                                    onClick = {
                                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                                            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
                                            PackageManager.PERMISSION_GRANTED
                                        ) {
                                            notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
                                        } else {
                                            context.startActivity(
                                                Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                                                    .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName),
                                            )
                                        }
                                    },
                                ) { Text("去授权") }
                            } else {
                                Icon(
                                    Icons.Rounded.Check,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.primary,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                        InsetRowDivider()
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text("测试提醒", style = MaterialTheme.typography.bodyMedium)
                                Text(
                                    "发送等待确认、任务完成和中断三条通知，检查声音、振动和锁屏显示",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            TextButton(onClick = {
                                AiTaskMonitorService.sendTestNotifications(context)
                                    .onSuccess {
                                        Toast.makeText(context, "三类测试提醒已发送", Toast.LENGTH_SHORT).show()
                                    }
                                    .onFailure {
                                        Toast.makeText(
                                            context,
                                            it.message ?: "发送测试提醒失败",
                                            Toast.LENGTH_LONG,
                                        ).show()
                                    }
                            }) { Text("发送") }
                        }
                    }
                }

                SettingsPage.Security -> {
                    val systemAvailable = remember(context) { canUseSystemAuth(context) }

                    GroupedSection(
                        header = "启动校验",
                        footer = "开启后，每次打开应用或从后台返回时需要验证身份，保护你的服务器连接与凭据。",
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text("启用应用安全锁", style = MaterialTheme.typography.bodyLarge)
                                Text(
                                    text = if (appLock.enabled) "启动时验证指纹、人脸或密码" else "未开启启动校验",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Switch(
                                checked = appLock.enabled,
                                onCheckedChange = { enable ->
                                    if (!enable) {
                                        onAppLockChange(appLock.copy(enabled = false))
                                        return@Switch
                                    }
                                    if (!systemAvailable && !appLock.hasCustomPin) {
                                        showPinDialog = true
                                        Toast.makeText(context, "设备未开启系统锁屏，请先设置应用密码", Toast.LENGTH_SHORT).show()
                                    } else if (systemAvailable && appLock.useSystemAuth && activity != null) {
                                        launchSystemAuth(
                                            activity = activity,
                                            title = "启用安全校验",
                                            subtitle = "验证一次身份以开启应用安全锁",
                                            onSuccess = {
                                                onAppLockChange(appLock.copy(enabled = true))
                                                Toast.makeText(context, "已开启启动安全校验", Toast.LENGTH_SHORT).show()
                                            },
                                            onFailure = { msg ->
                                                Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                                            },
                                        )
                                    } else {
                                        onAppLockChange(appLock.copy(enabled = true))
                                    }
                                },
                            )
                        }

                        InsetRowDivider(startPadding = 14.dp)

                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text("指纹 / 人脸 / 系统锁屏密码", style = MaterialTheme.typography.bodyMedium)
                                Text(
                                    text = if (systemAvailable) "调用系统生物识别与锁屏密码" else "当前设备未设置系统锁屏",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Switch(
                                checked = appLock.useSystemAuth && systemAvailable,
                                enabled = systemAvailable,
                                onCheckedChange = { checked ->
                                    if (!checked && !appLock.hasCustomPin && appLock.enabled) {
                                        Toast.makeText(context, "请先设置应用密码后再关闭系统校验", Toast.LENGTH_SHORT).show()
                                    } else {
                                        onAppLockChange(appLock.copy(useSystemAuth = checked))
                                    }
                                },
                            )
                        }

                        InsetRowDivider(startPadding = 14.dp)

                        SettingsListRow(
                            icon = Icons.Rounded.Key,
                            iconBg = Color(0xFFF59E0B),
                            title = "独立应用密码",
                            value = if (appLock.hasCustomPin) "已设置" else "未设置",
                            onClick = { showPinDialog = true },
                        )
                    }

                    if (appLock.enabled) {
                        GroupedSection(header = "重新锁定策略") {
                            RelockPolicy.entries.forEachIndexed { index, policy ->
                                if (index > 0) InsetRowDivider(startPadding = 14.dp)
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clickable { onAppLockChange(appLock.copy(relockPolicy = policy)) }
                                        .padding(horizontal = 14.dp, vertical = 13.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text(
                                        text = policy.label,
                                        style = MaterialTheme.typography.bodyMedium,
                                        modifier = Modifier.weight(1f),
                                    )
                                    if (appLock.relockPolicy == policy) {
                                        Icon(
                                            imageVector = Icons.Rounded.Check,
                                            contentDescription = "已选中",
                                            tint = MaterialTheme.colorScheme.primary,
                                            modifier = Modifier.size(19.dp),
                                        )
                                    }
                                }
                            }
                        }

                        if (systemAvailable && activity != null) {
                            GroupedCard {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clickable {
                                            launchSystemAuth(
                                                activity = activity,
                                                title = "测试身份校验",
                                                subtitle = "测试指纹、人脸或系统密码",
                                                onSuccess = {
                                                    Toast.makeText(context, "验证通过", Toast.LENGTH_SHORT).show()
                                                },
                                                onFailure = { msg ->
                                                    Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                                                },
                                            )
                                        }
                                        .padding(vertical = 13.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = "立即测试指纹 / 人脸校验",
                                        style = MaterialTheme.typography.bodyMedium,
                                        fontWeight = FontWeight.Medium,
                                        color = MaterialTheme.colorScheme.primary,
                                    )
                                }
                            }
                        }
                    }

                    GroupedSection(
                        header = "账号与登录设备",
                        footer = "修改服务端登录密码，或查看并下线其他已登录的浏览器与移动端设备。",
                    ) {
                        SettingsListRow(
                            icon = Icons.Rounded.Key,
                            iconBg = Color(0xFF5E5CE6),
                            title = "修改登录密码",
                            value = "",
                            onClick = { showPasswordDialog = true },
                        )
                        InsetRowDivider(startPadding = 54.dp)
                        SettingsListRow(
                            icon = Icons.Rounded.Devices,
                            iconBg = Color(0xFF32ADE6),
                            title = "已登录设备管理",
                            value = "查看 / 下线",
                            onClick = { showDevicesSheet = true },
                        )
                    }
                }

                SettingsPage.ServerUpdate -> {
                    ServerUpdatePage(api = api, serverUrl = auth.serverUrl)
                }

                SettingsPage.Update -> {
                    GroupedSection(
                        header = "GitHub Release 在线更新",
                        footer = "版本来源：github.com/ttyob/velin-web-ssh/releases。若新旧安装包签名不同，系统可能会提示先卸载旧版。",
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(16.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    Text(
                                        text = "当前版本 v${BuildConfig.VERSION_NAME}",
                                        style = MaterialTheme.typography.titleSmall,
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                    val latestText = updateInfo?.let { "最新版本 v${it.latestVersion}" }
                                        ?: if (checkingUpdate) "正在检查 GitHub Release…" else "点击下方检查最新版本"
                                    Text(
                                        text = latestText,
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                updateInfo?.let { info ->
                                    Surface(
                                        shape = RoundedCornerShape(50),
                                        color = if (info.hasUpdate) {
                                            MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
                                        } else {
                                            Color(0xFF10B981).copy(alpha = 0.14f)
                                        },
                                    ) {
                                        Text(
                                            text = if (info.hasUpdate) "有新版本" else "已是最新",
                                            style = MaterialTheme.typography.labelSmall,
                                            fontWeight = FontWeight.SemiBold,
                                            color = if (info.hasUpdate) {
                                                MaterialTheme.colorScheme.primary
                                            } else {
                                                Color(0xFF10B981)
                                            },
                                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                                        )
                                    }
                                }
                            }

                            if (checkingUpdate) {
                                LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                            }

                            updateError?.let { errMsg ->
                                Surface(
                                    shape = RoundedCornerShape(10.dp),
                                    color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.6f),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Text(
                                        text = errMsg,
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onErrorContainer,
                                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                                    )
                                }
                            }

                            updateInfo?.let { info ->
                                if (info.apkName != null) {
                                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f))
                                    InfoRow(
                                        label = "安装包",
                                        value = buildString {
                                            append(info.apkName)
                                            val sizeLabel = formatApkSize(info.apkSize)
                                            if (sizeLabel.isNotEmpty()) append(" ($sizeLabel)")
                                        },
                                        mono = true,
                                    )
                                    if (info.publishedAt.isNotBlank()) {
                                        InfoRow(label = "发布时间", value = info.publishedAt, mono = true)
                                    }
                                }

                                if (info.releaseNotes.isNotBlank()) {
                                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f))
                                    Text(
                                        text = "更新说明",
                                        style = MaterialTheme.typography.labelMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                    Text(
                                        text = info.releaseNotes,
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurface,
                                    )
                                }

                                if (downloadingApk) {
                                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                        if (totalApkBytes > 0L) {
                                            val ratio = (downloadedBytes.toFloat() / totalApkBytes.toFloat()).coerceIn(0f, 1f)
                                            LinearProgressIndicator(
                                                progress = { ratio },
                                                modifier = Modifier.fillMaxWidth(),
                                            )
                                            Text(
                                                text = "正在下载… ${(ratio * 100).roundToInt()}% (${formatApkSize(downloadedBytes)} / ${formatApkSize(totalApkBytes)})",
                                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            )
                                        } else {
                                            LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                                            Text(
                                                text = "正在下载… ${formatApkSize(downloadedBytes)}",
                                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            )
                                        }
                                    }
                                }

                                val apkUrl = info.apkUrl
                                val apkName = info.apkName
                                val cachedApk = downloadedApkFile?.takeIf { it.exists() && it.length() > 0L }

                                if (apkUrl != null && apkName != null) {
                                    Button(
                                        enabled = !downloadingApk && !checkingUpdate,
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.fillMaxWidth().height(46.dp),
                                        onClick = {
                                            if (cachedApk != null) {
                                                when (installDownloadedApk(context, cachedApk)) {
                                                    InstallLaunchResult.Started -> Unit
                                                    InstallLaunchResult.NeedsPermission -> Toast.makeText(
                                                        context,
                                                        "请允许安装未知来源应用，授权后返回再点安装",
                                                        Toast.LENGTH_LONG,
                                                    ).show()
                                                    InstallLaunchResult.Failed -> Toast.makeText(
                                                        context,
                                                        "无法启动系统安装程序",
                                                        Toast.LENGTH_SHORT,
                                                    ).show()
                                                }
                                                return@Button
                                            }
                                            scope.launch {
                                                downloadingApk = true
                                                downloadedBytes = 0L
                                                totalApkBytes = info.apkSize
                                                updateError = null
                                                val result = downloadApkUpdate(context, apkUrl, apkName) { done, total ->
                                                    downloadedBytes = done
                                                    if (total > 0L) totalApkBytes = total
                                                }
                                                downloadingApk = false
                                                result.onSuccess { file ->
                                                    downloadedApkFile = file
                                                    when (installDownloadedApk(context, file)) {
                                                        InstallLaunchResult.Started -> Unit
                                                        InstallLaunchResult.NeedsPermission -> Toast.makeText(
                                                            context,
                                                            "请开启“允许安装未知应用”后返回点击安装",
                                                            Toast.LENGTH_LONG,
                                                        ).show()
                                                        InstallLaunchResult.Failed -> Toast.makeText(
                                                            context,
                                                            "无法启动系统安装程序",
                                                            Toast.LENGTH_SHORT,
                                                        ).show()
                                                    }
                                                }.onFailure { err ->
                                                    updateError = err.message ?: "下载安装包失败"
                                                }
                                            }
                                        },
                                    ) {
                                        Text(
                                            text = when {
                                                downloadingApk -> "下载中…"
                                                cachedApk != null -> "立即安装已下载的 APK"
                                                info.hasUpdate -> "下载并安装 v${info.latestVersion}"
                                                else -> "重新下载 v${info.latestVersion} APK"
                                            },
                                            fontWeight = FontWeight.SemiBold,
                                        )
                                    }
                                }
                            }

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                OutlinedButton(
                                    onClick = {
                                        downloadedApkFile = null
                                        runCheckUpdate()
                                    },
                                    enabled = !checkingUpdate && !downloadingApk,
                                    shape = RoundedCornerShape(11.dp),
                                    modifier = Modifier.weight(1f).height(42.dp),
                                ) {
                                    Icon(Icons.Rounded.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(5.dp))
                                    Text("重新检查", style = MaterialTheme.typography.labelLarge)
                                }
                                OutlinedButton(
                                    onClick = {
                                        val target = updateInfo?.htmlUrl ?: GITHUB_RELEASES_PAGE
                                        runCatching {
                                            context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(target)))
                                        }.onFailure {
                                            Toast.makeText(context, "无法打开浏览器", Toast.LENGTH_SHORT).show()
                                        }
                                    },
                                    shape = RoundedCornerShape(11.dp),
                                    modifier = Modifier.weight(1f).height(42.dp),
                                ) {
                                    Icon(Icons.Rounded.OpenInBrowser, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(5.dp))
                                    Text("前往 Releases", style = MaterialTheme.typography.labelLarge)
                                }
                            }
                        }
                    }
                }

                SettingsPage.About -> {
                    GroupedCard {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(20.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(56.dp)
                                    .background(
                                        color = MaterialTheme.colorScheme.primary.copy(alpha = 0.13f),
                                        shape = RoundedCornerShape(16.dp),
                                    ),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    Icons.Rounded.Terminal,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.primary,
                                    modifier = Modifier.size(28.dp),
                                )
                            }
                            Text(
                                text = "Jeex Terminal",
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                text = "版本 v${BuildConfig.VERSION_NAME}",
                                style = MaterialTheme.typography.labelMedium.copy(fontFamily = FontFamily.Monospace),
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    GroupedCard {
                        Column(modifier = Modifier.fillMaxWidth().padding(14.dp)) {
                            InfoRow("当前服务器", auth.serverUrl.ifBlank { "未设置" }, mono = true)
                            HorizontalDivider(
                                modifier = Modifier.padding(vertical = 10.dp),
                                color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f),
                            )
                            InfoRow("服务说明", "会话、终端、AI、反向代理与文件共用现有的 Jeex 服务端接口")
                        }
                    }
                }
            }
        }
    }

    if (showPasswordDialog) {
        ChangePasswordDialog(
            api = api,
            onDismiss = { showPasswordDialog = false },
        )
    }

    if (showDevicesSheet) {
        DevicesSheet(
            api = api,
            onSignedOut = onSignedOut,
            onDismiss = { showDevicesSheet = false },
        )
    }

    if (showPinDialog) {
        AppPinDialog(
            hasExisting = appLock.hasCustomPin,
            onDismiss = { showPinDialog = false },
            onSave = { newPin ->
                val updated = appLock.copy(
                    pinHash = hashAppLockPin(newPin),
                    enabled = true,
                )
                onAppLockChange(updated)
                showPinDialog = false
                Toast.makeText(context, "应用密码已保存", Toast.LENGTH_SHORT).show()
            },
            onClear = {
                val systemOk = canUseSystemAuth(context)
                val updated = appLock.copy(
                    pinHash = "",
                    enabled = if (systemOk && appLock.useSystemAuth) appLock.enabled else false,
                )
                onAppLockChange(updated)
                showPinDialog = false
                Toast.makeText(context, "已清除应用密码", Toast.LENGTH_SHORT).show()
            },
        )
    }
}

@Composable
private fun AppPinDialog(
    hasExisting: Boolean,
    onDismiss: () -> Unit,
    onSave: (String) -> Unit,
    onClear: () -> Unit,
) {
    var pin by remember { mutableStateOf("") }
    var confirm by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }

    AlertDialog(
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(18.dp),
        title = { Text(if (hasExisting) "修改独立应用密码" else "设置独立应用密码") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                OutlinedTextField(
                    value = pin,
                    onValueChange = { pin = it; error = null },
                    label = { Text("输入密码（至少 4 位）") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                    modifier = Modifier.fillMaxWidth(),
                )
                OutlinedTextField(
                    value = confirm,
                    onValueChange = { confirm = it; error = null },
                    label = { Text("再次确认密码") },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                    modifier = Modifier.fillMaxWidth(),
                )
                error?.let {
                    Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.labelSmall)
                }
            }
        },
        confirmButton = {
            TextButton(
                onClick = {
                    val p = pin.trim()
                    when {
                        p.length < 4 -> error = "密码至少需要 4 位"
                        p != confirm.trim() -> error = "两次输入的密码不一致"
                        else -> onSave(p)
                    }
                },
            ) { Text("保存") }
        },
        dismissButton = {
            Row {
                if (hasExisting) {
                    TextButton(onClick = onClear) {
                        Text("清除", color = MaterialTheme.colorScheme.error)
                    }
                }
                TextButton(onClick = onDismiss) { Text("取消") }
            }
        },
    )
}

@Composable
private fun AiNotificationPreferenceRow(
    title: String,
    description: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f).padding(end = 12.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(title, style = MaterialTheme.typography.bodyMedium)
            Text(
                description,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Switch(checked = checked, onCheckedChange = onCheckedChange)
    }
}

@Composable
private fun GroupedSection(
    header: String? = null,
    footer: String? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(Modifier.fillMaxWidth()) {
        if (!header.isNullOrBlank()) {
            Text(
                text = header,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(start = 12.dp, bottom = 6.dp),
            )
        }
        GroupedCard(content = content)
        if (!footer.isNullOrBlank()) {
            Text(
                text = footer,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.8f),
                modifier = Modifier.padding(start = 12.dp, end = 12.dp, top = 6.dp),
            )
        }
    }
}

@Composable
internal fun GroupedCard(
    content: @Composable ColumnScope.() -> Unit,
) {
    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    val hasBg = LocalAppBackground.current.hasImage
    val baseCardColor = if (isLight) {
        MaterialTheme.colorScheme.surfaceContainerLowest
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }
    val cardColor = if (hasBg) baseCardColor.copy(alpha = 0.88f) else baseCardColor
    Surface(
        color = cardColor,
        shape = RoundedCornerShape(14.dp),
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.42f)),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.fillMaxWidth(), content = content)
    }
}

@Composable
private fun SettingsListRow(
    icon: ImageVector,
    iconBg: Color,
    title: String,
    value: String,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(28.dp)
                .background(iconBg, RoundedCornerShape(7.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = Color.White,
                modifier = Modifier.size(17.dp),
            )
        }
        Text(
            text = title,
            style = MaterialTheme.typography.bodyLarge.copy(fontSize = 15.sp),
            modifier = Modifier.weight(1f).padding(start = 12.dp, end = 8.dp),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        if (value.isNotEmpty()) {
            Text(
                text = value,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.width(4.dp))
        }
        Icon(
            imageVector = Icons.Rounded.ChevronRight,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.55f),
            modifier = Modifier.size(19.dp),
        )
    }
}

@Composable
internal fun InsetRowDivider(startPadding: androidx.compose.ui.unit.Dp = 54.dp) {
    HorizontalDivider(
        modifier = Modifier.padding(start = startPadding),
        color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f),
    )
}

@Composable
private fun BatteryOptimizationSection() {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val power = remember(context) { context.getSystemService(PowerManager::class.java) }
    var exempt by remember(context) {
        mutableStateOf(power.isIgnoringBatteryOptimizations(context.packageName))
    }

    DisposableEffect(lifecycleOwner, context) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                exempt = power.isIgnoringBatteryOptimizations(context.packageName)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    GroupedSection(
        header = "电池优化",
        footer = "这里只打开系统设置，不会自动修改 AppOps、网络策略、进程优先级或省电白名单。是否允许后台运行由系统决定。",
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(start = 14.dp, end = 10.dp, top = 6.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text("允许后台运行", style = MaterialTheme.typography.bodyMedium)
                Text(
                    if (exempt) "已允许不受电池优化限制" else "未设置；常驻通知可能被系统中断",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            TextButton(onClick = {
                val request = Intent(
                    if (exempt) Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS
                    else Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                )
                if (!exempt) request.data = Uri.parse("package:${context.packageName}")
                runCatching { context.startActivity(request) }.onFailure {
                    runCatching {
                        context.startActivity(
                            Intent(
                                Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                                Uri.parse("package:${context.packageName}"),
                            ),
                        )
                    }
                }
            }) {
                Text(if (exempt) "查看" else "去设置")
            }
        }
    }
}

@Composable
private fun ThemeModeSegment(
    mode: ThemeMode,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val icon = when (mode) {
        ThemeMode.System -> Icons.Rounded.BrightnessAuto
        ThemeMode.Light -> Icons.Rounded.LightMode
        ThemeMode.Dark -> Icons.Rounded.DarkMode
    }
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(11.dp),
        color = if (selected) {
            MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
        } else {
            MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.5f)
        },
        border = BorderStroke(
            width = 1.dp,
            color = if (selected) {
                MaterialTheme.colorScheme.primary.copy(alpha = 0.4f)
            } else {
                MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.35f)
            },
        ),
        modifier = modifier.height(38.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxSize().padding(horizontal = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(15.dp),
            )
            Spacer(Modifier.width(5.dp))
            Text(
                text = mode.label,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun PaletteCard(
    palette: ThemePalette,
    darkTheme: Boolean,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val preview = remember(palette, darkTheme) { palettePreview(palette, darkTheme) }
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(12.dp),
        color = if (selected) {
            preview.primary.copy(alpha = 0.12f)
        } else {
            MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.42f)
        },
        border = BorderStroke(
            width = if (selected) 1.5.dp else 1.dp,
            color = if (selected) preview.primary else MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f),
        ),
        modifier = modifier,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(9.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(30.dp)
                    .background(preview.background, CircleShape)
                    .border(1.dp, preview.primary.copy(alpha = 0.4f), CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                    Box(Modifier.size(9.dp).background(preview.primary, CircleShape))
                    Box(Modifier.size(9.dp).background(preview.secondary, CircleShape))
                }
            }

            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = palette.label,
                    style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp),
                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                    color = MaterialTheme.colorScheme.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = palette.subtitle,
                    style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.5.sp),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            if (selected) {
                Box(
                    modifier = Modifier.size(18.dp).background(preview.primary, CircleShape),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Rounded.Check,
                        contentDescription = "已选中",
                        tint = Color.White,
                        modifier = Modifier.size(12.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun StepperButton(
    icon: ImageVector,
    contentDescription: String,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    Surface(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(10.dp),
        color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = if (enabled) 0.8f else 0.35f),
        contentColor = if (enabled) {
            MaterialTheme.colorScheme.onSurface
        } else {
            MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.4f)
        },
        modifier = Modifier.size(34.dp),
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(icon, contentDescription = contentDescription, modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
private fun InfoRow(label: String, value: String, mono: Boolean = false) {
    Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.width(84.dp),
        )
        Text(
            text = value,
            style = if (mono) {
                MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace)
            } else {
                MaterialTheme.typography.bodyMedium
            },
            modifier = Modifier.weight(1f),
            maxLines = 3,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
