package com.anyremote.app.ui

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/// Search, the same wherever there is one: always there, under the page's title.
@Composable
fun SearchBar(query: String, hint: String, modifier: Modifier = Modifier, onChange: (String) -> Unit) = TextField(
    value = query, onValueChange = onChange, singleLine = true, shape = CircleShape,
    placeholder = { Text(hint) },
    leadingIcon = { Icon(Icons.Outlined.Search, null) },
    trailingIcon = { if (query.isNotEmpty()) IconButton(onClick = { onChange("") }) { Icon(Icons.Outlined.Close, "清除") } },
    colors = TextFieldDefaults.colors(
        focusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh, unfocusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
        focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
    ),
    modifier = modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
)
