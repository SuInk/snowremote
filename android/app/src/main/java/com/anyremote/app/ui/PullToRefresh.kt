package com.anyremote.app.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/// A page that, pulled down, looks for computers afresh and at what the connected one has open. The spinner
/// turns for a moment, so that the pull is seen. Around the whole page: its title pulls it too.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PullToRefresh(model: AppModel, enabled: Boolean = true, content: @Composable () -> Unit) {
    val scope = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    val state = rememberPullToRefreshState()
    // A short pull does it: PullToRefreshBox has 80 dp, and the finger goes twice as far.
    val far = 32.dp
    Box(
        Modifier.fillMaxSize().pullToRefresh(isRefreshing = refreshing, state = state, enabled = enabled, threshold = far) {
            refreshing = true
            model.refreshComputers()
            model.requestThumbnails(force = true)
            scope.launch { delay(1200); refreshing = false }
        },
    ) {
        content()
        // Its threshold is where the spinner rests.
        PullToRefreshDefaults.Indicator(state, refreshing, Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(top = 64.dp), threshold = 56.dp)
    }
}
