package moe.dihe.alisten

import android.content.Context
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey

class SessionStore(context: Context) {
    private val masterKey = MasterKey.Builder(context)
        .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
        .build()
    private val prefs = EncryptedSharedPreferences.create(
        context, "alisten_session", masterKey,
        EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
        EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM
    )
    fun getToken() = prefs.getString("member_token", null)
    fun saveToken(token: String) { prefs.edit().putString("member_token", token).apply() }
    fun getDevice() = prefs.getString("login_device", null)
    fun saveDevice(device: String) { prefs.edit().putString("login_device", device).apply() }
    fun getServer() = prefs.getString("server_url", null)
    fun saveServer(server: String) { prefs.edit().putString("server_url", server).apply() }
    fun clear() { prefs.edit().remove("member_token").apply() }
}
