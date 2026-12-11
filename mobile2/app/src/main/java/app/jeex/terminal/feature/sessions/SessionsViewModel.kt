package app.jeex.terminal.feature.sessions

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.net.ApiException
import app.jeex.terminal.core.net.JeexApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class SessionsUiState(
    val loading: Boolean = true,
    val refreshing: Boolean = false,
    val error: String? = null,
    val sessions: List<SessionRecord> = emptyList(),
    val hosts: List<Host> = emptyList(),
    val busySessionId: String? = null,
    val creating: Boolean = false,
    val localTerminal: app.jeex.terminal.core.model.LocalTerminalInfo? = null,
    val signedOut: Boolean = false,
)

class SessionsViewModel(private val repository: SessionRepository) : ViewModel() {

    private val _state = MutableStateFlow(SessionsUiState())
    val state: StateFlow<SessionsUiState> = _state.asStateFlow()

    val serverLabel: String get() = repository.serverLabel()

    init {
        refresh(initial = true)
    }

    fun refresh(initial: Boolean = false) {
        viewModelScope.launch {
            _state.update {
                it.copy(loading = initial, refreshing = !initial, error = null)
            }
            try {
                val (sessions, hosts) = repository.load()
                val localTerminal = repository.localInfo()
                _state.update {
                    it.copy(
                        loading = false,
                        refreshing = false,
                        sessions = sessions,
                        hosts = hosts,
                        localTerminal = localTerminal,
                        error = null,
                    )
                }
            } catch (error: ApiException) {
                if (error.status == 401) {
                    _state.update { it.copy(loading = false, refreshing = false, signedOut = true) }
                } else {
                    _state.update {
                        it.copy(loading = false, refreshing = false, error = error.message)
                    }
                }
            } catch (error: Exception) {
                _state.update {
                    it.copy(loading = false, refreshing = false, error = error.message ?: "加载失败")
                }
            }
        }
    }

    fun create(hostId: String, name: String, mode: String, onCreated: (SessionRecord) -> Unit) {
        if (_state.value.creating) return
        viewModelScope.launch {
            _state.update { it.copy(creating = true, error = null) }
            try {
                val created = repository.create(hostId, name, mode)
                _state.update { it.copy(creating = false) }
                refresh()
                onCreated(created)
            } catch (error: ApiException) {
                _state.update { it.copy(creating = false, error = error.message) }
            } catch (error: Exception) {
                _state.update { it.copy(creating = false, error = error.message ?: "创建会话失败") }
            }
        }
    }

    fun rename(id: String, name: String) {
        viewModelScope.launch {
            _state.update { it.copy(busySessionId = id) }
            runCatching { repository.rename(id, name) }
            _state.update { it.copy(busySessionId = null) }
            refresh()
        }
    }

    fun terminate(id: String) {
        viewModelScope.launch {
            _state.update { it.copy(busySessionId = id) }
            val result = runCatching { repository.terminate(id) }
            _state.update { it.copy(busySessionId = null) }
            result.exceptionOrNull()?.let { error ->
                _state.update { it.copy(error = error.message ?: "断开失败") }
            }
            refresh()
        }
    }

    fun logout() {
        viewModelScope.launch {
            runCatching { repository.logout() }
            _state.update { it.copy(signedOut = true) }
        }
    }

    fun signedOutHandled() = _state.update { it.copy(signedOut = false) }

    fun clearError() = _state.update { it.copy(error = null) }

    companion object {
        fun factory(api: JeexApi) = viewModelFactory {
            initializer { SessionsViewModel(SessionRepository(api)) }
        }
    }
}

