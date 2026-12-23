// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import com.bompotis.cloudcompanion.api.ServerAddress

/**
 * A server at home is on the local network, which Android (17 and later) only lets an app reach with the user's leave
 * (the "Nearby devices" permission). Without it a connection to a private address just times out.
 */
object LocalNetwork {
    const val PERMISSION = "android.permission.ACCESS_LOCAL_NETWORK"

    /** Must the user be asked before this server can be reached? */
    fun needed(context: Context, address: ServerAddress): Boolean =
        Build.VERSION.SDK_INT >= 37 && ServerAddress.isLocal(address.base.host) &&
            context.checkSelfPermission(PERMISSION) != PackageManager.PERMISSION_GRANTED
}
