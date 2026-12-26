package com.anyremote.app.stream

import android.app.PictureInPictureParams
import android.content.pm.PackageManager
import android.graphics.Rect
import android.os.Build
import android.util.Rational
import androidx.activity.ComponentActivity
import androidx.activity.compose.LocalActivity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.unit.IntSize
import androidx.core.app.PictureInPictureModeChangedInfo
import androidx.core.util.Consumer
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.anyremote.app.core.AppModel
import kotlinx.coroutines.delay

/// 画中画: the computer's picture in the system's small window, over other apps: from its button, or on
/// leaving the app while it shows. The iPhone app has the same (StreamPip.swift). Here it is the app's
/// own page made small, so the page shows only the picture then.
class PictureInPicture(private val activity: ComponentActivity) {
    /// The page is in the small window.
    var on by mutableStateOf(activity.isInPictureInPictureMode)
        internal set

    /// In the small window, or just out of it: the picture's area is no size to shape the computer's
    /// screen or window like, and its zoom is kept for coming back to.
    var held by mutableStateOf(on)
        internal set
    val frozen get() = held || activity.isInPictureInPictureMode

    private var picture = IntSize.Zero
    private var place: Rect? = null

    /// The picture's size, and where it is on the page.
    fun shows(size: IntSize, at: Rect?) {
        if (frozen || size == picture && at == place) return
        picture = size
        place = at
        tell()
    }

    /// Tells the system how to go there: by itself on leaving the app, from Android 12.
    internal fun tell() {
        runCatching { activity.setPictureInPictureParams(params(picture != IntSize.Zero && !away)) }
    }

    private fun params(auto: Boolean): PictureInPictureParams = PictureInPictureParams.Builder().apply {
        aspect(picture.width, picture.height)?.let { (w, h) -> setAspectRatio(Rational(w, h)) }
        setSourceRectHint(place)
        if (Build.VERSION.SDK_INT >= 31) setAutoEnterEnabled(auto)
    }.build()

    /// Whether it opened: not before the first picture, nor where the system's settings forbid it.
    fun enter(): Boolean = picture != IntSize.Zero && runCatching { activity.enterPictureInPictureMode(params(true)) }.getOrDefault(false)

    /// The person leaves the app: before Android 12 the app goes there itself.
    internal fun leaving() {
        if (Build.VERSION.SDK_INT < 31 && !away) enter()
    }

    /// The remote screen is gone: nothing to show small.
    internal fun close() {
        picture = IntSize.Zero
        tell()
        if (activity.isInPictureInPictureMode) activity.moveTaskToBack(true)
    }

    companion object {
        /// As many pixels across as the small window needs.
        const val MAX_WIDTH = 1280L

        /// On the way to a page the app itself opened (picking files, sharing, a permission): that is
        /// not leaving it. Until it is in front again.
        private var away = false

        fun goingTo() { away = true; current?.tell() }
        internal fun back() { away = false; current?.tell() }
        internal var current: PictureInPicture? = null

        /// The small window's shape for a picture, within what Android allows (1:2.39 to 2.39:1).
        fun aspect(width: Int, height: Int): Pair<Int, Int>? = when {
            width <= 0 || height <= 0 -> null
            width * 100L > height * 239L -> 239 to 100
            height * 100L > width * 239L -> 100 to 239
            else -> width to height
        }
    }
}

/// The page's 画中画; null where the phone has none.
@Composable
fun rememberPictureInPicture(model: AppModel): PictureInPicture? {
    val activity = LocalActivity.current as? ComponentActivity ?: return null
    val pip = remember(activity) {
        if (activity.packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE)) PictureInPicture(activity) else null
    } ?: return null
    DisposableEffect(pip) {
        val changed = Consumer<PictureInPictureModeChangedInfo> {
            pip.on = it.isInPictureInPictureMode
            if (pip.on) pip.held = true
            model.pictureInPicture(pip.on)
        }
        val leaving = Runnable { pip.leaving() }
        PictureInPicture.current = pip
        activity.addOnPictureInPictureModeChangedListener(changed)
        activity.addOnUserLeaveHintListener(leaving)
        onDispose {
            activity.removeOnPictureInPictureModeChangedListener(changed)
            activity.removeOnUserLeaveHintListener(leaving)
            PictureInPicture.current = null
            pip.close()
        }
    }
    LifecycleResumeEffect(pip) {
        PictureInPicture.back()
        onPauseOrDispose {}
    }
    // Growing back, the page passes through sizes in between.
    LaunchedEffect(pip.on) {
        if (pip.on) return@LaunchedEffect
        delay(600)
        pip.held = false
    }
    return pip
}
