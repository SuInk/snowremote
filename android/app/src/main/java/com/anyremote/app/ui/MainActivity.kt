package com.anyremote.app.ui

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import com.anyremote.app.core.AppModel

class MainActivity : ComponentActivity() {
    private val model: AppModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        handleLink(intent)
        setContent {
            AnyRemoteTheme { Root(model) }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handleLink(intent)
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

    /// anyremote:// links: GitHub's or Apple's sign-in answer (anyremote://auth/github?…, anyremote://auth/apple?…), or pairing links from a QR
    /// code scanned by the camera app or a message.
    private fun handleLink(intent: Intent?) {
        val link = intent?.dataString ?: return
        val uri = intent.data
        if (uri?.scheme == "anyremote" && uri.host == "auth" && uri.path.orEmpty().startsWith("/github")) {
            model.account.finishGitHub(link)
            return
        }
        if (uri?.scheme == "anyremote" && uri.host == "auth" && uri.path.orEmpty().startsWith("/apple")) {
            model.account.finishApple(link)
            return
        }
        if (!model.connectLink(link)) model.alert = "这不是 AnyRemote 的配对链接"
    }
}
