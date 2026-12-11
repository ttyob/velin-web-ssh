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
import kotlinx.coroutines.Job
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal data class SessionsUiState(
    val loading: Boolean = true,
    val refreshing: Boolean = false,
    val error: String? = null,
    val sessions: List<SessionRecord> = emptyList(),
    val hosts: List<Host> = emptyList(),
    val busySessionId: String? = null,
    val creating: Boolean = false,
    val localTerminal: app.jeex.terminal.core.model.LocalTerminalInfo? = null,
    val signedOut: Boolean = false,
    val syncing: Boolean = false,
    val lastSyncedAt: Long = 0L,
    val errorEvent: Int = 0,
)

internal class SessionsViewModel(
    private val repository: SessionRepository,
    private val cache: SessionListCache,
) : ViewModel() {

    private val cached = cache.load()
    private val _state = MutableStateFlow(SessionsUiState(
        loading = cached == null,
        sessions = cached?.sessions.orEmpty(),
        hosts = cached?.hosts.orEmpty(),
        localTerminal = cached?.localTerminal,
        lastSyncedAt = cached?.syncedAt ?: 0L,
    ))
    val state: StateFlow<SessionsUiState> = _state.asStateFlow()
    private var refreshJob: Job? = null
    private var lastRefreshAttemptAt = 0L

    val serverLabel: String get() = repository.serverLabel()

    init {
        refresh(initial = cached?.sessions.isNullOrEmpty(), silent = !cached?.sessions.isNullOrEmpty())
    }

    fun refresh(initial: Boolean = false, silent: Boolean = false) {
        if (refreshJob?.isActive == true) return
        lastRefreshAttemptAt = System.currentTimeMillis()
        refreshJob = viewModelScope.launch {
            val showLoading = initial || (_state.value.sessions.isEmpty() && _state.value.lastSyncedAt == 0L)
            _state.update {
                it.copy(
                    loading = showLoading,
                    refreshing = !silent && !showLoading,
                    syncing = silent && !showLoading,
                    error = null,
                )
            }
            try {
                val (sessions, hosts) = repository.load()
                val localTerminal = repository.localInfo()
                val syncedAt = System.currentTimeMillis()
                _state.update {
                    it.copy(
                        loading = false,
                        refreshing = false,
                        syncing = false,
                        sessions = sessions,
                        hosts = hosts,
                        localTerminal = localTerminal,
                        error = null,
                        lastSyncedAt = syncedAt,
                    )
                }
                withContext(Dispatchers.IO) {
                    cache.save(SessionListCacheSnapshot(
                        sessions = sessions,
                        hosts = hosts,
                        localTerminal = localTerminal,
                        syncedAt = syncedAt,
                    ))
                }
            } catch (error: ApiException) {
                if (error.status == 401) {
                    _state.update {
                        it.copy(loading = false, refreshing = false, syncing = false, signedOut = true)
                    }
                } else {
                    _state.update {
                        it.copy(
                            loading = false,
                            refreshing = false,
                            syncing = false,
                            error = error.message,
                            errorEvent = it.errorEvent + 1,
                        )
                    }
                }
            } catch (error: Exception) {
                _state.update {
                    it.copy(
                        loading = false,
                        refreshing = false,
                        syncing = false,
                        error = error.message ?: "加载失败",
                        errorEvent = it.errorEvent + 1,
                    )
                }
            }
        }
    }

    fun refreshOnVisible() {
        val snapshot = _state.value
        if (snapshot.loading || snapshot.refreshing || snapshot.syncing) return
        if (snapshot.lastSyncedAt > 0L && System.currentTimeMillis() - lastRefreshAttemptAt < 5_000L) return
        refresh(silent = true)
    }

    fun create(hostId: String, name: String, mode: String, onCreated: (SessionRecord) -> Unit) {
        if (_state.value.creating) return
        viewModelScope.launch {
            _state.update { it.copy(creating = true, error = null) }
            try {
                val created = repository.create(hostId, name, mode)
                _state.update { it.copy(creating = false) }
                refresh(silent = true)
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
            refresh(silent = true)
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
            refresh(silent = true)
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
        fun factory(api: JeexApi, cache: SessionListCache) = viewModelFactory {
            initializer { SessionsViewModel(SessionRepository(api), cache) }
        }
    }
}

