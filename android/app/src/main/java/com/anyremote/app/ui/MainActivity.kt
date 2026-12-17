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

    override fun onStop() {
        super.onStop()
        if (!isChangingConfigurations) model.wentToBackground()
    }

    /// anyremote:// links: nothing to do with them now (the old account's sign-in answers and
    /// pairing links); opening one just brings the app forward.
    @Suppress("UNUSED_PARAMETER")
    private fun handleLink(intent: Intent?) {}
}
