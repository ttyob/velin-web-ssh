package app.jeex.terminal.feature.home

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Chat
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Hub
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import app.jeex.terminal.feature.ai.AiMonitorState
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.feature.ai.QuickChatScreen
import app.jeex.terminal.feature.ai.AiScreen
import app.jeex.terminal.feature.downloads.DownloadCenterScreen
import app.jeex.terminal.feature.downloads.DownloadRepository
import app.jeex.terminal.feature.ai.AiBinding
import app.jeex.terminal.feature.ai.AiBindingStore
import app.jeex.terminal.feature.ai.AiSessionCreateScreen
import app.jeex.terminal.feature.ai.AiTaskNavigation
import app.jeex.terminal.ui.ErrorBlock
import app.jeex.terminal.ui.LoadingBlock
import kotlinx.coroutines.CancellationException
import app.jeex.terminal.feature.hosts.HostsScreen
import app.jeex.terminal.feature.network.NativeTailnetPeer
import app.jeex.terminal.feature.network.TailnetRuntime
import app.jeex.terminal.feature.network.routeLabel
import app.jeex.terminal.feature.security.AppLockConfig
import app.jeex.terminal.feature.sessions.SessionListScreen
import app.jeex.terminal.feature.settings.SettingsScreen
import app.jeex.terminal.ui.theme.AppBackgroundState
import app.jeex.terminal.ui.theme.LocalAppBackground
import app.jeex.terminal.ui.theme.ThemeMode
import app.jeex.terminal.ui.theme.ThemePalette

private enum class HomeTab(val label: String, val icon: ImageVector) {
    Sessions("会话", Icons.AutoMirrored.Rounded.Chat),
    Ai("AI", Icons.Rounded.AutoAwesome),
    Chat("问答", Icons.Rounded.AutoAwesome),
    Hosts("主机", Icons.Rounded.Dns),
    Downloads("下载", Icons.Rounded.Download),
    Settings("设置", Icons.Rounded.Settings),
}

// Keep standalone chat available for the upcoming AI page merge, but hide its entry.
private val homeNavigationTabs = HomeTab.entries.filter { it != HomeTab.Chat }

@Composable
fun HomeScreen(
    api: JeexApi,
    auth: AuthStore,
    visible: Boolean = true,
    onOpenSession: (SessionRecord) -> Unit,
    onOpenFiles: (String, String, String?, String) -> Unit,
    downloads: DownloadRepository,
    onOpenWebProxy: (String, String) -> Unit,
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
    onAiTaskOpen: () -> Unit = {},
) {
    var selected by rememberSaveable { mutableStateOf(HomeTab.Sessions.name) }
    val tab = homeNavigationTabs.firstOrNull { it.name == selected } ?: HomeTab.Sessions
    val conversation = tab == HomeTab.Ai || tab == HomeTab.Chat
    val visited = remember { mutableStateListOf(tab) }
    val context = LocalContext.current
    var creating by remember { mutableStateOf(false) }
    var createHosts by remember { mutableStateOf<List<Host>?>(null) }
    var createError by remember { mutableStateOf<String?>(null) }
    var createRefresh by remember { mutableStateOf(0) }
    var sessionRefresh by remember { mutableStateOf(0) }
    var openAiSession by remember { mutableStateOf<SessionRecord?>(null) }
    var openAiSessionId by remember { mutableStateOf<String?>(null) }
    // Preload hosts once on entry so tapping '+' opens the host list immediately
    // without flashing a loading screen.
    LaunchedEffect(Unit) {
        if (createHosts == null) {
            runCatching { api.hosts() }.onSuccess { loaded ->
                if (createHosts == null) createHosts = loaded
            }
        }
    }
    LaunchedEffect(creating, createRefresh) {
        if (creating) {
            createError = null
            try {
                createHosts = api.hosts()
            } catch (failure: Exception) {
                if (failure is CancellationException) throw failure
                if (createHosts == null) {
                    createError = failure.message ?: "读取主机失败"
                }
            }
        }
    }
    val monitorRunning by AiMonitorState.running.collectAsState()
    val aiAwaitingCount by AiMonitorState.awaiting.collectAsState()
    val aiRunningCount by AiMonitorState.activeRunning.collectAsState()
    val tailnetState by TailnetRuntime.state.collectAsStateWithLifecycle()
    val tailnetRoute = tailnetState.targetPeer?.takeIf {
        auth.tailnetEnabled && tailnetState.connected && tailnetState.serverId == auth.activeServerId()
    }

    // When the background foreground service is off, lightly poll /api/ai/tasks
    // while the app is visible so tab badges and session switcher states stay live.
    LaunchedEffect(visible, monitorRunning) {
        if (!visible || monitorRunning) return@LaunchedEffect
        while (isActive) {
            runCatching { api.aiTasks() }.onSuccess { list ->
                AiMonitorState.updateStates(list.associate { it.sessionID to it.state })
            }
            delay(8_000L)
        }
    }

    LaunchedEffect(tab) {
        if (tab !in visited) visited.add(tab)
    }

    val pendingAiSession = AiTaskNavigation.pendingSessionId
    LaunchedEffect(pendingAiSession) {
        val pending = AiTaskNavigation.consume() ?: return@LaunchedEffect
        onAiTaskOpen()
        selected = HomeTab.Ai.name
        openAiSessionId = pending
    }

    // The AI conversation is a full-screen surface: system back returns to the
    // session list instead of leaving the app.
    BackHandler(enabled = visible && conversation && !creating) { selected = HomeTab.Sessions.name }
    BackHandler(enabled = creating) { creating = false; sessionRefresh++ }

    val hasBackgroundImage = LocalAppBackground.current.hasImage
    Box(
        Modifier
            .fillMaxSize()
            .background(if (hasBackgroundImage) Color.Transparent else MaterialTheme.colorScheme.background)
            .navigationBarsPadding(),
    ) {
        // Keep every tab clear of the floating bar instead of drawing under it.
        // Visited tabs stay composed with zero measure/layout cost while hidden,
        // avoiding full tree recreation and redundant reloads on tab switch.
        val showTailnetRoute = tailnetRoute != null && !conversation && !creating
        Box(Modifier.fillMaxSize().padding(bottom = if (conversation) 0.dp else if (showTailnetRoute) 122.dp else 84.dp)) {
            visited.forEach { entry ->
                val active = tab == entry && !creating
                Box(
                    Modifier
                        .fillMaxSize()
                        .layout { measurable, constraints ->
                            if (active) {
                                val placeable = measurable.measure(constraints)
                                layout(placeable.width, placeable.height) { placeable.place(0, 0) }
                            } else {
                                layout(0, 0) {}
                            }
                        },
                ) {
                    when (entry) {
                        HomeTab.Sessions -> SessionListScreen(
                            api = api,
                            onOpenSession = onOpenSession,
                            onOpenFiles = { hostId, hostName, sessionId ->
                                onOpenFiles(hostId, hostName, sessionId, "")
                            },
                            onSignedOut = onSignedOut,
                            onCreateAiSession = { creating = true },
                            refreshKey = sessionRefresh,
                            active = visible && active,
                        )

                        HomeTab.Ai -> AiScreen(
                            api = api,
                            active = visible && active,
                            onOpenTerminal = onOpenSession,
                            onOpenFiles = { hostId, hostName, sessionId, initialPath ->
                                onOpenFiles(hostId, hostName, sessionId, initialPath)
                            },
                            onBack = { selected = HomeTab.Sessions.name },
                            openSession = openAiSession,
                            openSessionId = openAiSessionId,
                            onOpenSessionConsumed = { openAiSessionId = null; openAiSession = null },
                            onCreateSession = { creating = true },
                        )

                        HomeTab.Chat -> QuickChatScreen(
                            api = api,
                            active = visible && active,
                            onBack = { selected = HomeTab.Sessions.name },
                        )

                        HomeTab.Downloads -> DownloadCenterScreen(
                            repository = downloads,
                            visible = visible && active,
                        )

                        HomeTab.Hosts -> HostsScreen(
                            api = api,
                            active = visible && active,
                            onOpenSession = onOpenSession,
                            onOpenFiles = { hostId, hostName, sessionId ->
                                onOpenFiles(hostId, hostName, sessionId, "")
                            },
                            onOpenWebProxy = onOpenWebProxy,
                        )

                        HomeTab.Settings -> SettingsScreen(
                            api = api,
                            auth = auth,
                            onSignedOut = onSignedOut,
                            onServerSwitched = onServerSwitched,
                            themeMode = themeMode,
                            onThemeModeChange = onThemeModeChange,
                            themePalette = themePalette,
                            onThemePaletteChange = onThemePaletteChange,
                            appBackground = appBackground,
                            onAppBackgroundChange = onAppBackgroundChange,
                            appLock = appLock,
                            onAppLockChange = onAppLockChange,
                        )
                    }
                }
            }
        }

        if (!conversation && !creating) {
            if (tailnetRoute != null) {
                TailnetRouteBar(
                    peer = tailnetRoute,
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .padding(horizontal = 20.dp, vertical = 80.dp)
                        .fillMaxWidth(),
                )
            }
            FloatingTabBar(
                tab = tab,
                aiAwaitingCount = aiAwaitingCount,
                aiRunningCount = aiRunningCount,
                onSelect = { selected = it.name },
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(horizontal = 20.dp, vertical = 10.dp),
            )
        }
        if (creating) {
            Box(
                Modifier
                    .fillMaxSize()
                    .background(if (hasBackgroundImage) Color.Transparent else MaterialTheme.colorScheme.background),
            ) {
                when {
                    createError != null -> ErrorBlock(createError.orEmpty()) { createRefresh++ }
                    createHosts == null -> LoadingBlock("正在读取主机")
                    else -> AiSessionCreateScreen(
                        api = api,
                        hosts = createHosts.orEmpty(),
                        onBack = { creating = false; sessionRefresh++ },
                        onOpenTerminal = { session -> creating = false; sessionRefresh++; onOpenSession(session) },
                        onCreated = { session, host, info ->
                            val now = System.currentTimeMillis()
                            AiBindingStore(context, api.json, api.auth).upsert(AiBinding(
                                sessionId = session.id, hostId = host.id,
                                hostName = host.name.ifBlank { host.address }, title = session.name,
                                cli = info.cli, label = info.label, directory = info.directory,
                                boundAt = now, lastUsedAt = now, favorite = false,
                            ))
                            openAiSession = session
                            sessionRefresh++
                            creating = false
                            selected = HomeTab.Ai.name
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun TailnetRouteBar(peer: NativeTailnetPeer, modifier: Modifier = Modifier) {
    val color = when (peer.route) {
        "direct" -> Color(0xFF1F9D68)
        "derp" -> Color(0xFFD99124)
        "peer-relay" -> Color(0xFF4F7FD8)
        "offline" -> MaterialTheme.colorScheme.error
        else -> MaterialTheme.colorScheme.primary
    }
    val detail = peer.directAddress.ifBlank { peer.ips.firstOrNull().orEmpty() }
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(50),
        color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.96f),
        border = BorderStroke(1.dp, color.copy(alpha = 0.35f)),
        shadowElevation = 3.dp,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 11.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(Icons.Rounded.Hub, contentDescription = null, tint = color, modifier = Modifier.size(14.dp))
            Text(
                text = listOf("Tailscale", peer.routeLabel(), detail)
                    .filter { it.isNotBlank() }
                    .joinToString(" · "),
                color = MaterialTheme.colorScheme.onSurface,
                fontSize = 12.sp,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        }
    }
}

@Composable
private fun FloatingTabBar(
    tab: HomeTab,
    aiAwaitingCount: Int = 0,
    aiRunningCount: Int = 0,
    onSelect: (HomeTab) -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(28.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
        contentColor = MaterialTheme.colorScheme.onSurface,
        tonalElevation = 3.dp,
        shadowElevation = 16.dp,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f)),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().height(64.dp).padding(horizontal = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            homeNavigationTabs.forEach { entry ->
                val selected = tab == entry
                Surface(
                    onClick = { onSelect(entry) },
                    shape = RoundedCornerShape(50),
                    color = if (selected) {
                        MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)
                    } else {
                        Color.Transparent
                    },
                    modifier = Modifier.weight(1f).padding(horizontal = 2.dp),
                ) {
                    // Icon and label share one pill so the selected state never
                    // drops the text, and the pair is centred as a block.
                    Row(
                        modifier = Modifier.fillMaxWidth().height(48.dp),
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box {
                            Icon(
                                entry.icon,
                                contentDescription = entry.label,
                                tint = if (selected) {
                                    MaterialTheme.colorScheme.primary
                                } else {
                                    MaterialTheme.colorScheme.onSurfaceVariant
                                },
                                modifier = Modifier.size(19.dp),
                            )
                            if (entry == HomeTab.Ai && (aiAwaitingCount > 0 || aiRunningCount > 0)) {
                                if (aiAwaitingCount > 0) {
                                    Box(
                                        contentAlignment = Alignment.Center,
                                        modifier = Modifier
                                            .align(Alignment.TopEnd)
                                            .size(14.dp)
                                            .background(MaterialTheme.colorScheme.error, CircleShape),
                                    ) {
                                        Text(
                                            text = if (aiAwaitingCount > 9) "9+" else aiAwaitingCount.toString(),
                                            color = MaterialTheme.colorScheme.onError,
                                            fontSize = 8.5.sp,
                                            lineHeight = 9.sp,
                                        )
                                    }
                                } else {
                                    Box(
                                        modifier = Modifier
                                            .align(Alignment.TopEnd)
                                            .size(7.dp)
                                            .background(MaterialTheme.colorScheme.primary, CircleShape),
                                    )
                                }
                            }
                        }
                        Spacer(Modifier.width(6.dp))
                        Text(
                            entry.label,
                            style = MaterialTheme.typography.labelLarge,
                            color = if (selected) {
                                MaterialTheme.colorScheme.primary
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}
