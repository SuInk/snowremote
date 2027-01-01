package com.anyremote.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowLeft
import androidx.compose.material.icons.outlined.CallToAction
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material.icons.outlined.Swipe
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.say

/// The first time a computer's desktop shows: what the fingers do, once (GESTURE_HINT_KEY).
/// arrow: the picture has all of the screen, and the toolbar is behind the arrow at its edge.
@Composable
internal fun GestureHintCard(arrow: Boolean, done: () -> Unit) = Box(
    Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.55f))
        .clickable(remember { MutableInteractionSource() }, indication = null, onClick = done),
    contentAlignment = Alignment.Center,
) {
    Column(
        verticalArrangement = Arrangement.spacedBy(18.dp),
        modifier = Modifier.padding(24.dp).widthIn(max = 330.dp).background(Color(0xFF212123), RoundedCornerShape(20.dp))
            .verticalScroll(rememberScrollState()).padding(22.dp),
    ) {
        Gesture(Icons.Outlined.Swipe, say("单指移动，点一下点击", "One finger moves, tap to click"))
        Gesture(Icons.Outlined.SwapVert, say("双指滚动，捏合缩放，放大后双指平移", "Pinch to zoom. Two fingers scroll or pan when zoomed in."))
        if (arrow) Gesture(Icons.AutoMirrored.Filled.KeyboardArrowLeft, say("打字和返回：点右边箭头", "Tap the arrow at the edge to type or go back"))
        else Gesture(Icons.Outlined.CallToAction, say("打字和返回在底栏", "Type or go back from the bar below"))
        Button(onClick = done, modifier = Modifier.fillMaxWidth().padding(top = 4.dp).height(48.dp)) { Text(say("知道了", "Got it")) }
    }
}

@Composable
private fun Gesture(icon: ImageVector, text: String) = Row(verticalAlignment = Alignment.CenterVertically) {
    Icon(icon, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(24.dp))
    Spacer(Modifier.width(14.dp))
    Text(text, color = Color.White)
}
