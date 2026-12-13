package app.jeex.terminal.feature.background

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.feature.ai.AiTaskMonitorService
import app.jeex.terminal.feature.settings.GroupedCard

@Composable
fun ResidentSettingsSection(auth: AuthStore, onMonitorEnabled: () -> Unit) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current
    val root by RootResidentManager.state.collectAsState()
    val power = remember { context.getSystemService(PowerManager::class.java) }
    var enabled by remember { mutableStateOf(ResidentConfig.enabled(context)) }
    var rootWanted by remember { mutableStateOf(ResidentConfig.rootWanted(context)) }
    var exempt by remember { mutableStateOf(power.isIgnoringBatteryOptimizations(context.packageName)) }

    fun enable() {
        ResidentConfig.setEnabled(context, true)
        enabled = true
        if (auth.aiMonitorEnabled) AiTaskMonitorService.reconfigure(context) else AiTaskMonitorService.start(context)
        onMonitorEnabled()
    }

    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) enable()
        else Toast.makeText(context, "允许通知后才能开启后台常驻", Toast.LENGTH_SHORT).show()
    }

    LaunchedEffect(Unit) { RootResidentManager.detect() }
    LaunchedEffect(root.active) { exempt = power.isIgnoringBatteryOptimizations(context.packageName) }
    DisposableEffect(lifecycle) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) exempt = power.isIgnoringBatteryOptimizations(context.packageName)
        }
        lifecycle.lifecycle.addObserver(observer)
        onDispose { lifecycle.lifecycle.removeObserver(observer) }
    }

    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text("后台常驻", style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 12.dp))
        GroupedCard {
            ResidentToggle(
                "持续后台运行", "保持前台服务，不再因闲置 30 分钟自动停止",
                checked = enabled,
                onChange = { next ->
                    if (next) {
                        if (Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                            permission.launch(Manifest.permission.POST_NOTIFICATIONS)
                        } else enable()
                    } else {
                        ResidentConfig.setEnabled(context, false)
                        enabled = false
                        RootResidentManager.reconcile(context)
                        AiTaskMonitorService.reconfigure(context)
                    }
                },
            )
            HorizontalDivider(Modifier.padding(start = 14.dp))
            ResidentToggle(
                "Root 守护", root.message,
                checked = rootWanted && root.hasSu != false,
                available = enabled && root.hasSu != false && !root.checking,
                onChange = { next ->
                    rootWanted = next
                    ResidentConfig.setRootWanted(context, next)
                    RootResidentManager.reconcile(context)
                },
            )
            Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Text(
                    when {
                        root.checking -> "正在验证 Root 权限…"
                        root.active -> "当前模式：Root 守护"
                        enabled && auth.aiMonitorEnabled -> "当前模式：普通常驻"
                        else -> "常驻未运行"
                    },
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.weight(1f).padding(start = 4.dp),
                )
                TextButton(onClick = {
                    if (enabled && rootWanted && root.hasSu == true && auth.aiMonitorEnabled) RootResidentManager.reconcile(context)
                    else RootResidentManager.detect()
                }, enabled = !root.checking) {
                    Text(if (enabled && rootWanted && root.hasSu == true && !root.active) "授权并重试" else "重新检测")
                }
            }
            HorizontalDivider(Modifier.padding(start = 14.dp))
            Row(Modifier.fillMaxWidth().padding(start = 14.dp, end = 10.dp, top = 4.dp, bottom = 4.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("电池优化", style = MaterialTheme.typography.bodyMedium)
                    Text(if (exempt) "已允许不受电池优化限制" else "建议允许后台运行与自启动",
                        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                TextButton(onClick = {
                    val request = Intent(if (exempt) Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS else Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS)
                    if (!exempt) request.data = Uri.parse("package:${context.packageName}")
                    runCatching { context.startActivity(request) }.onFailure {
                        runCatching { context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:${context.packageName}"))) }
                    }
                }) { Text(if (exempt) "查看" else "去设置") }
            }
        }
        Text(
            "Root 授权成功后自动启用守护，服务退出后恢复后台服务，并定期重放本应用的 App Standby、后台网络和 WakeLock 策略；网络心跳超时且存在默认路由时会要求服务主动重连。无 Root 或拒绝授权时使用普通常驻。保持后台连接时，应用在后台会持有受超时约束的 CPU/Wi-Fi 锁以接收 AI 提醒，耗电会增加；回到前台或关闭监控即释放。关闭监控会恢复本应用改动过的 Root 策略。",
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 12.dp),
        )
    }
}

@Composable
private fun ResidentToggle(title: String, description: String, checked: Boolean, available: Boolean = true, onChange: (Boolean) -> Unit) {
    Row(Modifier.fillMaxWidth().padding(14.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f).padding(end = 8.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(title, style = MaterialTheme.typography.bodyMedium)
            Text(description, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Switch(checked = checked, enabled = available, onCheckedChange = onChange)
    }
}
