package app.jeex.terminal.feature.login

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.AuthStore
import app.jeex.terminal.core.net.JeexApi
import app.jeex.terminal.core.net.ServerProfile
import app.jeex.terminal.feature.network.TailnetRuntime
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class LoginUiState(
    val server: String = "",
    val username: String = "",
    val password: String = "",
    val totp: String = "",
    val busy: Boolean = false,
    val error: String? = null,
    val needsTotp: Boolean = false,
    val signedIn: Boolean = false,
)

class LoginViewModel(
    private val repository: LoginRepository,
    private val api: JeexApi,
    private val auth: AuthStore,
) : ViewModel() {

    private val _state = MutableStateFlow(
        LoginUiState(
            server = repository.savedServer(),
            username = repository.savedUsername(),
        ),
    )
    val state: StateFlow<LoginUiState> = _state.asStateFlow()

    val hasSavedSession: Boolean get() = auth.loggedIn && auth.serverUrl.isNotBlank()

    fun updateServer(value: String) = _state.update { it.copy(server = value, error = null) }
    fun updateUsername(value: String) = _state.update { it.copy(username = value, error = null) }
    fun updatePassword(value: String) = _state.update { it.copy(password = value, error = null) }
    fun updateTotp(value: String) = _state.update { it.copy(totp = value, error = null) }

    fun selectSavedServer(profile: ServerProfile) {
        if (_state.value.busy) return
        auth.switchToServer(profile.id)
        api.reloadAuthState()
        _state.update {
            it.copy(
                server = profile.serverUrl,
                username = profile.username,
                password = "",
                totp = "",
                needsTotp = false,
                error = null,
            )
        }
        if (profile.loggedIn && !auth.tailnetEnabled) {
            resume()
        }
    }

    fun submit() {
        val current = _state.value
        if (current.busy) return
        if (current.server.isBlank()) {
            _state.update { it.copy(error = "请填写服务器地址") }
            return
        }
        if (current.username.isBlank() || current.password.isEmpty()) {
            _state.update { it.copy(error = "请填写用户名和密码") }
            return
        }
        val tailnet = TailnetRuntime.state.value
        if (auth.tailnetEnabled && (!tailnet.connected || tailnet.serverId != auth.activeServerId())) {
            _state.update { it.copy(error = "Tailnet 尚在连接，请等待状态变为已连接") }
            return
        }
        viewModelScope.launch {
            _state.update { it.copy(busy = true, error = null) }
            try {
                repository.login(current.server, current.username, current.password, current.totp)
                _state.update { it.copy(busy = false, signedIn = true, password = "") }
            } catch (error: ApiException) {
                when (error.code) {
                    "totp_required", "invalid_totp" ->
                        _state.update { it.copy(busy = false, needsTotp = true, error = error.message) }
                    "captcha_required" ->
                        _state.update {
                            it.copy(
                                busy = false,
                                error = "该服务器要求图形验证码：请先在网页端登录一次以解除限制，或稍后重试",
                            )
                        }
                    else -> _state.update { it.copy(busy = false, error = error.message) }
                }
            } catch (error: Exception) {
                _state.update { it.copy(busy = false, error = error.message ?: "登录失败") }
            }
        }
    }

    fun resume() {
        if (!hasSavedSession) return
        viewModelScope.launch {
            _state.update { it.copy(busy = true, error = null) }
            try {
                repository.resumeSession()
                auth.loggedIn = true
                _state.update { it.copy(busy = false, signedIn = true) }
            } catch (error: ApiException) {
                auth.clearSession()
                _state.update {
                    it.copy(busy = false, error = if (error.status == 401) null else error.message)
                }
            } catch (error: Exception) {
                _state.update { it.copy(busy = false, error = error.message) }
            }
        }
    }

    fun signedInHandled() = _state.update { it.copy(signedIn = false) }

    companion object {
        fun factory(api: JeexApi, auth: AuthStore) = viewModelFactory {
            initializer { LoginViewModel(LoginRepository(api, auth), api, auth) }
        }
    }
}

