// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import com.bompotis.cloudcompanion.api.CredentialStore
import com.bompotis.cloudcompanion.api.Creds
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * The server's address and this device's key, kept in the app's private preferences. The key is encrypted (AES-GCM) with
 * a key that never leaves the Android Keystore, so the preferences file is useless on any other phone: an app restored
 * elsewhere is not connected.
 */
class KeystoreCredentials(context: Context) : CredentialStore {
    private val prefs = context.getSharedPreferences("session", Context.MODE_PRIVATE)

    private fun wrappingKey(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").also { it.load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        g.init(KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256).build())
        return g.generateKey()
    }

    override fun load(): CredentialStore.Saved? {
        val address = prefs.getString("address", null) ?: return null
        val dev = prefs.getString("dev", null) ?: return null
        val raw = Base64.decode(prefs.getString("key", null) ?: return null, Base64.NO_WRAP)
        if (raw.size <= IV) return null
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.DECRYPT_MODE, wrappingKey(), GCMParameterSpec(128, raw, 0, IV))
        return CredentialStore.Saved(address, Creds(dev, c.doFinal(raw, IV, raw.size - IV)))
    }

    override fun save(address: String, creds: Creds) {
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.ENCRYPT_MODE, wrappingKey())
        val sealed = c.iv + c.doFinal(creds.key)
        prefs.edit().putString("address", address).putString("dev", creds.dev).putString("key", Base64.encodeToString(sealed, Base64.NO_WRAP)).apply()
    }

    override fun clear() {
        prefs.edit().clear().apply()
    }

    private companion object {
        const val ALIAS = "cloud-companion-device"
        const val IV = 12
    }
}
