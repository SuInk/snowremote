package com.anyremote.app.stream

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material.icons.outlined.AddToHomeScreen
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.AdsClick
import androidx.compose.material.icons.outlined.NetworkCheck
import androidx.compose.material.icons.outlined.PictureInPictureAlt
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.outlined.HighQuality
import androidx.compose.material.icons.outlined.HorizontalSplit
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardCommandKey
import androidx.compose.material.icons.outlined.KeyboardAlt
import androidx.compose.material.icons.outlined.Mouse
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.runtime.key
import androidx.compose.ui.graphics.vector.ImageVector

/// 快捷键 has a Mac's ⌘, and a keyboard on a PC, which has no such key.
fun StreamBarItem.icon(os: String?): ImageVector =
    if (this == StreamBarItem.KEYS && StreamKey.pc(os)) Icons.Outlined.KeyboardAlt else icon

val StreamBarItem.icon: ImageVector
    get() = when (this) {
        StreamBarItem.APPS -> Icons.Outlined.GridView
        StreamBarItem.SKYDIVE -> Icons.Outlined.AutoAwesome
        StreamBarItem.MICROPHONE -> Icons.Filled.GraphicEq
        StreamBarItem.VOICE -> Icons.Filled.Mic
        StreamBarItem.QUALITY -> Icons.Outlined.HighQuality
        StreamBarItem.PIP -> Icons.Outlined.PictureInPictureAlt
        StreamBarItem.SOUND -> Icons.AutoMirrored.Outlined.VolumeUp
        StreamBarItem.DISPLAY -> Icons.Outlined.DesktopWindows
        StreamBarItem.MOUSE -> Icons.Outlined.Mouse
        StreamBarItem.SPLIT -> Icons.Outlined.HorizontalSplit
        StreamBarItem.KEYS -> Icons.Outlined.KeyboardCommandKey
        StreamBarItem.FILES -> Icons.Outlined.AttachFile
        StreamBarItem.KEYBOARD -> Icons.Outlined.Keyboard
        StreamBarItem.ENTER -> Icons.Filled.ArrowUpward
        StreamBarItem.RIGHT_CLICK -> Icons.Outlined.AdsClick
        StreamBarItem.NETWORK -> Icons.Outlined.NetworkCheck
        StreamBarItem.PRIVACY -> Icons.Outlined.VisibilityOff
        StreamBarItem.HOME -> Icons.Outlined.AddToHomeScreen
        StreamBarItem.SHARE -> Icons.Outlined.Share
    }
