package com.anyremote.app.core

import android.os.LocaleList

/// The first use is said in Chinese and English. Chinese for anyone with it among the phone's languages,
/// also behind English: the rest of the app is in Chinese.
internal object Say {
    // Not there in unit tests: Chinese.
    val english: Boolean by lazy { runCatching { LocaleList.getDefault().run { inEnglish((0 until size()).map { get(it).language }) } }.getOrDefault(false) }

    fun inEnglish(languages: List<String>) = languages.isNotEmpty() && languages.none { it.lowercase().startsWith("zh") }
}

internal fun say(zh: String, en: String) = if (Say.english) en else zh

/// The gestures were shown over the first desktop (GestureHintCard): never again, nor to someone who used a
/// computer before there was this.
internal const val GESTURE_HINT_KEY = "gestureHintSeen"
