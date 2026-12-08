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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Chat
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.unit.dp
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.feature.ai.AiScreen
import app.jeex.terminal.feature.hosts.HostsScreen
import app.jeex.terminal.feature.sessions.SessionListScreen
import app.jeex.terminal.feature.settings.SettingsScreen
import app.jeex.terminal.ui.theme.ThemeMode

private enum class HomeTab(val label: String, val icon: ImageVector) {
    Sessions("会话", Icons.Rounded.Chat),
    Ai("AI", Icons.Rounded.AutoAwesome),
    Hosts("主机", Icons.Rounded.Dns),
    Settings("设置", Icons.Rounded.Settings),
}

@Composable
fun HomeScreen(
    api: JeexApi,
    auth: AuthStore,
    visible: Boolean = true,
    onOpenSession: (SessionRecord) -> Unit,
    onOpenFiles: (String, String, String?) -> Unit,
    onSignedOut: () -> Unit,
    themeMode: ThemeMode,
    onThemeModeChange: (ThemeMode) -> Unit,
) {
    var selected by rememberSaveable { mutableStateOf(HomeTab.Sessions.name) }
    val tab = HomeTab.entries.firstOrNull { it.name == selected } ?: HomeTab.Sessions
    val conversation = tab == HomeTab.Ai
    val visited = remember { mutableStateListOf(tab) }
    LaunchedEffect(tab) {
        if (tab !in visited) visited.add(tab)
    }

    // The AI conversation is a full-screen surface: system back returns to the
    // session list instead of leaving the app.
    BackHandler(enabled = visible && conversation) { selected = HomeTab.Sessions.name }

    Box(
        Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .navigationBarsPadding(),
    ) {
        // Keep every tab clear of the floating bar instead of drawing under it.
        // Visited tabs stay composed with zero measure/layout cost while hidden,
        // avoiding full tree recreation and redundant reloads on tab switch.
        Box(Modifier.fillMaxSize().padding(bottom = if (conversation) 0.dp else 84.dp)) {
            visited.forEach { entry ->
                val active = tab == entry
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
                            onOpenFiles = onOpenFiles,
                            onSignedOut = onSignedOut,
                        )

                        HomeTab.Ai -> AiScreen(
                            api = api,
                            active = visible && active,
                            onBack = { selected = HomeTab.Sessions.name },
                        )

                        HomeTab.Hosts -> HostsScreen(
                            api = api,
                            onOpenSession = onOpenSession,
                            onOpenFiles = onOpenFiles,
                        )

                        HomeTab.Settings -> SettingsScreen(
                            api = api,
                            auth = auth,
                            onSignedOut = onSignedOut,
                            themeMode = themeMode,
                            onThemeModeChange = onThemeModeChange,
                        )
                    }
                }
            }
        }

        if (!conversation) {
            FloatingTabBar(
                tab = tab,
                onSelect = { selected = it.name },
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(horizontal = 20.dp, vertical = 10.dp),
            )
        }
    }
}

@Composable
private fun FloatingTabBar(
    tab: HomeTab,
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
            HomeTab.entries.forEach { entry ->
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
