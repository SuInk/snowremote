package com.anyremote.app.ui

import android.content.Intent
import android.content.res.Configuration
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import android.net.Uri
import android.os.Build
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.RemoteAppLink
import com.anyremote.app.core.appLinks
import com.anyremote.app.core.chat
import com.anyremote.app.core.ChatNotifications
import com.anyremote.app.core.ComputerPlace
import com.anyremote.app.core.tools
import com.anyremote.app.core.files
import com.anyremote.app.stream.PictureInPicture
import com.anyremote.app.stream.streamEvents

class MainActivity : ComponentActivity() {
    private val model: AppModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        // The remote screen's, file sending's and app links' listeners, before any news comes.
        model.streamEvents; model.files; model.appLinks; model.chat
        testConnect(intent) // before handleLink, which replaces the intent
        handleLink(intent)
        setContent {
            AnyRemoteTheme { Root(model) }
        }
    }

    /// Dark mode switched while open (the manifest keeps the activity): the clock and signal follow.
    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        if (model.streaming == null) enableEdgeToEdge()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handleLink(intent)
    }

    /// To a page of another app that this one opens: not leaving for 画中画.
    @Deprecated("Deprecated in Java")
    override fun startActivityForResult(intent: Intent, requestCode: Int, options: Bundle?) {
        PictureInPicture.goingTo()
        @Suppress("DEPRECATION") super.startActivityForResult(intent, requestCode, options)
    }

    override fun onStart() {
        super.onStart()
        model.becameActive()
    }

    override fun onResume() {
        super.onResume()
        model.account.resumed()
    }

    override fun onPause() {
        super.onPause()
        model.account.paused()
    }

    override fun onStop() {
        super.onStop()
        if (!isChangingConfigurations) model.wentToBackground()
    }

    /// anyremote://app/… links (launcher shortcuts, shared links) open that app of a computer;
    /// files from the share sheet go to the computer. Other anyremote:// links just bring the app forward.
    private fun handleLink(intent: Intent?) {
        intent ?: return
        ChatNotifications.consume(this, intent)?.let { host ->
            setIntent(Intent(Intent.ACTION_MAIN))
            if (model.connection.connected && model.connection.host.hostId == host) {
                model.streaming = null
                model.tools.chatSheet = true
            } else {
                model.computers.first.firstOrNull { it.id == host }?.let {
                    model.streaming = null
                    model.open(ComputerPlace.CHAT, it)
                }
            }
            return
        }
        // A sign-in's answer: anyremote://auth/<github|apple|discord|vercel|passkey>?…
        val uri = intent.data
        if (intent.action == Intent.ACTION_VIEW && uri != null && uri.scheme in setOf("anyremote", "snowremote") && uri.host == "auth") {
            val link = intent.dataString.orEmpty()
            when (val provider = uri.pathSegments.firstOrNull().orEmpty()) {
                "email" -> if (!model.account.signedIn) {
                    model.emailSignInRequested = true
                    model.showSignInSheet = true
                    model.account.loadProviders(force = true)
                }
                "github" -> model.account.finishGitHub(link)
                "apple" -> model.account.finishApple(link)
                "discord", "vercel", "passkey" -> model.account.finishLink(provider, link)
            }
            setIntent(Intent(Intent.ACTION_MAIN))
            return
        }
        when (intent.action) {
            Intent.ACTION_VIEW -> RemoteAppLink.parse(intent.data)?.let { model.appLinks.open(it) }
            Intent.ACTION_SEND -> {
                val uri = stream(intent)
                if (uri != null) model.files.shared(listOf(uri))
                else intent.getStringExtra(Intent.EXTRA_TEXT)?.let { t -> RemoteAppLink.parse(Uri.parse(t.trim()))?.let { model.appLinks.open(it) } }
            }
            Intent.ACTION_SEND_MULTIPLE -> model.files.shared(streams(intent))
        }
        // Handled once: coming back to the app doesn't send it again.
        setIntent(Intent(Intent.ACTION_MAIN))
    }

    @Suppress("DEPRECATION")
    private fun stream(intent: Intent): Uri? =
        if (Build.VERSION.SDK_INT >= 33) intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
        else intent.getParcelableExtra(Intent.EXTRA_STREAM)

    @Suppress("DEPRECATION")
    private fun streams(intent: Intent): List<Uri> =
        (if (Build.VERSION.SDK_INT >= 33) intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
        else intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM)) ?: emptyList()

    /// Debug builds only, for testing without a Tailscale sign-in:
    ///   adb shell am start -n com.anyremote.app/.ui.MainActivity --es testPin <code> --es testHost <host:port>
    /// against a computer started with `snowremoted -pin <code>`. An empty testPin asks the person at the
    /// computer instead, as tapping it does. --es testNearby '<JSON>' has these computers found nearby, and
    /// --ez testAccount true an account with none on it.
    private fun testConnect(intent: Intent?) {
        if (applicationInfo.flags and android.content.pm.ApplicationInfo.FLAG_DEBUGGABLE == 0) return
        intent?.getStringExtra("testNearby")?.let { model.testNearby(it) }
        if (intent?.getBooleanExtra("testAccount", false) == true) model.account.testSignedIn()
        val pin = intent?.getStringExtra("testPin") ?: return
        val host = intent.getStringExtra("testHost") ?: return
        if (pin.isEmpty()) return model.connect(host, ask = true)
        model.core?.setPIN(pin)
        model.tailnet.skipLogin = true
        model.connect(host)
    }
}
