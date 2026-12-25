package com.anyremote.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp

/// What the phone has to say, in a panel from the bottom: every notice with nothing to choose looks
/// like this, as a computer that couldn't be connected to does (FailureSheet).
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun NoticeSheet(title: String, text: String, close: () -> Unit) {
    ModalBottomSheet(onDismissRequest = close, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 24.dp).navigationBarsPadding().padding(bottom = 16.dp)) {
            if (title.isNotEmpty()) Text(title, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
            if (title.isNotEmpty() && text.isNotEmpty()) Spacer(Modifier.height(12.dp))
            if (text.isNotEmpty()) Text(text)
            Spacer(Modifier.height(24.dp))
            Button(onClick = close, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text("好") }
        }
    }
}
