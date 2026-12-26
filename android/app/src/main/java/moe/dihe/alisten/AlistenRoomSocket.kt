package moe.dihe.alisten

import android.os.Handler
import android.os.Looper
import okhttp3.OkHttpClient
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject
import java.util.concurrent.TimeUnit

class AlistenRoomSocket(
    baseUrl: String,
    private val roomId: String,
    private val ticket: String,
    private val onState: (RoomState) -> Unit,
    private val onError: (String) -> Unit
) {
    companion object {
        // Generated from protocol/idl.json. Update this with protocolgen when the IDL changes.
        private const val protocolVersion = "353da383752b6767"
        private val terminalCloseCodes = setOf(1008, 4401, 4403, 4404, 4426)
    }

    private val base = baseUrl.trimEnd('/')
    private val client = OkHttpClient.Builder()
        .connectTimeout(12, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .writeTimeout(20, TimeUnit.SECONDS)
        .pingInterval(15, TimeUnit.SECONDS)
        .build()
    private val main = Handler(Looper.getMainLooper())
    @Volatile private var socket: WebSocket? = null
    @Volatile private var closed = false
    @Volatile private var ready = false
    private var attempts = 0
    private var requestID = 0
    private var reconnectRunnable: Runnable? = null

    fun connect() {
        if (closed || socket != null) return
        val wsURL = base.replaceFirst("https://", "wss://") + "/ws"
        val request = Request.Builder().url(wsURL).header("Origin", base).build()
        socket = client.newWebSocket(request, listener)
    }

    fun close() {
        closed = true
        ready = false
        reconnectRunnable?.let(main::removeCallbacks)
        reconnectRunnable = null
        socket?.close(1000, "leaving room")
        socket = null
        client.dispatcher.cancelAll()
        client.connectionPool.evictAll()
    }

    private fun sendHello(ws: WebSocket) {
        val id = (++requestID).toString()
        val message = JSONObject()
            .put("kind", "request")
            .put("type", "hello")
            .put("id", id)
            .put("data", JSONObject()
                .put("roomId", roomId)
                .put("ticket", ticket)
                .put("protocolVersion", protocolVersion))
        ws.send(message.toString())
    }

    private val listener = object : WebSocketListener() {
        override fun onOpen(webSocket: WebSocket, response: Response) {
            if (closed) {
                webSocket.close(1000, "closed")
                return
            }
            socket = webSocket
            sendHello(webSocket)
        }

        override fun onMessage(webSocket: WebSocket, text: String) {
            if (closed || webSocket !== socket) return
            try {
                val message = JSONObject(text)
                when (message.optString("kind")) {
                    "response" -> {
                        if (message.optString("type") == "hello") {
                            val failure = message.optJSONObject("error")
                            if (failure != null) {
                                postError(failure.optString("message", "加入房间失败"))
                                webSocket.close(1008, "handshake rejected")
                            } else {
                                val data = message.optJSONObject("data") ?: return
                                val snapshot = data.optJSONObject("room") ?: return
                                ready = true
                                attempts = 0
                                postState(snapshot)
                            }
                        }
                    }
                    "event" -> handleEvent(message.optString("type"), message.optJSONObject("data"))
                }
            } catch (_: Exception) {
                postError("房间同步消息格式无效")
            }
        }

        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
            if (webSocket !== socket || closed) return
            socket = null
            ready = false
            postError(t.message ?: "房间连接中断，正在重连")
            scheduleReconnect()
        }

        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
            if (webSocket !== socket || closed) return
            socket = null
            ready = false
            if (code in terminalCloseCodes) {
                postError(reason.ifBlank { "房间连接已关闭（$code）" })
            } else {
                scheduleReconnect()
            }
        }
    }

    private fun handleEvent(type: String, data: JSONObject?) {
        if (!ready || data == null) return
        when (type) {
            "playback.updated" -> {
                val snapshotPart = JSONObject().put("room", JSONObject().put("name", ""))
                    .put("nowPlaying", data.opt("nowPlaying"))
                    .put("waiting", org.json.JSONArray())
                postPartialState(snapshotPart, updatePlayback = true)
            }
            "queue.updated" -> postPartialState(data, updatePlayback = false)
            "chat.message" -> appendChat(data)
            "room.updated" -> {
                // 房间标题在下次快照中也会得到校正；当前界面先即时更新。
                postTitle(data.optString("name"))
            }
            "error" -> postError(data.optString("message", "房间服务返回错误"))
        }
    }

    private fun appendChat(data: JSONObject) {
        val member = data.optJSONObject("member")
        val message = ChatMessage(
            sender = member?.optString("name").orEmpty().ifBlank { "成员" },
            content = data.optString("content"),
            sentAtMs = data.optLong("sentAtMs")
        )
        if (message.content.isBlank()) return
        main.post {
            val current = latestState ?: return@post
            val updated = current.copy(messages = (current.messages + message).takeLast(100))
            latestState = updated
            onState(updated)
        }
    }

    private fun postState(snapshot: JSONObject) {
        main.post { if (!closed) onState(parseSnapshot(snapshot)) }
    }

    private fun postPartialState(data: JSONObject, updatePlayback: Boolean) {
        main.post {
            // 增量事件会和最近一次完整快照合并。保留事件没有涉及的字段。
            val current = latestState ?: return@post
            val updated = if (updatePlayback) {
                val np = data.optJSONObject("nowPlaying")
                val wrapper = JSONObject().put("room", JSONObject().put("name", current.title))
                    .put("nowPlaying", np)
                    .put("waiting", org.json.JSONArray().apply {
                        current.waiting.forEach { item ->
                            put(JSONObject().put("id", item.id).put("title", item.title)
                                .put("artist", item.artist).put("source", item.source))
                        }
                    })
                parseSnapshot(wrapper)
            } else {
                current.copy(waiting = parseWaiting(data.optJSONArray("waiting")))
            }
            latestState = updated
            onState(updated)
        }
    }

    private var latestState: RoomState? = null

    private fun postTitle(name: String) {
        main.post {
            val current = latestState ?: return@post
            if (name.isNotBlank()) {
                val updated = current.copy(title = name)
                latestState = updated
                onState(updated)
            }
        }
    }

    private fun resolveMediaURL(raw: String?): String? {
        val value = raw?.trim().orEmpty()
        if (value.isBlank()) return null
        val absolute = when {
            value.startsWith("https://") -> value
            value.startsWith("/") -> base + value
            value.startsWith("http://") -> throw IllegalArgumentException("服务器返回了不安全的 HTTP 播放地址")
            else -> "$base/$value"
        }
        val parsed = absolute.toHttpUrl()
        require(parsed.isHttps) { "播放地址必须使用 HTTPS" }
        return parsed.toString()
    }

    private fun parseSnapshot(snapshot: JSONObject): RoomState {
        val room = snapshot.optJSONObject("room")
        val nowPlaying = snapshot.optJSONObject("nowPlaying")
        val entry = nowPlaying?.optJSONObject("entry")
        val now = parseSong(entry)
        val state = RoomState(
            title = room?.optString("name").orEmpty(),
            nowPlaying = now,
            mediaUrl = resolveMediaURL(nowPlaying?.optString("mediaUrl")),
            waiting = parseWaiting(snapshot.optJSONArray("waiting")),
            messages = latestState?.messages.orEmpty()
        )
        latestState = state
        return state
    }

    private fun parseSong(entry: JSONObject?): SongItem? {
        if (entry == null) return null
        val track = entry.optJSONObject("track") ?: return null
        val meta = entry.optJSONObject("meta") ?: return null
        return SongItem(track.optString("source"), track.optString("id"),
            meta.optString("title"), meta.optString("artist"), meta.optString("album"),
            meta.optString("coverUrl"), meta.optLong("durationMs"))
    }

    private fun parseWaiting(items: org.json.JSONArray?): List<QueueItem> {
        if (items == null) return emptyList()
        return (0 until items.length()).mapNotNull { i ->
            val entry = items.optJSONObject(i) ?: return@mapNotNull null
            val meta = entry.optJSONObject("meta") ?: return@mapNotNull null
            val track = entry.optJSONObject("track")
            QueueItem(entry.optString("id"), meta.optString("title"), meta.optString("artist"),
                track?.optString("source").orEmpty())
        }
    }

    private fun scheduleReconnect() {
        if (closed) return
        attempts += 1
        val delayMs = minOf(30_000L, 1_000L shl minOf(attempts - 1, 5))
        reconnectRunnable?.let(main::removeCallbacks)
        reconnectRunnable = Runnable {
            reconnectRunnable = null
            connect()
        }
        main.postDelayed(reconnectRunnable!!, delayMs)
    }

    private fun postError(message: String) {
        main.post { if (!closed && message.isNotBlank()) onError(message) }
    }
}
