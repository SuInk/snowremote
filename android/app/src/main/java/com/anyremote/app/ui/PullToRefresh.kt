package com.anyremote.app.ui

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import com.anyremote.app.core.AppModel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/// A page that, pulled down, looks for computers afresh and at what the connected one has open. The spinner
/// turns for a moment, so that the pull is seen.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PullToRefresh(model: AppModel, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val scope = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = {
            refreshing = true
            model.refreshComputers()
            model.requestThumbnails(force = true)
            scope.launch { delay(1200); refreshing = false }
        },
        modifier = modifier.fillMaxSize(),
    ) { content() }
}
