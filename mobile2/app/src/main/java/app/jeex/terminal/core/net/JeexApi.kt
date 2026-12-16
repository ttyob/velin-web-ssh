package app.jeex.terminal.core.net

import app.jeex.terminal.core.model.*
import app.jeex.terminal.core.model.AiControlResult
import app.jeex.terminal.core.model.AiControls
import app.jeex.terminal.core.model.AiInfo
import app.jeex.terminal.core.model.AiStream
import app.jeex.terminal.core.model.AiTaskSummary
import app.jeex.terminal.core.model.ArchiveTask
import app.jeex.terminal.core.model.AuthResponse
import app.jeex.terminal.core.model.ChangePasswordRequest
import app.jeex.terminal.core.model.CreateFileShareRequest
import app.jeex.terminal.core.model.CreateSessionRequest
import app.jeex.terminal.core.model.Credential
import app.jeex.terminal.core.model.DeviceSession
import app.jeex.terminal.core.model.FileShareResult
import app.jeex.terminal.core.model.Host
import app.jeex.terminal.core.model.HostProcess
import app.jeex.terminal.core.model.HostSnapshot
import app.jeex.terminal.core.model.HostTestResult
import app.jeex.terminal.core.model.LoginRequest
import app.jeex.terminal.core.model.OpenWebServiceResponse
import app.jeex.terminal.core.model.RemoteListing
import app.jeex.terminal.core.model.RemoteTextFile
import app.jeex.terminal.core.model.SaveHostRequest
import app.jeex.terminal.core.model.SaveSnippetRequest
import app.jeex.terminal.core.model.SaveWebServiceRequest
import app.jeex.terminal.core.model.SessionRecord
import app.jeex.terminal.core.model.Snippet
import app.jeex.terminal.core.model.User
import app.jeex.terminal.core.model.WebService
import kotlinx.coroutines.launch
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.InputStream
import java.io.IOException
import java.io.OutputStream
import java.net.URLEncoder
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

class ApiException(
    val status: Int,
    val code: String,
    override val message: String,
) : IOException(message)

/**
 * Thin HTTP client over the existing Jeex server API. Every call uses the same
 * cookie + CSRF contract as the web UI, so the phone talks to the existing
 * endpoints without a parallel API surface.
 */
class JeexApi(val auth: AuthStore) {

    val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        explicitNulls = false
        encodeDefaults = true
        coerceInputValues = true
    }

    private val cookieJar = PersistentCookieJar(auth)

    private val client: OkHttpClient = OkHttpClient.Builder()
        .cookieJar(cookieJar)
        .proxySelector(TailnetProxySelector(auth))
        .proxyAuthenticator(TailnetProxyAuthenticator(auth))
        .connectTimeout(20, TimeUnit.SECONDS)
        .readTimeout(45, TimeUnit.SECONDS)
        .writeTimeout(90, TimeUnit.SECONDS)
        .pingInterval(25, TimeUnit.SECONDS)
        .retryOnConnectionFailure(true)
        .build()

    // File transfers get their own patience budget: a 20 MB APK over a slow
    // link must not trip the interactive read timeout halfway through.
    private val downloadClient: OkHttpClient = client.newBuilder()
        .readTimeout(180, TimeUnit.SECONDS)
        .build()

    // OkHttp rejects ws/wss in HttpUrl; it upgrades an http/https URL during
    // the WebSocket handshake, so keep the server URL scheme untouched.
    fun webSocketUrl(path: String): HttpUrl = url(path)

    fun setServer(input: String): String {
        val normalized = normalizeServer(input)
        auth.serverUrl = normalized
        return normalized
    }

    fun reloadAuthState() {
        cookieJar.reload()
    }

    fun normalizeServer(input: String): String {
        var value = input.trim()
        if (value.isEmpty()) return ""
        if (!value.startsWith("http://") && !value.startsWith("https://")) {
            value = if (looksLocal(value)) "http://$value" else "https://$value"
        }
        val parsed = value.toHttpUrlOrNull() ?: return ""
        return parsed.toString().trimEnd('/')
    }

    private fun looksLocal(value: String): Boolean {
        val host = value.substringBefore('/').substringBefore(':')
        if (host == "localhost") return true
        if (host.startsWith("10.") || host.startsWith("192.168.") || host.startsWith("127.")) return true
        if (host.startsWith("172.")) {
            val second = host.split('.').getOrNull(1)?.toIntOrNull() ?: 0
            return second in 16..31
        }
        return false
    }

    fun url(path: String): HttpUrl {
        val base = auth.serverUrl.trim().trimEnd('/')
        if (base.isEmpty()) throw ApiException(0, "no_server", "请先填写服务器地址")
        return (base + path).toHttpUrlOrNull()
            ?: throw ApiException(0, "bad_server", "服务器地址无法解析")
    }

    fun resolveUrl(pathOrUrl: String): String {
        val trimmed = pathOrUrl.trim()
        if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) return trimmed
        val base = auth.serverUrl.trim().trimEnd('/')
        return if (trimmed.startsWith("/")) base + trimmed else "$base/$trimmed"
    }

    fun cookiesFor(targetUrl: String): List<okhttp3.Cookie> {
        val parsed = targetUrl.toHttpUrlOrNull() ?: return emptyList()
        return cookieJar.loadForRequest(parsed)
    }

    private val jsonMedia = "application/json; charset=utf-8".toMediaType()

    private fun decodeError(status: Int, body: String): ApiException {
        val parsed = runCatching {
            val obj = json.parseToJsonElement(body).jsonObject
            obj["code"]?.jsonPrimitive?.content.orEmpty() to
                obj["message"]?.jsonPrimitive?.content.orEmpty()
        }.getOrNull()
        val code = parsed?.first?.ifBlank { "http_$status" } ?: "http_$status"
        val message = parsed?.second?.ifBlank { null } ?: when (status) {
            401 -> "登录已失效，请重新登录"
            403 -> "没有权限执行该操作"
            404 -> "资源不存在"
            409 -> "操作与当前状态冲突"
            else -> "服务器返回 HTTP $status"
        }
        return ApiException(status, code, message)
    }

    /** Runs the whole exchange off the main thread, including reading the body. */
    private suspend fun executeText(request: Request, timeoutMillis: Long = 0): Pair<Int, String> = withContext(Dispatchers.IO) {
        val call = client.newCall(request)
        if (timeoutMillis > 0) call.timeout().timeout(timeoutMillis, TimeUnit.MILLISECONDS)
        call.execute().use { response ->
            response.code to response.body?.string().orEmpty()
        }
    }

    private fun buildRequest(
        path: String,
        method: String,
        body: RequestBody? = null,
        extraHeaders: Map<String, String> = emptyMap(),
    ): Request {
        val builder = Request.Builder()
            .url(url(path))
            .header("Accept", "application/json")
            .header("X-Requested-With", "JeexTerminal")
        extraHeaders.forEach { (key, value) -> builder.header(key, value) }
        if (method != "GET" && method != "HEAD") {
            val token = auth.csrfToken
            if (token.isNotEmpty()) builder.header("X-CSRF-Token", token)
        }
        return builder.method(method, body).build()
    }

    private fun queueIdentity(): String = auth.serverUrl + "\u0000" + auth.lastUsername

    private fun requireIdentity(expected: String?) {
        if (expected != null && expected != queueIdentity()) throw ApiException(0, "identity_changed", "服务器或账号已切换，请重新打开会话")
    }

    suspend fun ensureCsrf(force: Boolean = false, expectedIdentity: String? = null): String {
        requireIdentity(expectedIdentity)
        if (!force && auth.csrfToken.isNotEmpty()) return auth.csrfToken
        val request = Request.Builder()
            .url(url("/api/csrf"))
            .get()
            .header("Accept", "application/json")
            .build()
        val (code, text) = executeText(request)
        if (code !in 200..299) throw decodeError(code, text)
        val token = runCatching {
            json.parseToJsonElement(text).jsonObject["token"]?.jsonPrimitive?.content
        }.getOrNull().orEmpty()
        if (token.isBlank()) throw ApiException(code, "csrf_failed", "无法获取安全令牌")
        requireIdentity(expectedIdentity)
        auth.csrfToken = token
        return token
    }

    private suspend fun raw(path: String, method: String, body: RequestBody? = null, timeoutMillis: Long = 0, expectedIdentity: String? = null): String {
        requireIdentity(expectedIdentity)
        var (code, text) = executeText(buildRequest(path, method, body), timeoutMillis)
        requireIdentity(expectedIdentity)
        if (code == 403 && text.contains("csrf_rejected")) {
            ensureCsrf(force = true, expectedIdentity = expectedIdentity)
            requireIdentity(expectedIdentity)
            val retry = executeText(buildRequest(path, method, body), timeoutMillis)
            code = retry.first
            text = retry.second
        }
        requireIdentity(expectedIdentity)
        if (code == 401) auth.loggedIn = false
        if (code !in 200..299) throw decodeError(code, text)
        return text
    }

    private inline fun <reified T> encode(value: T): RequestBody =
        json.encodeToString(kotlinx.serialization.serializer<T>(), value).toRequestBody(jsonMedia)

    private suspend inline fun <reified T> decode(text: String): T =
        withContext(Dispatchers.Default) { json.decodeFromString<T>(text) }

    private fun emptyBody(): RequestBody = "{}".toRequestBody(jsonMedia)

    suspend fun quickChat(): QuickChatState = decode(raw("/api/ai/chat", "GET"))

    suspend fun quickChatModels(): QuickChatModels = decode(raw("/api/agent/models", "GET"))

    suspend fun clearQuickChat(revision: Long): QuickChat {
        ensureCsrf()
        return decode(raw("/api/ai/chat", "DELETE", "{\"revision\":$revision}".toRequestBody(jsonMedia)))
    }

    suspend fun uploadQuickChatImage(bytes: ByteArray, name: String): QuickChatImage {
        ensureCsrf()
        val body = okhttp3.MultipartBody.Builder().setType(okhttp3.MultipartBody.FORM)
            .addFormDataPart("image", name, bytes.toRequestBody("application/octet-stream".toMediaType())).build()
        return decode(raw("/api/ai/chat/images", "POST", body))
    }

    suspend fun quickChatImage(id: String): ByteArray = withContext(Dispatchers.IO) {
        client.newCall(buildRequest("/api/ai/chat/images/$id", "GET")).execute().use { response ->
            if (!response.isSuccessful) throw decodeError(response.code, response.body?.string().orEmpty())
            response.body?.bytes() ?: throw IOException("图片为空")
        }
    }

    suspend fun streamQuickChat(input: QuickChatRequest, onEvent: suspend (String, String) -> Unit) = kotlinx.coroutines.coroutineScope {
        ensureCsrf(force = true)
        val request = buildRequest("/api/ai/chat/stream", "POST", encode(input), mapOf("Accept" to "text/event-stream"))
        val call = client.newBuilder().readTimeout(0, TimeUnit.SECONDS).build().newCall(request)
        val cancellation = launch(Dispatchers.IO) {
            try { kotlinx.coroutines.awaitCancellation() } finally { call.cancel() }
        }
        try {
            withContext(Dispatchers.IO) {
                call.execute().use { response ->
                    if (!response.isSuccessful) throw decodeError(response.code, response.body?.string().orEmpty())
                    val source = response.body?.source() ?: throw IOException("回复为空")
                    var event = "message"
                    val data = mutableListOf<String>()
                    var done = false
                    suspend fun flush() {
                        if (data.isNotEmpty()) {
                            onEvent(event, data.joinToString("\n"))
                            if (event == "done") done = true
                        }
                        data.clear(); event = "message"
                    }
                    while (!source.exhausted()) {
                        val line = source.readUtf8LineStrict(2L * 1024 * 1024)
                        if (line.isEmpty()) flush()
                        else if (line.startsWith("event:")) event = line.substring(6).trim()
                        else if (line.startsWith("data:")) data += line.substring(5).trimStart()
                    }
                    flush()
                    if (!done) throw IOException("连接中断，请刷新后重试")
                }
            }
        } finally { cancellation.cancel() }
    }

    fun openWebSocket(path: String, listener: okhttp3.WebSocketListener): okhttp3.WebSocket =
        client.newWebSocket(Request.Builder().url(webSocketUrl(path)).build(), listener)

    suspend fun login(
        username: String,
        password: String,
        totp: String = "",
        remember: Boolean = true,
    ): User {
        ensureCsrf()
        val payload = LoginRequest(
            username = username,
            password = password,
            totpCode = totp,
            remember = remember,
        )
        val text = raw("/api/auth/login", "POST", encode(payload))
        auth.loggedIn = true
        auth.lastUsername = username
        auth.commitCurrentSession()
        return decode<AuthResponse>(text).user
    }

    suspend fun me(): User = decode(raw("/api/auth/me", "GET"))

    /** Cancellable reachability check before mounting a restored workspace. */
    suspend fun checkConnection(): Unit = kotlinx.coroutines.suspendCancellableCoroutine { continuation ->
        val call = client.newCall(buildRequest("/api/health/ready", "GET"))
        call.timeout().timeout(12, TimeUnit.SECONDS)
        continuation.invokeOnCancellation { call.cancel() }
        call.enqueue(object : okhttp3.Callback {
            override fun onFailure(call: okhttp3.Call, e: java.io.IOException) {
                continuation.resumeWith(Result.failure(e))
            }

            override fun onResponse(call: okhttp3.Call, response: okhttp3.Response) {
                val result = runCatching {
                    response.use {
                        val body = it.body?.string().orEmpty()
                        if (!it.isSuccessful) throw decodeError(it.code, body)
                        if (json.parseToJsonElement(body).jsonObject["status"]?.jsonPrimitive?.content != "ok") {
                            throw ApiException(0, "not_ready", "服务器尚未就绪")
                        }
                    }
                }
                continuation.resumeWith(result)
            }
        })
    }

    suspend fun serverUpdate(refresh: Boolean = false): ServerUpdateInfo =
        decode(raw("/api/system/update" + if (refresh) "?refresh=1" else "", "GET", timeoutMillis = 12_000))

    suspend fun startServerUpdate(): ServerUpdateInfo {
        ensureCsrf()
        return decode(raw("/api/admin/system/update", "POST", emptyBody(), timeoutMillis = 15_000))
    }


    suspend fun logout() {
        runCatching { raw("/api/auth/logout", "POST", emptyBody()) }
        cookieJar.clear()
        auth.clearSession()
    }

    suspend fun hosts(): List<Host> = decode(raw("/api/hosts", "GET"))

    suspend fun credentials(): List<Credential> = decode(raw("/api/credentials", "GET"))

    suspend fun createHost(request: SaveHostRequest): Host =
        decode(raw("/api/hosts", "POST", encode(request)))

    suspend fun updateHost(id: String, request: SaveHostRequest): Host =
        decode(raw("/api/hosts/$id", "PUT", encode(request)))

    suspend fun deleteHost(id: String) {
        raw("/api/hosts/$id", "DELETE")
    }

    suspend fun testHost(id: String): HostTestResult =
        decode(raw("/api/hosts/$id/test", "POST", emptyBody()))

    suspend fun webServices(): List<WebService> = decode(raw("/api/web-services", "GET"))

    suspend fun createWebService(request: SaveWebServiceRequest): WebService =
        decode(raw("/api/web-services", "POST", encode(request)))

    suspend fun updateWebService(id: String, request: SaveWebServiceRequest): WebService =
        decode(raw("/api/web-services/$id", "PUT", encode(request)))

    suspend fun openWebService(id: String): String {
        val resp = decode<OpenWebServiceResponse>(raw("/api/web-services/$id/open", "POST", emptyBody()))
        return resolveUrl(resp.url)
    }

    suspend fun deleteWebService(id: String) {
        raw("/api/web-services/$id", "DELETE")
    }

    suspend fun sessions(): List<SessionRecord> = decode(raw("/api/sessions", "GET"))

    suspend fun localTerminalInfo(): app.jeex.terminal.core.model.LocalTerminalInfo =
        decode(raw("/api/local-terminal", "GET"))

    suspend fun createLocalTerminal(name: String = ""): SessionRecord =
        decode(raw("/api/local-terminal", "POST", encode(mapOf("name" to name))))


    suspend fun createSession(request: CreateSessionRequest): SessionRecord =
        decode(raw("/api/sessions", "POST", encode(request)))

    suspend fun renameSession(id: String, name: String): SessionRecord =
        decode(raw("/api/sessions/$id", "PATCH", encode(RenameSessionRequest(name))))

    suspend fun terminateSession(id: String) {
        raw("/api/sessions/$id", "DELETE")
    }

    suspend fun restoreSession(id: String) {
        raw("/api/sessions/$id/restore", "POST", emptyBody())
    }

    suspend fun aiInfo(sessionId: String, timeoutMillis: Long = 0): AiInfo =
        decode(raw("/api/sessions/$sessionId/ai-conversation", "GET", timeoutMillis = timeoutMillis))

    suspend fun aiRecordCandidates(sessionId: String, cursor: String = "", query: String = ""): AiRecordCandidates =
        decode(raw("/api/sessions/$sessionId/ai-conversation/records?cursor=" + encodeQuery(cursor) + "&q=" + encodeQuery(query), "GET"))

    suspend fun aiRecordPreview(sessionId: String, id: String): AiRecordPreview =
        decode(raw("/api/sessions/$sessionId/ai-conversation/records?preview=" + encodeQuery(id), "GET"))

    suspend fun selectAiRecord(sessionId: String, id: String, process: String) {
        raw("/api/sessions/$sessionId/ai-conversation/records", "POST", encode(mapOf("id" to id, "process" to process)))
    }

    suspend fun aiInteraction(sessionId: String): app.jeex.terminal.core.model.AiTerminalInteraction =
        decode(raw("/api/sessions/$sessionId/ai-conversation/interaction", "GET"))

    suspend fun aiInteractionReply(sessionId: String, snapshot: app.jeex.terminal.core.model.AiTerminalInteraction, action: String) {
        raw("/api/sessions/$sessionId/ai-conversation/interaction", "POST",
            encode(app.jeex.terminal.core.model.AiTerminalReply(snapshot.requestID, snapshot.fingerprint, action)))
    }

    suspend fun aiLaunchTools(hostId: String): List<app.jeex.terminal.core.model.AiLaunchTool> =
        decode<app.jeex.terminal.core.model.AiLaunchTools>(raw("/api/hosts/$hostId/ai-tools", "GET")).tools

    suspend fun aiLaunch(sessionId: String, cli: String, directory: String) {
        raw("/api/sessions/$sessionId/ai-conversation/start", "POST",
            encode(app.jeex.terminal.core.model.AiLaunchRequest(cli, directory)))
    }

    suspend fun aiTranscript(
        sessionId: String,
        since: String = "",
        after: String = "",
        record: String = "",
        activitySince: String = "",
        generation: String = "",
    ): AiStream {
        val query = buildList {
            if (since.isNotBlank()) add("since=" + encodeQuery(since))
            if (after.isNotBlank()) add("after=" + encodeQuery(after))
            if (record.isNotBlank()) add("record=" + encodeQuery(record))
            if (activitySince.isNotBlank()) add("activitySince=" + encodeQuery(activitySince))
            if (generation.isNotBlank()) add("generation=" + encodeQuery(generation))
        }
        val suffix = if (query.isEmpty()) "" else "?" + query.joinToString("&")
        return decode(raw("/api/sessions/$sessionId/ai-conversation/stream$suffix", "GET"))
    }

    suspend fun aiHistory(sessionId: String, before: String, generation: String, record: String): AiHistoryPage {
        val query = "before=" + encodeQuery(before) + "&generation=" + encodeQuery(generation) +
            "&record=" + encodeQuery(record)
        return decode(raw("/api/sessions/$sessionId/ai-conversation/stream?$query", "GET"))
    }

    suspend fun aiQueue(sessionId: String): AiRemoteQueue {
        val identity = queueIdentity()
        return decode(raw("/api/sessions/$sessionId/ai-queue", "GET", expectedIdentity = identity))
    }

    suspend fun enqueueAiTask(sessionId: String, task: AiQueueTask, paused: Boolean = false): AiRemoteQueue {
        val identity = queueIdentity()
        ensureCsrf(expectedIdentity = identity)
        return decode(raw("/api/sessions/$sessionId/ai-queue", "POST", encode(AiQueueSubmit(task.toWire(), paused)), expectedIdentity = identity))
    }

    suspend fun controlAiQueue(sessionId: String, action: String, revision: Long): AiRemoteQueue {
        val identity = queueIdentity()
        ensureCsrf(expectedIdentity = identity)
        return decode(raw("/api/sessions/$sessionId/ai-queue/control", "POST", encode(AiQueueControl(action = action, revision = revision)), expectedIdentity = identity))
    }

    suspend fun editAiQueue(sessionId: String, taskId: String, action: String, text: String, revision: Long): AiRemoteQueue {
        val identity = queueIdentity()
        ensureCsrf(expectedIdentity = identity)
        return decode(raw("/api/sessions/$sessionId/ai-queue/${encodeQuery(taskId)}", "PATCH", encode(AiQueueEdit(action, text, revision)), expectedIdentity = identity))
    }

    suspend fun deleteAiQueue(sessionId: String, taskId: String, revision: Long): AiRemoteQueue {
        val identity = queueIdentity()
        ensureCsrf(expectedIdentity = identity)
        return decode(raw("/api/sessions/$sessionId/ai-queue/${encodeQuery(taskId)}", "DELETE", encode(AiQueueDelete(revision = revision)), expectedIdentity = identity))
    }

    suspend fun aiSend(sessionId: String, text: String) {
        raw("/api/sessions/$sessionId/ai-conversation/input", "POST", encode(AiInputRequest(text)))
    }

    suspend fun aiInterrupt(sessionId: String) {
        raw("/api/sessions/$sessionId/ai-conversation/interrupt", "POST", emptyBody())
    }

    suspend fun aiControls(sessionId: String): AiControls =
        decode(raw("/api/sessions/$sessionId/ai-conversation/controls", "GET"))

    suspend fun aiControl(
        sessionId: String,
        action: String,
        model: String = "",
        effort: String = "",
    ): AiControlResult = decode(
        raw(
            "/api/sessions/$sessionId/ai-conversation/control",
            "POST",
            encode(AiControlRequest(action, model, effort)),
        ),
    )

    private fun encodeQuery(value: String): String = URLEncoder.encode(value, "UTF-8")

    private fun optSession(sessionId: String?): String =
        if (sessionId.isNullOrBlank()) "" else "?session=" + encodeQuery(sessionId)

    private fun sessionSuffix(sessionId: String?): String =
        if (sessionId.isNullOrBlank()) "" else "&session=" + encodeQuery(sessionId)

    suspend fun sftpList(hostId: String, path: String, sessionId: String? = null): RemoteListing {
        val encoded = encodeQuery(path)
        return decode(
            raw("/api/sftp/$hostId/list?path=$encoded" + sessionSuffix(sessionId), "GET"),
        )
    }

    suspend fun sftpReadText(hostId: String, path: String, sessionId: String? = null): RemoteTextFile {
        val query = "?path=" + encodeQuery(path) + sessionSuffix(sessionId)
        return decode(raw("/api/sftp/$hostId/text$query", "GET"))
    }

    suspend fun sftpWriteText(
        hostId: String,
        path: String,
        content: String,
        version: String,
        sessionId: String? = null,
    ): RemoteTextFile {
        val query = "?path=" + encodeQuery(path) + sessionSuffix(sessionId)
        val route = "/api/sftp/$hostId/text$query"
        val body = content.toRequestBody("text/plain; charset=utf-8".toMediaType())
        val headers = mapOf("If-Match" to version, "X-Jeex Terminal-Allow-Empty" to "true")
        var (code, text) = executeText(buildRequest(route, "PUT", body, headers))
        if (code == 403 && text.contains("csrf_rejected")) {
            ensureCsrf(force = true)
            val retry = executeText(buildRequest(route, "PUT", body, headers))
            code = retry.first
            text = retry.second
        }
        if (code == 401) auth.loggedIn = false
        if (code !in 200..299) throw decodeError(code, text)
        return decode(text)
    }

    suspend fun sftpArchive(
        hostId: String,
        action: String,
        directory: String,
        path: String,
        sessionId: String? = null,
    ): ArchiveTask {
        val name = if (action == "compress") path.substringAfterLast('/') + ".tar.gz" else ""
        val request = ArchiveRequest(action, directory, listOf(path), name, "tar.gz")
        val text = raw("/api/sftp/$hostId/archive" + optSession(sessionId), "POST", encode(request))
        return decode<ArchiveTaskEnvelope>(text).task
    }

    suspend fun sftpArchiveTask(
        hostId: String,
        taskId: String,
        sessionId: String? = null,
    ): ArchiveTask {
        val text = raw("/api/sftp/$hostId/archive/$taskId" + optSession(sessionId), "GET")
        return decode<ArchiveTaskEnvelope>(text).task
    }

    suspend fun sftpMkdir(hostId: String, path: String, sessionId: String? = null) {
        raw("/api/sftp/$hostId/mkdir" + optSession(sessionId), "POST", encode(PathRequest(path)))
    }

    suspend fun sftpRename(hostId: String, source: String, destination: String, sessionId: String? = null) {
        raw(
            "/api/sftp/$hostId/rename" + optSession(sessionId),
            "POST",
            encode(MoveRequest(source, destination)),
        )
    }

    suspend fun sftpDelete(hostId: String, path: String, recursive: Boolean, sessionId: String? = null) {
        raw(
            "/api/sftp/$hostId/delete" + optSession(sessionId),
            "POST",
            encode(DeleteRequest(path, recursive)),
        )
    }

    suspend fun sftpUpload(
        hostId: String,
        remotePath: String,
        bytes: ByteArray,
        sessionId: String? = null,
    ) = sftpUpload(hostId, remotePath, bytes.size.toLong(), { bytes.inputStream() }, sessionId)

    /** [openSource] must open a fresh stream for the explicit CSRF retry. Progress runs on IO. */
    suspend fun sftpUpload(
        hostId: String,
        remotePath: String,
        size: Long,
        openSource: () -> InputStream,
        sessionId: String? = null,
        onProgress: (Long) -> Unit = {},
    ) {
        val query = "?path=" + encodeQuery(remotePath) + "&offset=0&overwrite=true" + sessionSuffix(sessionId)
        val path = "/api/sftp/$hostId/upload$query"
        suspend fun send(): Pair<Int, String> {
            val body = UploadRequestBody(size, openSource, onProgress)
            return suspendCancellableCoroutine { continuation ->
                val call = downloadClient.newCall(buildRequest(path, "PUT", body))
                continuation.invokeOnCancellation { call.cancel() }
                call.enqueue(object : Callback {
                    override fun onFailure(call: Call, e: IOException) {
                        continuation.resumeWithException(e)
                    }

                    override fun onResponse(call: Call, response: Response) {
                        try {
                            val result = response.use { it.code to it.body?.string().orEmpty() }
                            continuation.resume(result)
                        } catch (failure: IOException) {
                            continuation.resumeWithException(failure)
                        }
                    }
                })
            }
        }
        var (code, text) = send()
        if (code == 403 && text.contains("csrf_rejected")) {
            ensureCsrf(force = true)
            val retry = send()
            code = retry.first
            text = retry.second
        }
        if (code == 401) auth.loggedIn = false
        if (code !in 200..299) throw decodeError(code, text)
    }

    /**
     * Streams a remote file straight into [sink] and returns the byte count.
     * The count is checked against Content-Length so a connection that drops
     * mid-transfer fails loudly instead of looking like a finished save.
     */
    suspend fun sftpDownload(
        hostId: String,
        remotePath: String,
        sessionId: String? = null,
        sink: OutputStream,
    ): Long = withContext(Dispatchers.IO) {
        val encoded = encodeQuery(remotePath)
        val request = buildRequest("/api/sftp/$hostId/download?path=$encoded" + sessionSuffix(sessionId), "GET")
        downloadClient.newCall(request).execute().use { response ->
            if (!response.isSuccessful) {
                throw decodeError(response.code, response.body?.string().orEmpty())
            }
            val body = response.body ?: throw ApiException(0, "empty_body", "下载失败")
            body.byteStream().use { input -> copyDownload(input, sink, body.contentLength()) }
        }
    }

    suspend fun aiTasks(): List<AiTaskSummary> =
        decode<AiTaskListResponse>(raw("/api/ai/tasks", "GET")).tasks

    suspend fun snippets(): List<Snippet> =
        decode(raw("/api/snippets", "GET"))

    suspend fun createSnippet(req: SaveSnippetRequest): Snippet {
        ensureCsrf()
        return decode(raw("/api/snippets", "POST", encode(req)))
    }

    suspend fun updateSnippet(id: String, req: SaveSnippetRequest): Snippet {
        ensureCsrf()
        return decode(raw("/api/snippets/$id", "PUT", encode(req)))
    }

    suspend fun deleteSnippet(id: String) {
        ensureCsrf()
        raw("/api/snippets/$id", "DELETE")
    }

    suspend fun createFileShare(
        hostId: String,
        req: CreateFileShareRequest,
        sessionId: String? = null,
    ): FileShareResult {
        ensureCsrf()
        val suffix = sessionId?.takeIf { it.isNotBlank() }?.let { "?session=${encodeQuery(it)}" }.orEmpty()
        return decode(raw("/api/sftp/$hostId/share$suffix", "POST", encode(req)))
    }

    suspend fun sftpPreviewImageBytes(
        hostId: String,
        remotePath: String,
        sessionId: String? = null,
    ): ByteArray = withContext(Dispatchers.IO) {
        val encoded = encodeQuery(remotePath)
        val request = buildRequest("/api/sftp/$hostId/preview-image?path=$encoded" + sessionSuffix(sessionId), "GET")
        downloadClient.newCall(request).execute().use { response ->
            if (!response.isSuccessful) {
                throw decodeError(response.code, response.body?.string().orEmpty())
            }
            response.body?.bytes() ?: throw ApiException(0, "empty_body", "读取图片失败")
        }
    }

    suspend fun connectHostAgent(hostId: String) {
        ensureCsrf()
        raw("/api/hosts/$hostId/agent/connect", "POST", emptyBody())
    }

    suspend fun hostSnapshot(hostId: String): HostSnapshot =
        decode(raw("/api/hosts/$hostId/agent/snapshot", "GET"))

    suspend fun hostProcesses(hostId: String): List<HostProcess> =
        decode(raw("/api/hosts/$hostId/agent/processes", "GET"))

    suspend fun devices(): List<DeviceSession> =
        decode(raw("/api/auth/devices", "GET"))

    suspend fun deleteDevice(id: String) {
        ensureCsrf()
        raw("/api/auth/devices/$id", "DELETE")
    }

    suspend fun revokeAllDevices() {
        ensureCsrf()
        raw("/api/auth/devices/revoke-all", "POST", emptyBody())
    }

    suspend fun changePassword(currentPassword: String, newPassword: String) {
        ensureCsrf()
        raw("/api/auth/password", "POST", encode(ChangePasswordRequest(currentPassword, newPassword)))
    }
}

@kotlinx.serialization.Serializable
private data class RenameSessionRequest(val name: String)

@kotlinx.serialization.Serializable
private data class AiInputRequest(val text: String)

@kotlinx.serialization.Serializable
private data class AiControlRequest(
    val action: String,
    val model: String = "",
    val effort: String = "",
)

@kotlinx.serialization.Serializable
private data class ArchiveRequest(
    val action: String,
    val directory: String,
    val paths: List<String>,
    val name: String = "",
    val format: String = "tar.gz",
)

@kotlinx.serialization.Serializable
private data class ArchiveTaskEnvelope(val task: ArchiveTask = ArchiveTask())

@kotlinx.serialization.Serializable
private data class PathRequest(val path: String)

@kotlinx.serialization.Serializable
private data class MoveRequest(val source: String, val destination: String)

@kotlinx.serialization.Serializable
private data class DeleteRequest(val path: String, val recursive: Boolean)

