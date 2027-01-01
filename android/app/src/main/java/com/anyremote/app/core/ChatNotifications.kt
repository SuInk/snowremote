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

internal enum class NotificationKind(val key: String, val defaultOn: Boolean) {
    CONNECTION("notifyConnect", false),
    MESSAGE("notifyMessage", true),
    FILE("notifyFile", true);

    fun enabled(context: Context): Boolean =
        context.getSharedPreferences("anyremote", Context.MODE_PRIVATE).getBoolean(key, defaultOn)
}

/** Never include clipboard data, text or filenames. */
internal object ChatNotifications {
    private const val CHANNEL = "chat"
    private const val EXTRA = "chatNotice"
    private const val ID = 3

    private fun manager(context: Context, kind: NotificationKind): NotificationManager? {
        if (!kind.enabled(context)) return null
        if (Build.VERSION.SDK_INT >= 33 && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return null
        return context.getSystemService(NotificationManager::class.java).takeIf { it.areNotificationsEnabled() }
    }

    fun connected(context: Context) {
        val manager = manager(context, NotificationKind.CONNECTION) ?: return
        val channel = "device-connected"
        manager.createNotificationChannel(NotificationChannel(channel, say("设备连接", "Connections"), NotificationManager.IMPORTANCE_DEFAULT))
        val intent = Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val tap = PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE)
        val note = Notification.Builder(context, channel)
            .setSmallIcon(android.R.drawable.stat_notify_sync)
            .setContentTitle("SnowRemote")
            .setContentText(say("已连接到电脑", "Connected to computer"))
            .setAutoCancel(true).setContentIntent(tap).build()
        manager.notify(channel, ID, note)
    }

    fun post(context: Context, host: String, name: String, file: Boolean) {
        if (host.isEmpty()) return
        val manager = manager(context, if (file) NotificationKind.FILE else NotificationKind.MESSAGE) ?: return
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
