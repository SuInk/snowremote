package com.anyremote.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AccountModel
import com.anyremote.app.core.PasswordMode
import com.anyremote.app.core.credentialsReady

/// A password-only service or the return from an email verification link.
@Composable
internal fun PasswordSignIn(account: AccountModel, fromEmail: Boolean) {
    val allowEmail = account.providers?.email == true
    var email by remember(allowEmail, fromEmail) {
        mutableStateOf(allowEmail && (fromEmail || account.username.isEmpty() || '@' in account.username))
    }
    var mode by remember(email, fromEmail) { mutableStateOf(PasswordMode.LOGIN) }
    var user by remember(email) { mutableStateOf(account.username.takeIf { ('@' in it) == email }.orEmpty()) }
    var password by remember(mode, email) { mutableStateOf("") }
    var confirm by remember(mode, email) { mutableStateOf("") }
    var notice by remember(user, email) { mutableStateOf("") }
    val working = account.working
    val errorKind = account.error?.let { mobilecore.Mobilecore.accountErrorKind(it) }
    fun reset() {
        notice = ""
        account.error = null
    }
    fun sent() {
        password = ""
        confirm = ""
        notice = "已发送验证邮件。请打开邮件中的链接，再回到这里登录。"
        mode = PasswordMode.LOGIN
    }
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (allowEmail && mode != PasswordMode.RESET) {
            Row {
                for ((label, useEmail) in listOf("邮箱" to true, "用户名" to false)) {
                    TextButton(enabled = !working && email != useEmail, onClick = { reset(); email = useEmail }) { Text(label) }
                }
            }
        }
        OutlinedTextField(user, { reset(); user = it }, enabled = !working, singleLine = true,
            label = { Text(if (email) "邮箱" else "用户名") }, modifier = Modifier.fillMaxWidth(),
            keyboardOptions = KeyboardOptions(keyboardType = if (email) KeyboardType.Email else KeyboardType.Text))
        if (mode != PasswordMode.RESET) {
            OutlinedTextField(password, { password = it }, enabled = !working, singleLine = true,
                label = { Text(if (mode == PasswordMode.REGISTER) "密码（至少 8 位）" else "密码") },
                visualTransformation = PasswordVisualTransformation(), modifier = Modifier.fillMaxWidth(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password))
            if (mode == PasswordMode.REGISTER) {
                OutlinedTextField(confirm, { confirm = it }, enabled = !working, singleLine = true,
                    label = { Text("再次输入密码") }, visualTransformation = PasswordVisualTransformation(),
                    modifier = Modifier.fillMaxWidth(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password))
            }
        }
        if (notice.isNotEmpty()) Text(notice, style = MaterialTheme.typography.bodySmall)
        if (email && (errorKind == "unverified" || notice.startsWith("已发送验证"))) {
            TextButton(enabled = !working, onClick = { account.resendEmail(user) { sent() } }) { Text("重新发送验证邮件") }
        }
        Button(
            enabled = !working && credentialsReady(email, user, password, confirm, mode),
            modifier = Modifier.fillMaxWidth(),
            onClick = {
                reset()
                when {
                    !email -> account.signIn(user, password, mode == PasswordMode.REGISTER)
                    mode == PasswordMode.RESET -> account.forgotEmail(user) {
                        notice = "请打开邮件中的链接设置新密码，然后重新登录。"
                        mode = PasswordMode.LOGIN
                    }
                    mode == PasswordMode.REGISTER -> account.registerEmail(user, password) { sent() }
                    else -> account.signInEmail(user, password)
                }
            },
        ) { Text(if (working) "请稍候…" else mode.title) }
        Row {
            TextButton(enabled = !working, onClick = {
                reset()
                mode = if (mode == PasswordMode.LOGIN) PasswordMode.REGISTER else PasswordMode.LOGIN
            }) { Text(if (mode == PasswordMode.LOGIN) "注册账号" else "返回登录") }
            if (email && mode == PasswordMode.LOGIN) {
                TextButton(enabled = !working, onClick = { reset(); mode = PasswordMode.RESET }) { Text("忘记密码") }
            }
        }
    }
}
