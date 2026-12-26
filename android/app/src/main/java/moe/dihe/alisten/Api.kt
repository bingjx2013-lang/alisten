package moe.dihe.alisten

import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit

data class RoomItem(val id: String, val name: String, val description: String, val online: Int, val capacity: Int)
data class SongItem(val source: String, val id: String, val title: String, val artist: String, val album: String, val cover: String, val durationMs: Long)
data class QueueItem(val id: String, val title: String, val artist: String, val source: String)
data class PlaylistItem(val source: String, val id: String, val name: String, val cover: String, val creator: String, val description: String, val trackCount: Int, val playCount: Int)
data class ChatMessage(val sender: String, val content: String, val sentAtMs: Long)
data class RoomState(
    val title: String,
    val nowPlaying: SongItem?,
    val mediaUrl: String?,
    val waiting: List<QueueItem>,
    val messages: List<ChatMessage> = emptyList()
)

class AlistenApi(base: String) {
    private val baseUrl = base.trim().trimEnd('/')
    private val client = OkHttpClient.Builder()
        .connectTimeout(12, TimeUnit.SECONDS)
        .readTimeout(35, TimeUnit.SECONDS)
        .callTimeout(45, TimeUnit.SECONDS)
        .build()
    private val jsonType = "application/json; charset=utf-8".toMediaType()

    init {
        val url = baseUrl.toHttpUrl()
        require(url.isHttps) { "服务器地址必须使用 HTTPS" }
    }

    private fun call(path: String, method: String = "GET", body: JSONObject? = null, token: String? = null): JSONObject {
        val requestBody = body?.toString()?.toRequestBody(jsonType)
        val builder = Request.Builder().url(baseUrl + path).header("Accept", "application/json")
        if (!token.isNullOrBlank()) builder.header("Authorization", "Bearer $token")
        when (method) {
            "POST" -> builder.post(requestBody ?: "{}".toRequestBody(jsonType))
            "PATCH" -> builder.patch(requestBody ?: "{}".toRequestBody(jsonType))
            "DELETE" -> builder.delete(requestBody)
            else -> builder.get()
        }
        client.newCall(builder.build()).execute().use { response ->
            val text = response.body?.string().orEmpty()
            if (!response.isSuccessful) {
                val message = runCatching { JSONObject(text).optJSONObject("error")?.optString("message") }.getOrNull()
                throw IOException(message?.takeIf { it.isNotBlank() } ?: "服务器请求失败：HTTP ${response.code}")
            }
            return if (text.isBlank()) JSONObject() else JSONObject(text)
        }
    }

    fun serverBaseUrl(): String = baseUrl

    fun createGuest(): String = call("/api/members", "POST").getString("memberToken")
    fun register(memberToken: String, username: String, password: String) {
        val body = JSONObject().put("username", username).put("password", password)
        call("/api/account", "POST", body, memberToken)
    }
    fun login(token: String, username: String, password: String, device: String? = null): Pair<String, String> {
        val body = JSONObject().put("username", username).put("password", password)
        if (!device.isNullOrBlank()) body.put("device", device)
        val response = call("/api/sessions", "POST", body, token)
        return response.getString("memberToken") to response.optString("device")
    }
    fun listRooms(): List<RoomItem> {
        val items = call("/api/rooms").optJSONArray("items") ?: JSONArray()
        return (0 until items.length()).map { i ->
            val x = items.getJSONObject(i)
            RoomItem(x.getString("id"), x.optString("name"), x.optString("description"), x.optInt("onlineCount"), x.optInt("capacity"))
        }
    }
    fun createRoom(name: String): String {
        val body = JSONObject().put("name", name).put("description", "由 Alisten Android 创建")
        return call("/api/rooms", "POST", body).getString("id")
    }
    fun roomTicket(memberToken: String, roomId: String): String =
        call("/api/rooms/$roomId/tickets", "POST", JSONObject(), memberToken).getString("ticket")

    fun searchKugou(ticket: String, keyword: String): List<SongItem> {
        val url = (baseUrl + "/api/room/search/tracks").toHttpUrl().newBuilder()
            .addQueryParameter("source", "kugou")
            .addQueryParameter("keyword", keyword)
            .addQueryParameter("page", "1")
            .addQueryParameter("pageSize", "30")
            .build()
        val request = Request.Builder().url(url).header("Authorization", "Bearer $ticket").get().build()
        client.newCall(request).execute().use { response ->
            val text = response.body?.string().orEmpty()
            if (!response.isSuccessful) throw IOException(errorMessage(text, response.code))
            val items = JSONObject(text).optJSONArray("items") ?: JSONArray()
            return (0 until items.length()).map { i ->
                val item = items.getJSONObject(i)
                val track = item.getJSONObject("track")
                val meta = item.getJSONObject("meta")
                SongItem(track.getString("source"), track.getString("id"), meta.optString("title"),
                    meta.optString("artist"), meta.optString("album"), meta.optString("coverUrl"), meta.optLong("durationMs"))
            }
        }
    }
    fun searchKugouPlaylists(ticket: String, keyword: String): List<PlaylistItem> {
        val url = (baseUrl + "/api/room/search/playlists").toHttpUrl().newBuilder()
            .addQueryParameter("source", "kugou")
            .addQueryParameter("keyword", keyword)
            .addQueryParameter("page", "1")
            .addQueryParameter("pageSize", "20")
            .build()
        val request = Request.Builder().url(url).header("Authorization", "Bearer $ticket").get().build()
        client.newCall(request).execute().use { response ->
            val text = response.body?.string().orEmpty()
            if (!response.isSuccessful) throw IOException(errorMessage(text, response.code))
            val items = JSONObject(text).optJSONArray("items") ?: JSONArray()
            return (0 until items.length()).mapNotNull { i ->
                val item = items.optJSONObject(i) ?: return@mapNotNull null
                PlaylistItem(
                    item.optString("source", "kugou"), item.optString("id"), item.optString("name"),
                    item.optString("coverUrl"), item.optString("creator"), item.optString("description"),
                    item.optInt("trackCount"), item.optInt("playCount")
                )
            }
        }
    }

    fun kugouPlaylistTracks(ticket: String, playlistId: String): List<SongItem> {
        val url = (baseUrl + "/api/room/playlists").toHttpUrl().newBuilder()
            .addPathSegment("kugou")
            .addPathSegment(playlistId)
            .addPathSegment("tracks")
            .build()
        val request = Request.Builder().url(url).header("Authorization", "Bearer $ticket").get().build()
        client.newCall(request).execute().use { response ->
            val text = response.body?.string().orEmpty()
            if (!response.isSuccessful) throw IOException(errorMessage(text, response.code))
            val items = JSONObject(text).optJSONArray("items") ?: JSONArray()
            return (0 until items.length()).mapNotNull { i -> parseSongSummary(items.optJSONObject(i)) }
        }
    }

    private fun parseSongSummary(item: JSONObject?): SongItem? {
        if (item == null) return null
        val track = item.optJSONObject("track") ?: return null
        val meta = item.optJSONObject("meta") ?: return null
        return SongItem(
            track.optString("source"), track.optString("id"), meta.optString("title"),
            meta.optString("artist"), meta.optString("album"), meta.optString("coverUrl"),
            meta.optLong("durationMs")
        )
    }

    fun sendChat(ticket: String, content: String) {
        val body = JSONObject().put("content", content.trim())
        call("/api/room/messages", "POST", body, ticket)
    }

    fun enqueue(ticket: String, song: SongItem) {
        val body = JSONObject().put("track", JSONObject().put("source", song.source).put("id", song.id))
        call("/api/room/queue", "POST", body, ticket)
    }
    private fun resolveMediaURL(raw: String?): String? {
        val value = raw?.trim().orEmpty()
        if (value.isBlank()) return null
        val absolute = if (value.startsWith("https://")) value
            else if (value.startsWith("/")) baseUrl + value
            else if (value.startsWith("http://")) throw IOException("服务器返回了不安全的 HTTP 播放地址")
            else "$baseUrl/$value"
        val parsed = absolute.toHttpUrl()
        require(parsed.isHttps) { "播放地址必须使用 HTTPS" }
        return parsed.toString()
    }

    fun roomState(ticket: String): RoomState {
        val room = call("/api/room", token = ticket).getJSONObject("room")
        val playing = room.optJSONObject("nowPlaying")
        val current = playing?.optJSONObject("entry")
        val meta = current?.optJSONObject("meta")
        val track = current?.optJSONObject("track")
        val now = if (meta != null && track != null) SongItem(track.optString("source"), track.optString("id"),
            meta.optString("title"), meta.optString("artist"), meta.optString("album"), meta.optString("coverUrl"),
            meta.optLong("durationMs")) else null
        val waitingJson = room.optJSONArray("waiting") ?: JSONArray()
        val waiting = (0 until waitingJson.length()).map { i ->
            val entry = waitingJson.getJSONObject(i)
            val m = entry.getJSONObject("meta")
            QueueItem(entry.optString("id"), m.optString("title"), m.optString("artist"), entry.getJSONObject("track").optString("source"))
        }
        return RoomState(room.getJSONObject("room").optString("name"), now, resolveMediaURL(playing?.optString("mediaUrl")), waiting)
    }
    private fun errorMessage(text: String, code: Int): String =
        runCatching { JSONObject(text).optJSONObject("error")?.optString("message") }.getOrNull()
            ?.takeIf { it.isNotBlank() } ?: "服务器请求失败：HTTP $code"
}
