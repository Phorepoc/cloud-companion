// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import com.bompotis.cloudcompanion.CloudApp
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.ServerAddress
import com.bompotis.cloudcompanion.api.Session
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/**
 * Connecting the app to a server, as the web app's pairing page does it: the server's address, then the owner's user name
 * and password (with the authenticator code where the server asks for it), or a one-time pairing code.
 */
class ConnectActivity : Activity() {
    private val session: Session get() = CloudApp.get(this).session
    private val scope = MainScope()
    private var step = STEP_ADDRESS
    private var server: ServerAddress? = null
    private var hasPassword = false
    private var ticket = ""
    private var busy = false

    private lateinit var error: TextView
    private lateinit var address: EditText
    private lateinit var username: EditText
    private lateinit var password: EditText
    private lateinit var code: EditText
    private lateinit var otp: EditText
    private lateinit var addressStep: LinearLayout
    private lateinit var signInStep: LinearLayout
    private lateinit var passwordPart: LinearLayout
    private lateinit var secondStep: LinearLayout
    private lateinit var serverLine: TextView
    private lateinit var pairTitle: TextView
    private lateinit var pairText: TextView
    private val buttons = ArrayList<TextView>()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        val root = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setBackgroundColor(Ui.WINDOW) }
        val header = Ui.Header(this, getString(R.string.app_name), Ui.BRAND).apply { subtitle(getString(R.string.connect_subtitle)) }
        root.addView(header.view)
        val body = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(16), d(16), d(16), d(24)) }
        val scroll = ScrollView(this).apply { addView(body); clipToPadding = false; isFillViewport = true }
        root.addView(scroll, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))

        fun column() = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        fun gap(v: View, top: Int = 12) = v.apply { layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(top) } }
        fun title(text: Int) = Ui.text(this, 20f, Ui.TEXT, Ui.light).apply { setText(text) }
        fun para(text: Int) = Ui.text(this, 15f, 0xFF4A4A4A.toInt()).apply { setText(text); setLineSpacing(0f, 1.2f) }
        fun go(label: Int, action: () -> Unit) = Ui.button(this, getString(label)).apply { setOnClickListener { action() } }.also { buttons += it }
        fun onDone(field: EditText, action: () -> Unit) = field.setOnEditorActionListener { _, id, _ -> if (id == EditorInfo.IME_ACTION_GO || id == EditorInfo.IME_ACTION_DONE) { action(); true } else false }

        error = Ui.banner(this)
        body.addView(error)

        // 1: where the server is
        addressStep = column()
        addressStep.addView(gap(para(R.string.address_text), 4))
        address = Ui.field(this, getString(R.string.address_hint), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI).apply { id = R.id.field_address; imeOptions = EditorInfo.IME_ACTION_GO }
        onDone(address, ::checkAddress)
        addressStep.addView(gap(address))
        addressStep.addView(gap(go(R.string.next, ::checkAddress), 16))
        body.addView(addressStep)

        // 2: who you are
        signInStep = column()
        serverLine = Ui.text(this, 15f, Ui.SECONDARY)
        signInStep.addView(gap(serverLine, 4))
        signInStep.addView(Ui.link(this, getString(R.string.other_server)).apply { setOnClickListener { show(STEP_ADDRESS) } })
        passwordPart = column()
        passwordPart.addView(gap(title(R.string.sign_in), 8))
        username = Ui.field(this, getString(R.string.username), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS).apply { id = R.id.field_username; setAutofillHints(View.AUTOFILL_HINT_USERNAME) }
        password = Ui.field(this, getString(R.string.password), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD).apply { imeOptions = EditorInfo.IME_ACTION_GO; setAutofillHints(View.AUTOFILL_HINT_PASSWORD) }
        onDone(password, ::signIn)
        passwordPart.addView(gap(username))
        passwordPart.addView(gap(password))
        passwordPart.addView(gap(go(R.string.sign_in, ::signIn), 16))
        signInStep.addView(passwordPart)
        pairTitle = title(R.string.or_pair)
        signInStep.addView(gap(pairTitle, 24))
        pairText = para(R.string.pair_text)
        signInStep.addView(gap(pairText, 8))
        code = Ui.field(this, getString(R.string.pair_code), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_CHARACTERS or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS).apply { id = R.id.field_code; imeOptions = EditorInfo.IME_ACTION_GO }
        onDone(code, ::pair)
        signInStep.addView(gap(code))
        signInStep.addView(gap(go(R.string.connect, ::pair), 16))
        body.addView(signInStep)

        // 3: the second step of a password sign-in
        secondStep = column()
        secondStep.addView(gap(title(R.string.two_step), 4))
        secondStep.addView(gap(para(R.string.two_step_text), 8))
        otp = Ui.field(this, getString(R.string.two_step_code), InputType.TYPE_CLASS_NUMBER).apply { imeOptions = EditorInfo.IME_ACTION_GO }
        onDone(otp, ::verify)
        secondStep.addView(gap(otp))
        secondStep.addView(gap(go(R.string.verify, ::verify), 16))
        secondStep.addView(Ui.link(this, getString(R.string.start_again)).apply { setOnClickListener { otp.setText(""); show(STEP_SIGN_IN) } })
        body.addView(secondStep)

        setContentView(root)
        Ui.setupWindow(this, root, header.view, scroll)

        if (savedInstanceState != null) {
            server = savedInstanceState.getString("server")?.let { try { ServerAddress.parse(it) } catch (e: ServerAddress.Invalid) { null } }
            hasPassword = savedInstanceState.getBoolean("hasPassword")
            ticket = savedInstanceState.getString("ticket", "")
            step = if (server == null) STEP_ADDRESS else savedInstanceState.getInt("step")
        } else if (session.error.isNotEmpty()) {
            say(session.error) // signed out from another device: why the app is here again
        }
        show(step, keepError = true)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("server", server?.text)
        outState.putBoolean("hasPassword", hasPassword)
        outState.putString("ticket", ticket)
        outState.putInt("step", step)
    }

    override fun onStart() {
        super.onStart()
        if (session.status != Session.Status.SIGNED_OUT && session.creds != null) done()
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }

    private fun show(s: Int, keepError: Boolean = false) {
        step = s
        if (!keepError) say("")
        addressStep.visibility = if (s == STEP_ADDRESS) View.VISIBLE else View.GONE
        signInStep.visibility = if (s == STEP_SIGN_IN) View.VISIBLE else View.GONE
        secondStep.visibility = if (s == STEP_SECOND) View.VISIBLE else View.GONE
        serverLine.text = getString(R.string.server_is, server?.text.orEmpty())
        passwordPart.visibility = if (hasPassword) View.VISIBLE else View.GONE
        pairTitle.setText(if (hasPassword) R.string.or_pair else R.string.pair_title)
    }

    private fun say(message: String) {
        error.text = message
        error.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    // one thing at a time: the buttons are quiet while the server is asked
    private fun run(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        say("")
        buttons.forEach { it.alpha = 0.5f }
        scope.launch {
            try { block() } catch (e: CancellationException) { throw e } catch (e: ApiException) { say(e.message.orEmpty()) } catch (e: ServerAddress.Invalid) { say(e.message.orEmpty()) }
            finally { busy = false; buttons.forEach { it.alpha = 1f } }
        }
    }

    /**
     * A server at home is on the local network, which Android (17 and later) only lets an app reach with the user's
     * leave: it is asked for here, once, before the first request.
     */
    private fun needsLocalNetwork(a: ServerAddress) = Build.VERSION.SDK_INT >= 37 && ServerAddress.isLocal(a.base.host) &&
        checkSelfPermission(LOCAL_NETWORK) != PackageManager.PERMISSION_GRANTED

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED) checkAddress() else say(getString(R.string.local_network_needed))
    }

    private fun checkAddress() = run {
        val a = ServerAddress.parse(address.text.toString())
        if (needsLocalNetwork(a)) return@run requestPermissions(arrayOf(LOCAL_NETWORK), 1)
        // the server says whether it has a password to sign in with; this is also the check that it is there at all
        hasPassword = try { session.hasPassword(a) } catch (e: ApiException) { if (e.status == 0) throw e else false }
        server = a
        show(STEP_SIGN_IN)
    }

    private fun signIn() = run {
        val a = server ?: return@run
        val second = session.signIn(a, username.text.toString(), password.text.toString())
        password.setText("")
        if (second == null) return@run done()
        if (!second.totp) return@run say(getString(R.string.needs_passkey))
        ticket = second.ticket
        show(STEP_SECOND)
    }

    private fun verify() = run {
        val a = server ?: return@run
        session.signInCode(a, ticket, otp.text.toString())
        done()
    }

    private fun pair() = run {
        val a = server ?: return@run
        if (code.text.isBlank()) return@run say(getString(R.string.enter_code))
        session.pair(a, code.text.toString())
        done()
    }

    private fun done() {
        startActivity(Intent(this, HomeActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK))
        finish()
    }

    private companion object {
        const val STEP_ADDRESS = 0
        const val STEP_SIGN_IN = 1
        const val STEP_SECOND = 2
        const val LOCAL_NETWORK = "android.permission.ACCESS_LOCAL_NETWORK"
    }
}
