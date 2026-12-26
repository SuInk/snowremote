package com.anyremote.app.stream

import android.graphics.BitmapFactory
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.util.Base64

/// protocol.PointerShape. Sizes are in points (dp); the hot spot is the point that clicks.
@Serializable
class PointerShape(
    val png: String = "",
    val width: Float = 0f,
    val height: Float = 0f,
    @SerialName("hot_x") val hotX: Float = 0f,
    @SerialName("hot_y") val hotY: Float = 0f,
) {
    companion object {
        private val lenient = Json { ignoreUnknownKeys = true }

        /// The shape and its PNG, or null when the computer doesn't say.
        fun parse(json: String): Pair<PointerShape, ByteArray>? = runCatching {
            val s = lenient.decodeFromString(serializer(), json)
            if (s.png.isEmpty() || s.width <= 0 || s.height <= 0) null else s to Base64.getDecoder().decode(s.png)
        }.getOrNull()
    }
}

/// What the computer's mouse pointer looks like: an arrow, the bar over text, a hand over a link.
class PointerPicture(val image: ImageBitmap, val width: Float, val height: Float, val hotX: Float, val hotY: Float) {
    companion object {
        /// How large the pointer is drawn: as small as the picture shows the computer, so that it covers
        /// no more than it does there, but never too small to find, nor larger than on the computer.
        /// shown (dp) and window (points) are how wide the window is on the phone and on the computer.
        fun scale(shown: Float, window: Float): Float =
            if (shown > 0 && window > 0) (shown / window).coerceIn(0.6f, 1f) else 1f

        fun of(json: String): PointerPicture? {
            val (s, png) = PointerShape.parse(json) ?: return null
            val image = BitmapFactory.decodeByteArray(png, 0, png.size) ?: return null
            return PointerPicture(image.asImageBitmap(), s.width, s.height, s.hotX, s.hotY)
        }
    }
}
