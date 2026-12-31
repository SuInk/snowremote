package com.anyremote.app.core

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import com.anyremote.app.ui.MainActivity
import java.util.UUID

/** Post only for explicit messages and files. Never include clipboard data, text or filenames. */
internal object ChatNotifications {
    private const val CHANNEL = "chat"
    private const val EXTRA = "chatNotice"
    private const val ID = 3

    fun post(context: Context, host: String, name: String, file: Boolean) {
        if (host.isEmpty()) return
        if (Build.VERSION.SDK_INT >= 33 && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
        val manager = context.getSystemService(NotificationManager::class.java)
        if (!manager.areNotificationsEnabled()) return
        manager.createNotificationChannel(NotificationChannel(CHANNEL, "会话", NotificationManager.IMPORTANCE_DEFAULT))
        // The exported launcher accepts only a locally issued tap, never a host from another app.
        val key = UUID.randomUUID().toString()
        context.getSharedPreferences(CHANNEL, Context.MODE_PRIVATE).edit().putString(host, key).apply()
        val intent = Intent(context, MainActivity::class.java).setAction("com.snowremote.app.OPEN_CHAT")
            .putExtra(EXTRA, key).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val tap = PendingIntent.getActivity(context, host.hashCode(), intent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val note = Notification.Builder(context, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_notify_chat)
            .setContentTitle(name.ifBlank { "SnowRemote" })
            .setContentText(if (file) "收到一个新文件" else "收到一条新消息")
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setAutoCancel(true).setContentIntent(tap).build()
        manager.notify(host, ID, note)
    }

    fun consume(context: Context, intent: Intent): String? {
        if (intent.action != "com.snowremote.app.OPEN_CHAT") return null
        val key = intent.getStringExtra(EXTRA) ?: return null
        val host = context.getSharedPreferences(CHANNEL, Context.MODE_PRIVATE).all.entries.firstOrNull { it.value == key }?.key ?: return null
        clear(context, host)
        return host
    }

    fun clear(context: Context, host: String) {
        if (host.isEmpty()) return
        context.getSharedPreferences(CHANNEL, Context.MODE_PRIVATE).edit().remove(host).apply()
        context.getSystemService(NotificationManager::class.java).cancel(host, ID)
    }
}
