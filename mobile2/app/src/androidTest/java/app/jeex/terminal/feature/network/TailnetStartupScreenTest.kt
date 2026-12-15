package app.jeex.terminal.feature.network

import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.jeex.terminal.core.net.ServerProfile
import app.jeex.terminal.core.net.TailnetProfile
import app.jeex.terminal.ui.theme.JeexTheme
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class TailnetStartupScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val current = ServerProfile("tailnet", "家里的服务器", "http://home.example.ts.net:8377", tailnet = TailnetProfile(enabled = true))
    private val direct = ServerProfile("direct", "公司直连", "https://office.example.com")

    private fun show(
        state: TailnetStartupState,
        dark: Boolean = false,
        retry: () -> Unit = {},
        select: (ServerProfile) -> Unit = {},
        authorize: () -> Unit = {},
    ) {
        compose.setContent {
            JeexTheme(darkTheme = dark) {
                TailnetStartupScreen(current.displayName(), current.displayAddress(), current.id,
                    listOf(current, direct), state, retry, select, authorize)
            }
        }
    }

    @Test fun canSwitchServersWhileInitializationIsPending() {
        var selected: ServerProfile? = null
        show(TailnetStartupState(), select = { selected = it })
        compose.onNodeWithText("正在恢复连接").assertExists()
        compose.onNodeWithText("重新连接").assertDoesNotExist()
        screenshot("loading-light")
        compose.onNodeWithText("切换服务器").performClick()
        compose.onNodeWithText("公司直连").performClick()
        assertEquals(direct, selected)
    }

    @Test fun failedConnectionOffersRetryAndServerSwitch() {
        var retries = 0
        show(TailnetStartupState(TailnetStartupStage.Failed, error = "私网连接超时，请检查手机网络后重试"), dark = true, retry = { retries++ })
        compose.onNodeWithText("连接暂时未能完成").assertExists()
        compose.onNodeWithText("切换服务器").assertExists()
        screenshot("failure-dark")
        compose.onNodeWithText("重新连接").performClick()
        assertEquals(1, retries)
    }

    @Test fun authorizationRemainsInsideConnectionScreen() {
        var authorizations = 0
        show(TailnetStartupState(TailnetStartupStage.Authorizing, authUrl = "https://login.tailscale.com/a/test"),
            authorize = { authorizations++ })
        compose.onNodeWithText("等待 Tailscale 授权").assertExists()
        compose.onNodeWithText("打开 Tailscale 授权").performClick()
        assertEquals(1, authorizations)
    }

    @Test fun serverVerificationShowsItsOwnProgress() {
        show(TailnetStartupState(TailnetStartupStage.CheckingServer), dark = true)
        compose.onNodeWithText("私网已连接，正在确认服务器可用…").assertExists()
        screenshot("checking-dark")
    }

    private fun screenshot(name: String) {
        val file = File(InstrumentationRegistry.getInstrumentation().targetContext.cacheDir, "tailnet-startup-$name.png")
        file.outputStream().use { compose.onRoot().captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it) }
    }
}
