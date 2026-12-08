package app.jeex.terminal.feature.security

import android.content.Context
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Fingerprint
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import java.security.MessageDigest

private const val PREFS = "jeex_terminal"
private const val KEY_LOCK_ENABLED = "appLockEnabled"
private const val KEY_LOCK_SYSTEM = "appLockUseSystem"
private const val KEY_LOCK_PIN_HASH = "appLockPinHash"
private const val KEY_LOCK_RELOCK = "appLockRelockPolicy"

enum class RelockPolicy(val label: String, val timeoutMs: Long) {
    Immediate("切后台立即锁定", 0L),
    OneMinute("离开超过 1 分钟", 60_000L),
    FiveMinutes("离开超过 5 分钟", 300_000L),
    LaunchOnly("仅启动时验证", -1L),
}

data class AppLockConfig(
    val enabled: Boolean = false,
    val useSystemAuth: Boolean = true,
    val pinHash: String = "",
    val relockPolicy: RelockPolicy = RelockPolicy.OneMinute,
) {
    val hasCustomPin: Boolean get() = pinHash.isNotBlank()
}

fun loadAppLockConfig(context: Context): AppLockConfig {
    val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    val policyRaw = prefs.getString(KEY_LOCK_RELOCK, RelockPolicy.OneMinute.name)
    val policy = RelockPolicy.entries.firstOrNull { it.name == policyRaw } ?: RelockPolicy.OneMinute
    return AppLockConfig(
        enabled = prefs.getBoolean(KEY_LOCK_ENABLED, false),
        useSystemAuth = prefs.getBoolean(KEY_LOCK_SYSTEM, true),
        pinHash = prefs.getString(KEY_LOCK_PIN_HASH, "").orEmpty(),
        relockPolicy = policy,
    )
}

fun saveAppLockConfig(context: Context, config: AppLockConfig) {
    context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
        .putBoolean(KEY_LOCK_ENABLED, config.enabled)
        .putBoolean(KEY_LOCK_SYSTEM, config.useSystemAuth)
        .putString(KEY_LOCK_PIN_HASH, config.pinHash)
        .putString(KEY_LOCK_RELOCK, config.relockPolicy.name)
        .apply()
}

fun hashAppLockPin(pin: String): String {
    val bytes = MessageDigest.getInstance("SHA-256").digest(("jeex_pin_v1:" + pin).toByteArray())
    return bytes.joinToString("") { "%02x".format(it) }
}

fun canUseSystemAuth(context: Context): Boolean {
    val manager = BiometricManager.from(context)
    val authenticators = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
        BiometricManager.Authenticators.BIOMETRIC_STRONG or
            BiometricManager.Authenticators.BIOMETRIC_WEAK or
            BiometricManager.Authenticators.DEVICE_CREDENTIAL
    } else {
        BiometricManager.Authenticators.BIOMETRIC_WEAK or
            BiometricManager.Authenticators.DEVICE_CREDENTIAL
    }
    return manager.canAuthenticate(authenticators) == BiometricManager.BIOMETRIC_SUCCESS
}

fun launchSystemAuth(
    activity: FragmentActivity,
    title: String = "身份验证",
    subtitle: String = "使用指纹、人脸或设备锁屏密码解锁 Jeex Terminal",
    onSuccess: () -> Unit,
    onFailure: (String) -> Unit,
) {
    val executor = ContextCompat.getMainExecutor(activity)
    val prompt = BiometricPrompt(
        activity,
        executor,
        object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                onSuccess()
            }

            override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                if (errorCode != BiometricPrompt.ERROR_USER_CANCELED &&
                    errorCode != BiometricPrompt.ERROR_NEGATIVE_BUTTON &&
                    errorCode != BiometricPrompt.ERROR_CANCELED
                ) {
                    onFailure(errString.toString())
                }
            }

            override fun onAuthenticationFailed() {
                onFailure("验证未通过，请重试")
            }
        },
    )

    val infoBuilder = BiometricPrompt.PromptInfo.Builder()
        .setTitle(title)
        .setSubtitle(subtitle)

    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
        infoBuilder.setAllowedAuthenticators(
            BiometricManager.Authenticators.BIOMETRIC_STRONG or
                BiometricManager.Authenticators.BIOMETRIC_WEAK or
                BiometricManager.Authenticators.DEVICE_CREDENTIAL,
        )
    } else {
        @Suppress("DEPRECATION")
        infoBuilder.setDeviceCredentialAllowed(true)
    }

    runCatching {
        prompt.authenticate(infoBuilder.build())
    }.onFailure { err ->
        onFailure(err.message ?: "无法拉起系统身份验证")
    }
}

@Composable
fun AppLockOverlay(
    activity: FragmentActivity,
    config: AppLockConfig,
    onUnlocked: () -> Unit,
) {
    var pinInput by remember { mutableStateOf("") }
    var showPin by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val systemAvailable = remember(activity) { canUseSystemAuth(activity) }
    val allowSystem = config.useSystemAuth && systemAvailable

    // Prevent back button from dismissing lock screen
    BackHandler(enabled = true) {
        activity.moveTaskToBack(true)
    }

    fun triggerSystemPrompt() {
        error = null
        launchSystemAuth(
            activity = activity,
            onSuccess = onUnlocked,
            onFailure = { msg -> error = msg },
        )
    }

    fun submitPin() {
        val candidate = pinInput.trim()
        if (candidate.isEmpty()) {
            error = "请输入应用密码"
            return
        }
        if (hashAppLockPin(candidate) == config.pinHash) {
            error = null
            pinInput = ""
            onUnlocked()
        } else {
            error = "密码错误，请重试"
            pinInput = ""
        }
    }

    LaunchedEffect(allowSystem) {
        if (allowSystem) {
            triggerSystemPrompt()
        }
    }

    val isLight = MaterialTheme.colorScheme.background.luminance() > 0.5f
    val cardColor = if (isLight) {
        MaterialTheme.colorScheme.surfaceContainerLowest
    } else {
        MaterialTheme.colorScheme.surfaceContainerLow
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .imePadding()
            .padding(horizontal = 24.dp),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            modifier = Modifier.widthIn(max = 400.dp).fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Surface(
                shape = RoundedCornerShape(20.dp),
                color = MaterialTheme.colorScheme.primary.copy(alpha = 0.13f),
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.primary.copy(alpha = 0.28f)),
                modifier = Modifier.size(68.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(
                        imageVector = if (allowSystem) Icons.Rounded.Fingerprint else Icons.Rounded.Lock,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.size(34.dp),
                    )
                }
            }

            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = "Jeex Terminal 已锁定",
                    style = MaterialTheme.typography.headlineSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    text = "请完成身份校验后继续使用",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
            }

            Surface(
                shape = RoundedCornerShape(18.dp),
                color = cardColor,
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth().padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    if (allowSystem) {
                        Button(
                            onClick = { triggerSystemPrompt() },
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.fillMaxWidth().height(48.dp),
                        ) {
                            Icon(Icons.Rounded.Fingerprint, contentDescription = null, modifier = Modifier.size(20.dp))
                            Spacer(Modifier.width(8.dp))
                            Text(
                                text = "指纹 / 人脸 / 系统密码解锁",
                                style = MaterialTheme.typography.labelLarge.copy(fontSize = 14.5.sp),
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }

                    if (config.hasCustomPin) {
                        OutlinedTextField(
                            value = pinInput,
                            onValueChange = { pinInput = it; error = null },
                            label = { Text("应用密码") },
                            singleLine = true,
                            shape = RoundedCornerShape(12.dp),
                            visualTransformation = if (showPin) {
                                VisualTransformation.None
                            } else {
                                PasswordVisualTransformation()
                            },
                            trailingIcon = {
                                IconButton(onClick = { showPin = !showPin }) {
                                    Icon(
                                        imageVector = if (showPin) Icons.Rounded.VisibilityOff else Icons.Rounded.Visibility,
                                        contentDescription = null,
                                        modifier = Modifier.size(20.dp),
                                    )
                                }
                            },
                            keyboardOptions = KeyboardOptions(
                                keyboardType = KeyboardType.Password,
                                imeAction = ImeAction.Done,
                            ),
                            keyboardActions = KeyboardActions(onDone = { submitPin() }),
                            modifier = Modifier.fillMaxWidth(),
                        )

                        if (allowSystem) {
                            OutlinedButton(
                                onClick = { submitPin() },
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.fillMaxWidth().height(44.dp),
                            ) {
                                Text("使用应用密码解锁", fontWeight = FontWeight.Medium)
                            }
                        } else {
                            Button(
                                onClick = { submitPin() },
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.fillMaxWidth().height(48.dp),
                            ) {
                                Text("解锁", fontWeight = FontWeight.SemiBold)
                            }
                        }
                    }

                    if (!allowSystem && !config.hasCustomPin) {
                        Text(
                            text = "当前设备未设置系统锁屏密码且未配置应用密码",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textAlign = TextAlign.Center,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        Button(
                            onClick = onUnlocked,
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.fillMaxWidth().height(46.dp),
                        ) {
                            Text("直接进入")
                        }
                    }

                    error?.let { msg ->
                        Text(
                            text = msg,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.error,
                            textAlign = TextAlign.Center,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
        }
    }
}
