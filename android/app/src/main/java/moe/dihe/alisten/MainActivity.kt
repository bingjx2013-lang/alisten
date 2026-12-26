package moe.dihe.alisten

import android.os.Bundle
import android.content.ComponentName
import android.net.Uri
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import java.util.concurrent.Executor
import com.google.common.util.concurrent.ListenableFuture
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class MainActivity : ComponentActivity() {
    private lateinit var store: SessionStore
    private var controller: MediaController? = null
    private var controllerFuture: ListenableFuture<MediaController>? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        store = SessionStore(this)
        val token = SessionToken(this, ComponentName(this, PlaybackService::class.java))
        val future = MediaController.Builder(this, token).buildAsync()
        controllerFuture = future
        future.addListener({
            runCatching { controller = future.get() }
        }, Executor { it.run() })
        setContent { MaterialTheme(colorScheme = darkColorScheme()) {
            AlistenApp(
                initialToken = store.getToken(),
                initialDevice = store.getDevice(),
                initialServer = store.getServer(),
                onSaveToken = store::saveToken,
                onSaveDevice = store::saveDevice,
                onSaveServer = store::saveServer,
                onClearToken = store::clear,
                onPlay = { url, song ->
                    val metadata = MediaMetadata.Builder()
                        .setTitle(song.title)
                        .setArtist(song.artist)
                        .apply { song.cover.takeIf { it.startsWith("https://") }?.let { setArtworkUri(Uri.parse(it)) } }
                        .build()
                    val item = MediaItem.Builder().setUri(url).setMediaMetadata(metadata).build()
                    controller?.setMediaItem(item)
                    controller?.prepare()
                    controller?.play()
                }
            )
        } }
    }
    override fun onDestroy() {
        controllerFuture?.let { MediaController.releaseFuture(it) }
        controller = null
        controllerFuture = null
        super.onDestroy()
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
private fun AlistenApp(
    initialToken: String?,
    initialDevice: String?,
    initialServer: String?,
    onSaveToken: (String) -> Unit,
    onSaveDevice: (String) -> Unit,
    onSaveServer: (String) -> Unit,
    onClearToken: () -> Unit,
    onPlay: (String, SongItem) -> Unit
) {
    val scope = rememberCoroutineScope()
    var server by remember { mutableStateOf(initialServer.orEmpty()) }
    var device by remember { mutableStateOf(initialDevice.orEmpty()) }
    var token by remember { mutableStateOf(initialToken.orEmpty()) }
    var ticket by remember { mutableStateOf("") }
    var roomId by remember { mutableStateOf("") }
    var roomName by remember { mutableStateOf("") }
    var username by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var registerMode by remember { mutableStateOf(false) }
    var keyword by remember { mutableStateOf("") }
    var searchPlaylists by remember { mutableStateOf(false) }
    var playlists by remember { mutableStateOf(emptyList<PlaylistItem>()) }
    var selectedPlaylist by remember { mutableStateOf<PlaylistItem?>(null) }
    var chatDraft by remember { mutableStateOf("") }
    var newRoomName by remember { mutableStateOf("") }
    var rooms by remember { mutableStateOf(emptyList<RoomItem>()) }
    var songs by remember { mutableStateOf(emptyList<SongItem>()) }
    var state by remember { mutableStateOf<RoomState?>(null) }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var api by remember { mutableStateOf<AlistenApi?>(null) }

    DisposableEffect(ticket, roomId, api) {
        val client = api
        val activeTicket = ticket
        val activeRoom = roomId
        val socket = if (client != null && activeTicket.isNotBlank() && activeRoom.isNotBlank()) {
            AlistenRoomSocket(
                client.serverBaseUrl(),
                activeRoom,
                activeTicket,
                onState = { snapshot -> state = snapshot; error = "" },
                onError = { message -> error = message }
            ).also { it.connect() }
        } else null
        onDispose { socket?.close() }
    }

    Scaffold(
        topBar = { TopAppBar(title = { Text("Alisten", fontWeight = FontWeight.Bold) }, actions = {
            if (token.isNotBlank()) TextButton(onClick = { token = ""; ticket = ""; onClearToken() }) { Text("退出") }
        }) },
        bottomBar = { if (ticket.isNotBlank()) NavigationBar {
            NavigationBarItem(selected = true, onClick = { }, icon = { Text("♫") }, label = { Text("房间") })
        } }
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (ticket.isBlank()) {
                Text("连接服务器", style = MaterialTheme.typography.titleLarge)
                OutlinedTextField(server, { server = it }, label = { Text("服务器 HTTPS 地址") }, placeholder = { Text("https://your-alisten-domain") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
                OutlinedTextField(username, { username = it }, label = { Text("用户名") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
                OutlinedTextField(password, { password = it }, label = { Text(if (registerMode) "设置密码（8–128 位）" else "密码（可留空使用游客）") }, modifier = Modifier.fillMaxWidth(), singleLine = true, visualTransformation = PasswordVisualTransformation())
                Button(enabled = !busy && (!registerMode || (username.isNotBlank() && password.length in 8..128)), onClick = {
                    busy = true; error = ""
                    val serverValue = server
                    val userValue = username
                    val passValue = password
                    scope.launch { 
                        try {
                            val client = withContext(Dispatchers.IO) { AlistenApi(serverValue) }
                            val hasCredentials = userValue.isNotBlank() && passValue.isNotBlank()
                            val member = if (hasCredentials || token.isBlank()) withContext(Dispatchers.IO) { client.createGuest() } else token
                            if (hasCredentials && registerMode) {
                                require(passValue.length in 8..128) { "密码长度必须为 8–128 位" }
                                withContext(Dispatchers.IO) { client.register(member, userValue, passValue) }
                                token = member
                                onSaveToken(member)
                                registerMode = false
                            } else if (hasCredentials) {
                                val login = withContext(Dispatchers.IO) { client.login(member, userValue, passValue, device.takeIf { it.isNotBlank() }) }
                                token = login.first; device = login.second
                                onSaveToken(login.first); onSaveDevice(login.second)
                            } else {
                                token = member
                                onSaveToken(member)
                            }
                            api = client; onSaveServer(serverValue)
                            rooms = withContext(Dispatchers.IO) { client.listRooms() }
                        } catch (e: Exception) { error = e.message ?: "连接失败" }
                        finally { busy = false }
                    }
                }, modifier = Modifier.fillMaxWidth()) { Text(if (busy) "连接中…" else if (registerMode) "创建账号" else "登录 / 游客进入") }
                TextButton(enabled = !busy, onClick = { registerMode = !registerMode }) {
                    Text(if (registerMode) "已有账号？切换登录" else "没有账号？创建账号")
                }
                if (rooms.isNotEmpty()) {
                    Text("选择房间", style = MaterialTheme.typography.titleMedium)
                    LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        items(rooms) { room -> Card(onClick = {
                            val client = api ?: return@Card
                            busy = true
                            scope.launch {
                                try {
                                    val newTicket = withContext(Dispatchers.IO) { client.roomTicket(token, room.id) }
                                    ticket = newTicket; roomId = room.id; roomName = room.name
                                    state = withContext(Dispatchers.IO) { client.roomState(newTicket) }
                                } catch (e: Exception) { error = e.message ?: "进入房间失败" }
                                finally { busy = false }
                            }
                        }) { Column(Modifier.padding(14.dp)) {
                            Text(room.name, fontWeight = FontWeight.SemiBold)
                            Text("${room.online}/${room.capacity} 人在线 · ${room.description}", style = MaterialTheme.typography.bodySmall)
                        } } }
                    }
                }
                OutlinedTextField(newRoomName, { newRoomName = it }, label = { Text("新建临时房间名称") }, modifier = Modifier.fillMaxWidth())
                OutlinedButton(enabled = !busy && newRoomName.isNotBlank() && api != null, onClick = {
                    val client = api ?: return@OutlinedButton
                    busy = true
                    scope.launch {
                        try {
                            val id = withContext(Dispatchers.IO) { client.createRoom(newRoomName) }
                            roomId = id
                            val newTicket = withContext(Dispatchers.IO) { client.roomTicket(token, id) }
                            ticket = newTicket; roomName = newRoomName
                            state = withContext(Dispatchers.IO) { client.roomState(newTicket) }
                        } catch (e: Exception) { error = e.message ?: "创建房间失败" }
                        finally { busy = false }
                    }
                }, modifier = Modifier.fillMaxWidth()) { Text("创建临时房间") }
            } else {
                Text(roomName.ifBlank { "房间" }, style = MaterialTheme.typography.titleLarge)
                if (selectedPlaylist == null) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        TextButton(onClick = {
                            searchPlaylists = false
                            playlists = emptyList()
                            songs = emptyList()
                        }) { Text(if (!searchPlaylists) "歌曲 ✓" else "歌曲") }
                        TextButton(onClick = {
                            searchPlaylists = true
                            songs = emptyList()
                            playlists = emptyList()
                        }) { Text(if (searchPlaylists) "歌单 ✓" else "歌单") }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(
                            keyword, { keyword = it },
                            label = { Text(if (searchPlaylists) "搜索酷狗歌单" else "搜索酷狗歌曲") },
                            modifier = Modifier.weight(1f), singleLine = true
                        )
                        Button(enabled = !busy && keyword.isNotBlank(), onClick = {
                            val client = api ?: return@Button
                            busy = true
                            scope.launch {
                                try {
                                    if (searchPlaylists) {
                                        playlists = withContext(Dispatchers.IO) { client.searchKugouPlaylists(ticket, keyword) }
                                    } else {
                                        songs = withContext(Dispatchers.IO) { client.searchKugou(ticket, keyword) }
                                    }
                                } catch (e: Exception) { error = e.message ?: "搜索失败" }
                                finally { busy = false }
                            }
                        }) { Text("搜索") }
                    }
                } else {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        TextButton(onClick = { selectedPlaylist = null; songs = emptyList() }) { Text("返回歌单") }
                        Text(selectedPlaylist?.name.orEmpty(), style = MaterialTheme.typography.titleMedium)
                    }
                }
                state?.nowPlaying?.let { song ->
                    Card(Modifier.fillMaxWidth()) { Column(Modifier.padding(14.dp)) {
                        Text("正在播放", style = MaterialTheme.typography.labelMedium)
                        Text(song.title, fontWeight = FontWeight.Bold)
                        Text(song.artist)
                        state?.mediaUrl?.let { url -> TextButton(onClick = { onPlay(url, song) }) { Text("播放") } }
                    } }
                }
                LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (searchPlaylists && selectedPlaylist == null) {
                        items(playlists) { playlist ->
                            Card(shape = RoundedCornerShape(14.dp), onClick = {
                                val client = api ?: return@Card
                                busy = true
                                scope.launch {
                                    try {
                                        songs = withContext(Dispatchers.IO) { client.kugouPlaylistTracks(ticket, playlist.id) }
                                        selectedPlaylist = playlist
                                    } catch (e: Exception) { error = e.message ?: "读取歌单失败" }
                                    finally { busy = false }
                                }
                            }) {
                                Column(Modifier.fillMaxWidth().padding(12.dp)) {
                                    Text(playlist.name, fontWeight = FontWeight.SemiBold)
                                    Text(
                                        "${playlist.creator} · ${playlist.trackCount} 首 · 播放 ${playlist.playCount}",
                                        style = MaterialTheme.typography.bodySmall
                                    )
                                    if (playlist.description.isNotBlank()) {
                                        Text(playlist.description, style = MaterialTheme.typography.bodySmall, maxLines = 2)
                                    }
                                }
                            }
                        }
                    } else {
                        items(songs) { song ->
                            Card(shape = RoundedCornerShape(14.dp)) {
                                Row(Modifier.fillMaxWidth().padding(12.dp), horizontalArrangement = Arrangement.SpaceBetween) {
                                    Column(Modifier.weight(1f)) {
                                        Text(song.title, fontWeight = FontWeight.SemiBold)
                                        Text("${song.artist} · ${song.album}", style = MaterialTheme.typography.bodySmall)
                                    }
                                    TextButton(onClick = {
                                        val client = api ?: return@TextButton
                                        scope.launch {
                                            try {
                                                withContext(Dispatchers.IO) { client.enqueue(ticket, song) }
                                                state = withContext(Dispatchers.IO) { client.roomState(ticket) }
                                            } catch (e: Exception) { error = e.message ?: "点歌失败" }
                                        }
                                    }) { Text("点歌") }
                                }
                            }
                        }
                    }
                    item { Text("等待队列", style = MaterialTheme.typography.titleSmall) }
                    state?.waiting?.forEach { queueEntry ->
                        item(queueEntry.id) { Text("排队：${queueEntry.title} · ${queueEntry.artist}") }
                    }
                    item { Text("房间聊天", style = MaterialTheme.typography.titleSmall) }
                    items(state?.messages.orEmpty()) { message ->
                        Column(Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                            Text(message.sender, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.secondary)
                            Text(message.content, style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    OutlinedTextField(
                        chatDraft, { chatDraft = it },
                        label = { Text("发送消息") },
                        modifier = Modifier.weight(1f),
                        maxLines = 2,
                        singleLine = false
                    )
                    Button(enabled = !busy && chatDraft.isNotBlank(), onClick = {
                        val client = api ?: return@Button
                        val content = chatDraft.trim()
                        busy = true
                        scope.launch {
                            try {
                                withContext(Dispatchers.IO) { client.sendChat(ticket, content) }
                                chatDraft = ""
                            } catch (e: Exception) { error = e.message ?: "发送消息失败" }
                            finally { busy = false }
                        }
                    }) { Text("发送") }
                }
                OutlinedButton(onClick = {
                    val client = api ?: return@OutlinedButton
                    scope.launch { try { state = withContext(Dispatchers.IO) { client.roomState(ticket) } } catch (e: Exception) { error = e.message ?: "刷新失败" } }
                }, modifier = Modifier.fillMaxWidth()) { Text("刷新房间") }
                TextButton(onClick = { ticket = ""; roomId = ""; songs = emptyList(); playlists = emptyList(); selectedPlaylist = null; state = null }) { Text("离开房间") }
            }
            if (error.isNotBlank()) Text(error, color = MaterialTheme.colorScheme.error)
        }
    }
}
