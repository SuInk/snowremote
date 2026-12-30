package com.anyremote.app.core

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.SharedPreferences
import android.net.Uri
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.browser.customtabs.CustomTabsIntent
import androidx.credentials.CredentialManager
import androidx.credentials.CustomCredential
import androidx.credentials.GetCredentialRequest
import androidx.credentials.exceptions.GetCredentialCancellationException
import androidx.credentials.exceptions.GetCredentialException
import androidx.credentials.exceptions.NoCredentialException
import com.google.android.libraries.identity.googleid.GetSignInWithGoogleOption
import com.google.android.libraries.identity.googleid.GoogleIdTokenCredential
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import mobilecore.Core
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

// The AnyRemote account (username and password). The Go core does the signing and keeps the account's
// device list, so phones and computers on one account connect without a pairing code or a separate approval.


@Serializable
data class AccountDevice(
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("device_name") val name: String = "",
    val platform: String = "",
    @SerialName("last_seen") val lastSeen: Long = 0,
    @SerialName("is_self") val isSelf: Boolean = false,
) {
    val isPhone: Boolean get() = platform == "ios" || platform == "android"
}

@Serializable
data class AccountStatus(
    @SerialName("account_id") val accountId: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("device_status") val deviceStatus: String = "",
    @SerialName("approval_code") val approvalCode: String = "",
    val usernames: List<String> = emptyList(),
    val identities: List<AccountIdentity> = emptyList(),
    val devices: List<AccountDevice> = emptyList(),
    /// The way this phone signed in ("github", …); "" when not known.
    val provider: String = "",
    /// Set, and nothing else, when a sign-in's way has no account yet: the phone is not signed in.
    @SerialName("new_way") val newWay: NewWay? = null,
    /// The way AccountModel.useExisting's sign-in added, or why it couldn't be.
    val linked: String = "",
    /// The account's nickname, or a name its sign-ins give; nameSet when it isn't such a fallback.
    val name: String = "",
    @SerialName("name_set") val nameSet: Boolean = false,
    /// The account's picture: AccountModel.profile holds it once fetched.
    @SerialName("avatar_url") val avatarUrl: String = "",
    @SerialName("link_error") val linkError: String = "",
    /// Set when binding a way to sign in found that it is another account's: nothing was added.
    val merge: MergeOffer? = null,
) {
    val active: Boolean get() = deviceStatus == "active"

    /// The account's sign-in with provider ("password", "github", "google", "apple"), if any.
    fun identity(provider: String): AccountIdentity? = identities.firstOrNull { it.provider == provider }
}

/// A way to sign in that no account has yet; label is whose it is (an address or a name).
@Serializable
data class NewWay(val provider: String = "", val label: String = "")

/// The other account, which can be merged into this one.
@Serializable
data class MergeOffer(val provider: String = "", val identities: List<AccountIdentity> = emptyList(), val devices: List<String> = emptyList())

/// A way to sign in to the account (account.IdentitySummary).
@Serializable
data class AccountIdentity(
    val id: String = "",
    val provider: String = "",
    val email: String? = null,
    val username: String? = null,
) {
    /// What to show under the provider's name.
    val detail: String get() = username?.takeIf { it.isNotEmpty() } ?: email?.takeIf { it.isNotEmpty() } ?: "已绑定"
}

/// How the account service can be signed in to (account.Providers), as far as the app uses it.
@Serializable
data class SignInProviders(
    val github: GitHubProvider? = null,
    @SerialName("apple_web") val appleWeb: GitHubProvider? = null,
    val google: Boolean = false,
    @SerialName("google_clients") val googleClients: GoogleClients? = null,
    val discord: GitHubProvider? = null,
    val vercel: GitHubProvider? = null,
    val passkey: Boolean = false,
) {
    @Serializable
    data class GitHubProvider(@SerialName("client_id") val clientId: String = "")

    @Serializable
    data class GoogleClients(@SerialName("web_client_id") val webClientId: String = "")

    val gitHubOn: Boolean get() = !github?.clientId.isNullOrEmpty()
    val discordOn: Boolean get() = !discord?.clientId.isNullOrEmpty()
    val vercelOn: Boolean get() = !vercel?.clientId.isNullOrEmpty()
    /// Sign in with Apple through Apple's web page (the account service's Services ID).
    val appleOn: Boolean get() = !appleWeb?.clientId.isNullOrEmpty()
    /// Credential Manager needs the "Web application" client's ID; without it Google is off here.
    val googleWebClientId: String? get() = googleClients?.webClientId?.takeIf { google && it.isNotEmpty() }
}

@Serializable
data class PendingApproval(
    val id: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("device_name") val name: String = "",
    val platform: String = "",
    val code: String = "",
)

/// What the 账号 screens show, and the calls behind them. Every core call goes to the network, so each
/// runs off the main thread and lands back here.
class AccountModel(private val core: Core?, private val prefs: SharedPreferences, private val scope: CoroutineScope) {
    /// Signed in on this phone (it may still be waiting to be let in).
    var sessionAccountId by mutableStateOf<String?>(null)
        private set
    var signedIn by mutableStateOf(false)
        private set

    /// Debug builds only: signed in to an account with no computer on it, without asking the service.
    fun testSignedIn() {
        signedIn = true
        status = AccountStatus(deviceStatus = "active")
    }

    var username by mutableStateOf("")
        private set
    var status by mutableStateOf<AccountStatus?>(null)
    var approvals by mutableStateOf<List<PendingApproval>>(emptyList())
        private set
    var busy by mutableStateOf(false)
        private set
    var error by mutableStateOf<String?>(null)
    var remindTailscale by mutableStateOf(false)
    private var tailscaleRemindDismissed = false

    fun dismissTailscaleRemind() {
        remindTailscale = false
        tailscaleRemindDismissed = true
    }
    /// The way just signed in with has no account yet: the sign-in page asks whether there is one.
    var newWay by mutableStateOf<NewWay?>(null)
        private set
    /// … and there is: the next sign-in, the old way, adds it to that account.
    var usingExisting by mutableStateOf(false)
        private set
    /// What such a sign-in did, to say once.
    var linkResult by mutableStateOf<LinkResult?>(null)
    /// The way just bound is another account's: asks whether to merge the two.
    var mergeOffer by mutableStateOf<MergeOffer?>(null)
    /// The way this phone signed in last: the sign-in page marks it 上次使用.
    var lastWay by mutableStateOf(prefs.getString(KEY_WAY, "") ?: "")
        private set

    /// The new way was added to the account (error empty), or why not.
    class LinkResult(val provider: String, val error: String)

    /// The ways the service takes besides a password (null: not known, so no buttons).
    var providers by mutableStateOf<SignInProviders?>(null)
    /// The service couldn't be asked which ways it takes: the sign-in sheet offers 重试.
    var providersFailed by mutableStateOf(false)
        private set
    /// "github" or "google" while that sign-in is under way (its page or picker open, or the call out).
    var oauthInFlight by mutableStateOf<String?>(null)
        private set
    /// Something is under way: the sign-in buttons wait.
    val working: Boolean get() = busy || oauthInFlight != null
    /// GitHub's or Apple's page is open in a Custom Tab, waiting for the anyremote://auth/… link back.
    private var gitHubWaiting = false
    /// The GitHub page out is to add GitHub to the signed-in account, not to sign in.
    private var linking = false
    private var leftForBrowser = false

    /// The nickname, the picture and the sign-ins so far (AccountProfile.kt).
    val profile = AccountProfile(this, core, scope)

    /// Signed in, but no device on the account has let this phone in yet.
    val pending: Boolean get() = signedIn && status?.let { !it.active } == true
    private var poll: Job? = null
    private var foreground = false
    private var providersAt = 0L

    init {
        prefs.getString("signInProviders", null)?.let { raw ->
            providers = runCatching { json.decodeFromString(SignInProviders.serializer(), raw) }.getOrNull()
        }
        SessionVault.load(prefs)?.let { raw ->
            if (core != null && runCatching { core!!.accountRestore(raw) }.isSuccess) {
                sessionAccountId = runCatching { json.parseToJsonElement(raw).jsonObject["account_id"]?.jsonPrimitive?.content }.getOrNull()
                signedIn = true
                username = prefs.getString(KEY_USER, "") ?: ""
            }
        }
        if (!signedIn) loadProviders()
    }

    /// The core sends the sign-in whenever it changes (a refresh token works once): keep the newest.
    fun onSession(payload: String) {
        if (payload.isBlank() || payload == "null") {
            SessionVault.clear(prefs)
            sessionAccountId = null
            prefs.edit().remove(KEY_USER).apply()
            signedIn = false
            status = null
            approvals = emptyList()
            return
        }
        SessionVault.save(prefs, payload)
        sessionAccountId = runCatching { json.parseToJsonElement(payload).jsonObject["account_id"]?.jsonPrimitive?.content }.getOrNull()
        val user = runCatching { json.parseToJsonElement(payload).jsonObject["username"]?.jsonPrimitive?.content }.getOrNull()
        if (!user.isNullOrEmpty()) {
            username = user
            prefs.edit().putString(KEY_USER, user).apply()
        }
        signedIn = true
    }

    fun becameActive() {
        foreground = true
        startPolling()
    }

    fun wentToBackground() {
        foreground = false
        poll?.cancel()
        poll = null
    }

    /// While waiting to be let in, checks often; once on the account, looks for devices asking to join.
    private fun startPolling() {
        poll?.cancel()
        if (!signedIn || !foreground) return
        poll = scope.launch {
            while (isActive && signedIn && foreground) {
                load(quiet = true)
                delay(if (pending) 4_000 else 30_000)
            }
        }
    }

    fun refresh() {
        scope.launch { load(quiet = false) }
    }

    private suspend fun load(quiet: Boolean) {
        val c = core ?: return
        if (!signedIn) return
        io { c.accountStatusJSON() }.onSuccess { s ->
            val st = json.decodeFromString(AccountStatus.serializer(), s)
            status = st
            rememberWay(st.provider)
            (st.usernames.firstOrNull() ?: st.identities.firstNotNullOfOrNull { it.email?.takeIf { e -> e.isNotEmpty() } })?.let { username = it }
            approvals = if (st.active) {
                io { c.accountApprovalsJSON() }.map { json.decodeFromString(ListSerializer(PendingApproval.serializer()), it) }.getOrDefault(approvals)
            } else {
                emptyList()
            }
            profile.loadSignIns(st.active)
        }.onFailure { if (!quiet) error = it.message }
    }

    fun signIn(user: String, password: String, register: Boolean, done: () -> Unit = {}) {
        val c = core ?: return
        call({
            if (register) c.accountRegister(ACCOUNT_SERVICE, user.trim(), password) else c.accountSignIn(ACCOUNT_SERVICE, user.trim(), password)
        }) { s ->
            signedInWith(s)
            done()
        }
    }

    /// A sign-in answered AccountStatus JSON: on the account (maybe still waiting to be let in).
    private fun signedInWith(s: String) {
        val st = json.decodeFromString(AccountStatus.serializer(), s)
        st.newWay?.let {
            newWay = it
            usingExisting = false
            return
        }
        if (st.linked.isNotEmpty()) linkResult = LinkResult(st.linked, "")
        else if (st.linkError.isNotEmpty()) linkResult = LinkResult(newWay?.provider.orEmpty(), st.linkError)
        newWay = null
        usingExisting = false
        rememberWay(st.provider)
        status = st
        signedIn = true
        if (!tailscaleRemindDismissed) remindTailscale = true
        startPolling()
    }

    private fun rememberWay(provider: String) {
        if (provider.isEmpty() || provider == lastWay) return
        lastWay = provider
        prefs.edit().putString(KEY_WAY, provider).apply()
    }

    /// 第一次用: makes the account for the way just signed in with.
    fun createNew() {
        val c = core ?: return
        call({ c.accountCreateNew() }) { signedInWith(it) }
    }

    /// 以前用过: back to the ways to sign in; the next one also adds the new way.
    fun useExisting() {
        core?.accountUseExisting()
        error = null
        usingExisting = true
    }

    /// 返回: from the old way's page to the question, from the question to the ways.
    fun leaveNewWay() {
        error = null
        if (usingExisting) usingExisting = false else forgetNewWay()
    }

    /// The sign-in was given up.
    fun forgetNewWay() {
        if (newWay == null) return
        newWay = null
        usingExisting = false
        val c = core ?: return
        scope.launch { io { c.accountForgetNewWay() } } // it waits for a call under way
    }

    fun loadProviders(force: Boolean = false) {
        val c = core ?: return
        val now = System.currentTimeMillis()
        if (!force && providers != null && providersAt > 0 && now - providersAt < 300_000L) return
        providersFailed = false
        scope.launch {
            io { c.accountProvidersJSON(ACCOUNT_SERVICE) }
                .mapCatching { raw -> json.decodeFromString(SignInProviders.serializer(), raw) to raw }
                .onSuccess { (p, raw) ->
                    providers = p
                    providersAt = System.currentTimeMillis()
                    prefs.edit().putString("signInProviders", raw).apply()
                }
                .onFailure { if (providers == null) providersFailed = true }
        }
    }

    /// Opens GitHub's page in a Custom Tab; GitHub's answer comes back as an anyremote://auth/github link.
    fun signInWithGitHub(context: Context, link: Boolean = false) {
        val c = core ?: return
        openWebSignIn(context, "github", link) { c.accountGitHubBegin(ACCOUNT_SERVICE) }
    }

    /// Opens Apple's page in a Custom Tab; the account service passes Apple's answer back as an
    /// anyremote://auth/apple link.
    fun signInWithApple(context: Context, link: Boolean = false) {
        val c = core ?: return
        openWebSignIn(context, "apple", link) { c.accountAppleBegin(ACCOUNT_SERVICE) }
    }

    /// Discord's page; it ends on anyremote://auth/discord.
    fun signInWithDiscord(context: Context, link: Boolean = false) {
        val c = core ?: return
        openWebSignIn(context, "discord", link) { c.accountDiscordBegin(ACCOUNT_SERVICE) }
    }

    /// Vercel's page; it ends on anyremote://auth/vercel.
    fun signInWithVercel(context: Context, link: Boolean = false) {
        val c = core ?: return
        openWebSignIn(context, "vercel", link) { c.accountCodeBegin(ACCOUNT_SERVICE, "vercel") }
    }

    /// The account service's passkey page, in a Custom Tab (Chrome does the passkey); it ends on
    /// anyremote://auth/passkey.
    fun signInWithPasskey(context: Context) {
        val c = core ?: return
        openWebSignIn(context, "passkey", false) { c.accountPasskeyBegin(ACCOUNT_SERVICE, false) }
    }

    /// The page that adds a passkey to the signed-in account; it ends on anyremote://auth/passkey?linked=1.
    fun addPasskey(context: Context) {
        val c = core ?: return
        openWebSignIn(context, "passkey", true) { c.accountPasskeyAddURL() }
    }

    /// The anyremote://auth/<provider> link a Discord, Vercel or passkey page ended on.
    fun finishLink(provider: String, link: String) {
        val c = core ?: return
        finishWebSignIn(provider) { linkIt ->
            when {
                provider == "passkey" && linkIt -> c.accountStatusJSON() // the page added it: read the account
                provider == "discord" && linkIt -> c.accountDiscordLink(link)
                provider == "discord" -> c.accountDiscordFinish(ACCOUNT_SERVICE, link)
                linkIt -> c.accountCodeLink(link)
                else -> c.accountCodeFinish(ACCOUNT_SERVICE, link)
            }
        }
    }

    private fun openWebSignIn(context: Context, provider: String, link: Boolean, begin: () -> String) {
        if (working) return
        linking = link
        oauthInFlight = provider
        error = null
        scope.launch {
            io { begin() }
                .onSuccess { url ->
                    try {
                        CustomTabsIntent.Builder().setShowTitle(true).build().launchUrl(context, Uri.parse(url))
                        gitHubWaiting = true
                        leftForBrowser = false
                    } catch (e: ActivityNotFoundException) {
                        error = "这台手机上没有能打开登录页面的浏览器"
                        giveUpOAuth()
                    }
                }
                .onFailure {
                    error = it.message ?: "出错了"
                    giveUpOAuth()
                }
        }
    }

    /// The anyremote://auth/github link GitHub's page ended on.
    fun finishGitHub(link: String) {
        val c = core ?: return
        finishWebSignIn("github") { linkIt ->
            if (linkIt) c.accountGitHubLink(link) else c.accountGitHubFinish(ACCOUNT_SERVICE, link)
        }
    }

    /// The anyremote://auth/apple link the account service sent Apple's answer back on.
    fun finishApple(link: String) {
        val c = core ?: return
        finishWebSignIn("apple") { linkIt ->
            if (linkIt) c.accountAppleLinkFinish(link) else c.accountAppleFinish(ACCOUNT_SERVICE, link)
        }
    }

    private fun finishWebSignIn(provider: String, finish: (Boolean) -> String) {
        gitHubWaiting = false
        oauthInFlight = provider
        error = null
        scope.launch {
            val linkIt = linking
            linking = false
            io { finish(linkIt) }
                .onSuccess { if (linkIt) linked(it) else signedInWith(it) }
                .onFailure { e -> e.message.takeIf { it != CANCELED }?.let { error = it } }
            oauthInFlight = null
        }
    }

    /// The app went behind another (the Custom Tab, most likely).
    fun paused() {
        if (gitHubWaiting) leftForBrowser = true
    }

    /// Back in the app. A GitHub link back arrives before this (onNewIntent); coming back without one
    /// means the page was closed: the sign-in was given up, which needs no error.
    fun resumed() {
        if (gitHubWaiting && leftForBrowser) giveUpOAuth()
    }

    /// Google's account picker (Credential Manager), then the ID token to the account service.
    fun signInWithGoogle(context: Context, link: Boolean = false) {
        val c = core ?: return
        val clientId = providers?.googleWebClientId ?: return
        if (working) return
        oauthInFlight = "google"
        error = null
        scope.launch {
            val option = GetSignInWithGoogleOption.Builder(clientId)
                .setNonce(c.accountGoogleNonce())
                .build()
            val request = GetCredentialRequest.Builder().addCredentialOption(option).build()
            val idToken = try {
                val cred = CredentialManager.create(context).getCredential(context, request).credential
                if (cred is CustomCredential && cred.type == GoogleIdTokenCredential.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL) {
                    GoogleIdTokenCredential.createFrom(cred.data).idToken
                } else {
                    error = "Google 没有给出登录凭据，请重试"
                    null
                }
            } catch (e: GetCredentialCancellationException) {
                null
            } catch (e: NoCredentialException) {
                Log.w("AccountModel", "google sign-in no credential: ${e.type} ${e.errorMessage}", e)
                val detail = e.errorMessage?.toString()?.trim()?.takeIf { it.isNotEmpty() }
                error = if (detail != null) "无法使用 Google 登录：$detail" else "无法使用 Google 登录（请确认手机已启用 Google 服务并登录账号）"
                null
            } catch (e: GetCredentialException) {
                Log.w("AccountModel", "google sign-in failed: ${e.type} ${e.errorMessage}", e)
                val detail = e.errorMessage?.toString()?.trim()?.takeIf { it.isNotEmpty() }
                error = "Google 登录没有完成" + (detail?.let { "：$it" } ?: "")
                null
            }
            if (idToken == null) {
                giveUpOAuth()
                return@launch
            }
            io { if (link) c.accountGoogleLink(idToken) else c.accountGoogleSignIn(ACCOUNT_SERVICE, idToken) }
                .onSuccess { if (link) linked(it) else signedInWith(it) }
                .onFailure { e -> e.message.takeIf { it != CANCELED }?.let { error = it } }
            oauthInFlight = null
        }
    }

    /// A Link call answered the account as it is now.
    private fun linked(s: String) {
        val st = json.decodeFromString(AccountStatus.serializer(), s)
        status = st
        mergeOffer = st.merge
    }

    /// 合并: the other account's ways to sign in and its devices move to this one.
    fun merge() {
        val c = core ?: return
        call({ c.accountMerge() }) { linked(it) }
    }

    /// 注销账号: deletes the account for good; every device on it is signed out.
    fun deleteAccount() {
        val c = core ?: return
        call({ c.accountDelete() }) {
            poll?.cancel()
            signedIn = false
            status = null
            approvals = emptyList()
            username = ""
            lastWay = ""
            prefs.edit().remove(KEY_WAY).apply()
        }
    }

    /// Removes a way to sign in (the last one can't go).
    fun unlink(i: AccountIdentity) {
        val c = core ?: return
        call({ c.accountUnlink(i.id) }) { linked(it) }
    }

    /// Gives an account made with GitHub or Google a username and password too.
    fun linkPassword(user: String, password: String, done: () -> Unit) {
        val c = core ?: return
        call({ c.accountLinkPassword(user.trim(), password) }) {
            linked(it)
            if (mergeOffer == null) {
                username = user.trim()
                prefs.edit().putString(KEY_USER, username).apply()
            }
            done()
        }
    }

    private fun giveUpOAuth() {
        linking = false
        gitHubWaiting = false
        leftForBrowser = false
        oauthInFlight = null
        core?.accountOAuthCancel()
    }

    fun approve(a: PendingApproval) {
        val c = core ?: return
        call({ c.accountApprove(a.id) }) {
            approvals = approvals - a
            refresh()
        }
    }

    fun deny(a: PendingApproval) {
        val c = core ?: return
        call({ c.accountDeny(a.id) }) { approvals = approvals - a }
    }

    fun removeDevice(d: AccountDevice) = removeDeviceById(d.deviceId)

    fun removeDeviceById(deviceId: String, onDone: (String?) -> Unit = {}) {
        val c = core ?: run { onDone(null); return }
        status = status?.copy(devices = status?.devices.orEmpty().filterNot { it.deviceId == deviceId })
        scope.launch {
            val res = withContext(Dispatchers.IO) { runCatching { c.accountRemoveDevice(deviceId) } }
            refresh()
            onDone(res.exceptionOrNull()?.message)
        }
    }

    fun changePassword(old: String, new: String, done: () -> Unit) {
        val c = core ?: return
        call({ c.accountChangePassword(old, new) }) { done() }
    }

    fun signOut() {
        val c = core ?: return
        poll?.cancel()
        call({ c.accountSignOut() }, always = {
            signedIn = false
            status = null
            approvals = emptyList()
        }) {}
    }

    /// Runs a network call with the spinner on; shows its error, or hands its answer on.
    internal fun <T> call(f: () -> T, always: () -> Unit = {}, ok: (T) -> Unit) {
        if (working) return
        busy = true
        error = null
        scope.launch {
            val r = io(f)
            busy = false
            always()
            r.onSuccess(ok).onFailure { error = it.message ?: "出错了" }
        }
    }

    internal suspend fun <T> io(f: () -> T): Result<T> = withContext(Dispatchers.IO) { runCatching(f) }

    private companion object {
        const val KEY_USER = "accountUser"
        const val KEY_WAY = "lastSignInWay"
        /// oauth.ErrCanceled's wording: a sign-in given up on shows no error.
        const val CANCELED = "已取消登录"
    }
}

/// Keeps the sign-in encrypted with a key that never leaves the phone's Keystore.
internal object SessionVault {
    private const val ALIAS = "anyremote-account"
    private const val KEY = "accountSession"

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        gen.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .build(),
        )
        return gen.generateKey()
    }

    fun save(prefs: SharedPreferences, plain: String, slot: String = KEY): Boolean =
        runCatching {
            val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, key()) }
            val sealed = c.iv + c.doFinal(plain.toByteArray())
            val editor = prefs.edit().putString(slot, Base64.encodeToString(sealed, Base64.NO_WRAP))
            if (slot == KEY) { editor.apply(); true } else editor.commit()
        }.getOrDefault(false)

    fun load(prefs: SharedPreferences, slot: String = KEY): String? = runCatching {
        val sealed = Base64.decode(prefs.getString(slot, null) ?: return null, Base64.NO_WRAP)
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, sealed, 0, 12)) }
        String(c.doFinal(sealed, 12, sealed.size - 12))
    }.getOrNull()

    fun clear(prefs: SharedPreferences) = prefs.edit().remove(KEY).apply()
}
