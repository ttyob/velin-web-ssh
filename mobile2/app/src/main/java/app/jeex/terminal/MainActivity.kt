package app.jeex.terminal

import android.content.res.Configuration
import androidx.compose.runtime.SideEffect
import app.jeex.terminal.feature.pip.SessionPictureInPicture
import app.jeex.terminal.feature.pip.LocalSessionPictureInPicture
import android.graphics.Color
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.view.Window
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.core.view.WindowCompat
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.feature.ai.AiMonitorState
import app.jeex.terminal.feature.ai.AiTaskMonitorService
import app.jeex.terminal.feature.ai.AiMonitorProcessBridge
import app.jeex.terminal.feature.ai.AiTaskNavigation
import app.jeex.terminal.feature.ai.AppVisibility
import app.jeex.terminal.feature.files.FilesScreen
import app.jeex.terminal.feature.files.RemoteEditorScreen
import app.jeex.terminal.feature.home.HomeScreen
import app.jeex.terminal.feature.login.LoginScreen
import app.jeex.terminal.feature.network.TailnetRuntime
import app.jeex.terminal.feature.network.TailnetStartupGate
import app.jeex.terminal.feature.proxy.WebProxyBrowserScreen
import app.jeex.terminal.feature.security.AppLockConfig
import app.jeex.terminal.feature.security.AppLockOverlay
import app.jeex.terminal.feature.security.loadAppLockConfig
import app.jeex.terminal.feature.security.saveAppLockConfig
import app.jeex.terminal.feature.terminal.TerminalScreen
import app.jeex.terminal.ui.theme.AppBackgroundLayer
import app.jeex.terminal.ui.theme.AppBackgroundState
import app.jeex.terminal.ui.theme.JeexTheme
import app.jeex.terminal.ui.theme.LocalAppBackground
import app.jeex.terminal.ui.theme.ThemeMode
import app.jeex.terminal.ui.theme.ThemePalette
import app.jeex.terminal.ui.theme.loadAppBackground
import app.jeex.terminal.ui.theme.loadThemeMode
import app.jeex.terminal.ui.theme.loadThemePalette
import app.jeex.terminal.ui.theme.saveThemeMode
import app.jeex.terminal.ui.theme.saveThemePalette
import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString

class MainActivity : FragmentActivity() {
    private lateinit var sessionPip: SessionPictureInPicture

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        sessionPip = SessionPictureInPicture(this)
        handleAiIntent(intent)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.auto(Color.TRANSPARENT, Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.auto(Color.TRANSPARENT, Color.TRANSPARENT),
        )
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            // Transparent system bars should show the app background instead of
            // a platform scrim that reads as a dark band under the tab bar.
            window.isNavigationBarContrastEnforced = false
            window.isStatusBarContrastEnforced = false
        }
        val container = (application as JeexApplication).container
        setContent {
            val context = LocalContext.current
            val lifecycleOwner = LocalLifecycleOwner.current
            var themeMode by remember { mutableStateOf(loadThemeMode(context)) }
            var themePalette by remember { mutableStateOf(loadThemePalette(context)) }
            var appBackground by remember { mutableStateOf(loadAppBackground(context)) }
            var appLock by remember { mutableStateOf(loadAppLockConfig(context)) }
            var locked by remember { mutableStateOf(appLock.enabled) }
            var backgroundedAt by remember { mutableLongStateOf(0L) }

            DisposableEffect(lifecycleOwner, appLock) {
                val observer = LifecycleEventObserver { _, event ->
                    when (event) {
                        Lifecycle.Event.ON_STOP -> {
                            backgroundedAt = System.currentTimeMillis()
                        }
                        Lifecycle.Event.ON_START -> {
                            val timeout = appLock.relockPolicy.timeoutMs
                            if (appLock.enabled && timeout >= 0L && backgroundedAt > 0L) {
                                val elapsed = System.currentTimeMillis() - backgroundedAt
                                if (elapsed >= timeout) {
                                    locked = true
                                }
                            }
                            backgroundedAt = 0L
                        }
                        else -> Unit
                    }
                }
                lifecycleOwner.lifecycle.addObserver(observer)
                onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
            }

            SideEffect { sessionPip.setUnlocked(!locked || !appLock.enabled) }

            val systemDark = isSystemInDarkTheme()
            val dark = when (themeMode) {
                ThemeMode.Light -> false
                ThemeMode.Dark -> true
                ThemeMode.System -> systemDark
            }
            JeexTheme(darkTheme = dark, palette = themePalette) {
                CompositionLocalProvider(
                    LocalAppBackground provides appBackground,
                    LocalSessionPictureInPicture provides sessionPip,
                ) {
                    Box(Modifier.fillMaxSize()) {
                        AppBackgroundLayer(state = appBackground)
                        JeexApp(
                            container = container,
                            window = window,
                            dark = dark,
                            themeMode = themeMode,
                            onThemeModeChange = { mode ->
                                themeMode = mode
                                saveThemeMode(context, mode)
                            },
                            themePalette = themePalette,
                            onThemePaletteChange = { palette ->
                                themePalette = palette
                                saveThemePalette(context, palette)
                            },
                            appBackground = appBackground,
                            onAppBackgroundChange = { next -> appBackground = next },
                            appLock = appLock,
                            onAppLockChange = { next ->
                                appLock = next
                                saveAppLockConfig(context, next)
                                if (!next.enabled) locked = false
                            },
                        )
                        if (locked && appLock.enabled) {
                            AppLockOverlay(
                                activity = this@MainActivity,
                                config = appLock,
                                onUnlocked = { locked = false },
                            )
                        }
                    }
                }
            }
        }
    }

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        // Keep the platform auto-enter policy, but also request PiP explicitly.
        // Several OEM implementations ignore setAutoEnterEnabled on Android 12+
        // even though enterPictureInPictureMode() remains supported.
        sessionPip.enter(automatic = true)
    }

    override fun onPictureInPictureModeChanged(isInPictureInPictureMode: Boolean, newConfig: Configuration) {
        super.onPictureInPictureModeChanged(isInPictureInPictureMode, newConfig)
        sessionPip.onModeChanged(isInPictureInPictureMode)
    }

    override fun onDestroy() {
        AiMonitorProcessBridge.release(this)
        sessionPip.dispose()
        super.onDestroy()
    }

    override fun onStart() {
        super.onStart()
        AppVisibility.foreground = true
        val app = application as JeexApplication
        if (app.container.authStore.aiMonitorEnabled) AiMonitorProcessBridge.ensureBound(this)
        TailnetRuntime.ensureStarted(this)
        AiMonitorProcessBridge.setForeground(true)
    }

    override fun onStop() {
        AppVisibility.foreground = false
        AiMonitorProcessBridge.setForeground(false)
        super.onStop()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleAiIntent(intent)
    }

    private fun handleAiIntent(intent: Intent?) {
        val sessionId = intent?.getStringExtra(AiTaskNavigation.EXTRA_SESSION) ?: return
        AiTaskNavigation.request(sessionId)
        intent.removeExtra(AiTaskNavigation.EXTRA_SESSION)
    }
}

@Serializable
private sealed interface Route {
    @Serializable
    data object Home : Route

    @Serializable
    data class Terminal(val session: SessionRecord) : Route

    @Serializable
    data class Files(
        val hostId: String,
        val hostName: String,
        val sessionId: String?,
        val initialPath: String = "",
    ) : Route

    @Serializable
    data class Editor(
        val hostId: String,
        val hostName: String,
        val sessionId: String?,
        val path: String,
    ) : Route

    @Serializable
    data class WebProxy(
        val title: String,
        val url: String,
    ) : Route
}

@Serializable
private data class SavedRouteStack(val routes: List<Route> = emptyList())

@Composable
private fun JeexApp(
    container: AppContainer,
    window: Window,
    dark: Boolean,
    themeMode: ThemeMode,
    onThemeModeChange: (ThemeMode) -> Unit,
    themePalette: ThemePalette,
    onThemePaletteChange: (ThemePalette) -> Unit,
    appBackground: AppBackgroundState,
    onAppBackgroundChange: (AppBackgroundState) -> Unit,
    appLock: AppLockConfig,
    onAppLockChange: (AppLockConfig) -> Unit,
) {
    var signedIn by remember { mutableStateOf(container.authStore.loggedIn) }
    var workspaceEpoch by remember { mutableIntStateOf(0) }
    // Deliberately not saveable: a new UI process must verify the private
    // connection again before restoring any terminal or conversation route.
    var waitingForTailnet by remember {
        mutableStateOf(container.authStore.tailnetEnabled && container.authStore.serverUrl.isNotBlank())
    }
    val stackSaver = remember(container.api.json) {
        Saver<SnapshotStateList<Route>, String>(
            save = { stack ->
                if (stack.isEmpty()) null else container.api.json.encodeToString(
                    SavedRouteStack.serializer(),
                    SavedRouteStack(stack.toList()),
                )
            },
            restore = { raw ->
                runCatching {
                    container.api.json.decodeFromString(SavedRouteStack.serializer(), raw).routes
                }.getOrDefault(emptyList()).let { routes -> mutableStateListOf<Route>().apply { addAll(routes) } }
            },
        )
    }
    val stack = rememberSaveable(saver = stackSaver) { mutableStateListOf<Route>() }
    val route = stack.lastOrNull() ?: Route.Home
    val appContext = LocalContext.current

    // The terminal paints its own dark chrome, so system bar icons must stay
    // light there even when the rest of the app follows the light theme.
    val darkChrome = route is Route.Terminal && !waitingForTailnet
    LaunchedEffect(dark, darkChrome) {
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        val lightBars = !dark && !darkChrome
        controller.isAppearanceLightStatusBars = lightBars
        controller.isAppearanceLightNavigationBars = lightBars
    }

    if (waitingForTailnet) {
        key(workspaceEpoch) {
            TailnetStartupGate(
                api = container.api,
                auth = container.authStore,
                onReady = { waitingForTailnet = false },
                onSelectServer = { profile ->
                    val selected = container.authStore.switchToServer(profile.id)
                    if (selected != null) {
                        container.api.reloadAuthState()
                        stack.clear()
                        AiTaskNavigation.consume()
                        AiMonitorState.clearStates()
                        AiMonitorProcessBridge.syncAuth(appContext)
                        workspaceEpoch++
                        signedIn = container.authStore.loggedIn
                        waitingForTailnet = selected.tailnet.enabled
                        if (!selected.tailnet.enabled) TailnetRuntime.disconnect(appContext)
                    }
                },
            )
        }
        return
    }

    if (!signedIn) {
        LoginScreen(
            api = container.api,
            auth = container.authStore,
            sessionKey = "${container.authStore.activeServerId()}|$workspaceEpoch",
            onSignedIn = {
                workspaceEpoch++
                signedIn = true
                if (container.authStore.aiMonitorEnabled) {
                    AiTaskMonitorService.start(appContext)
                }
            },
        )
        return
    }

    fun popTo(listSize: Int) {
        while (stack.size > listSize) {
            stack.removeAt(stack.size - 1)
        }
    }

    // The foreground service can be killed together with the task by some ROMs.
    // Recreate it when the app process comes back instead of losing the user's
    // opt-in just because the in-memory monitor state was reset.
    LaunchedEffect(signedIn, workspaceEpoch) {
        if (signedIn && container.authStore.aiMonitorEnabled) {
            AiTaskMonitorService.start(appContext)
        }
    }

    val homeVisible = route is Route.Home

    Box(Modifier.fillMaxSize()) {
        Box(
            Modifier
                .fillMaxSize()
                .layout { measurable, constraints ->
                    if (homeVisible) {
                        val placeable = measurable.measure(constraints)
                        layout(placeable.width, placeable.height) { placeable.place(0, 0) }
                    } else {
                        layout(0, 0) {}
                    }
                },
        ) {
            key(workspaceEpoch) {
                HomeScreen(
                    api = container.api,
                    auth = container.authStore,
                    visible = homeVisible,
                    onOpenSession = { session -> stack.add(Route.Terminal(session)) },
                    downloads = container.downloads,
                    onOpenFiles = { hostId, hostName, sessionId, initialPath ->
                        stack.add(
                            Route.Files(
                                hostId = hostId,
                                hostName = hostName,
                                sessionId = sessionId,
                                initialPath = initialPath,
                            ),
                        )
                    },
                    onOpenWebProxy = { title, url ->
                        stack.add(Route.WebProxy(title = title, url = url))
                    },
                    onSignedOut = {
                        AiTaskMonitorService.stop(appContext)
                        AiMonitorState.updateStates(emptyMap())
                        stack.clear()
                        workspaceEpoch++
                        signedIn = false
                    },
                    onServerSwitched = { needsLogin ->
                        AiTaskMonitorService.stop(appContext)
                        AiMonitorState.updateStates(emptyMap())
                        stack.clear()
                        workspaceEpoch++
                        if (needsLogin) {
                            signedIn = false
                        } else {
                            signedIn = true
                            if (container.authStore.aiMonitorEnabled) {
                                AiTaskMonitorService.start(appContext)
                            }
                        }
                    },
                    themeMode = themeMode,
                    onThemeModeChange = onThemeModeChange,
                    themePalette = themePalette,
                    onThemePaletteChange = onThemePaletteChange,
                    appBackground = appBackground,
                    onAppBackgroundChange = onAppBackgroundChange,
                    appLock = appLock,
                    onAppLockChange = onAppLockChange,
                    onAiTaskOpen = { stack.clear() },
                )
            }
        }

        when (route) {
            is Route.Home -> Unit

            is Route.Terminal -> TerminalScreen(
                api = container.api,
                session = (route as Route.Terminal).session,
                onBack = { popTo(stack.size - 1) },
                onSwitchSession = { next ->
                    if (stack.isNotEmpty()) {
                        stack[stack.lastIndex] = Route.Terminal(next)
                    }
                },
                onOpenFiles = {
                    val current = (route as Route.Terminal).session
                    stack.add(
                        Route.Files(
                            hostId = current.hostId,
                            hostName = current.name.ifBlank { current.hostId },
                            sessionId = current.id,
                        ),
                    )
                },
            )

            is Route.Files -> {
                BackHandler { popTo(stack.size - 1) }
                val current = route as Route.Files
                FilesScreen(
                    api = container.api,
                    hostId = current.hostId,
                    hostName = current.hostName,
                    sessionId = current.sessionId,
                    initialPath = current.initialPath,
                    onBack = { popTo(stack.size - 1) },
                    onOpenEditor = { path ->
                        stack.add(
                            Route.Editor(
                                hostId = current.hostId,
                                hostName = current.hostName,
                                sessionId = current.sessionId,
                                path = path,
                            ),
                        )
                    },
                )
            }

            is Route.Editor -> {
                BackHandler { popTo(stack.size - 1) }
                val current = route as Route.Editor
                RemoteEditorScreen(
                    api = container.api,
                    hostId = current.hostId,
                    hostName = current.hostName,
                    sessionId = current.sessionId,
                    path = current.path,
                    onBack = { popTo(stack.size - 1) },
                )
            }

            is Route.WebProxy -> {
                val current = route as Route.WebProxy
                WebProxyBrowserScreen(
                    api = container.api,
                    title = current.title,
                    url = current.url,
                    onBack = { popTo(stack.size - 1) },
                )
            }
        }
    }
}
