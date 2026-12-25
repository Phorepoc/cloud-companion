// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

/**
 * How often the server's beat keeps the waiting connection alive (docs/nodes.md, Staying connected): as rarely as the
 * network between the phone and the server allows, because every beat wakes the phone's radio.
 *
 * What drops an idle connection is not known beforehand: a home router keeps one for hours, a mobile network for some
 * 5 to 30 minutes, a proxy in front of the server for as little as a minute. So the pace is found out. It starts at 4
 * minutes, under the 5 at which the impatient of them let go. After three beats that arrived it goes one step up, to at
 * most 28 minutes: just under the half hour common on mobile networks. When the connection went quiet although the
 * network was there and the server answers a new connection, the pace was too slow: it goes one step down and stays at
 * most there on that kind of network (Wi-Fi, mobile) for a week, after which one step up is tried again.
 */
class Pace(private val load: (String) -> String?, private val save: (String, String) -> Unit, private val now: () -> Long = System::currentTimeMillis) {
    private var net: String? = null
    private var step = START
    private var good = 0

    /** The seconds between beats to ask the server for. */
    val seconds: Int get() = STEPS[step]

    /** The phone is on this kind of network now ("wifi", "mobile", "other"). */
    fun on(kind: String) {
        if (kind == net) return
        net = kind
        good = 0
        step = minOf(START, ceiling())
    }

    /** A beat arrived when it was due. Returns whether the pace changed. */
    fun arrived(): Boolean {
        if (++good < TRUST || step >= ceiling()) return false
        step++
        good = 0
        return true
    }

    /** The connection went quiet at this pace and a new one works: the pace was too slow for this network. */
    fun dropped() {
        if (step > 0) step--
        good = 0
        save(net ?: OTHER, "$step ${now()}")
    }

    // the slowest pace this kind of network is known to keep a connection at; forgotten after a week
    private fun ceiling(): Int {
        val (at, since) = load(net ?: OTHER)?.split(' ')?.takeIf { it.size == 2 } ?: return STEPS.lastIndex
        val known = at.toIntOrNull()?.coerceIn(0, STEPS.lastIndex) ?: return STEPS.lastIndex
        val age = now() - (since.toLongOrNull() ?: 0)
        return if (age in 0 until WEEK) known else minOf(known + 1, STEPS.lastIndex)
    }

    companion object {
        val STEPS = listOf(30, 60, 120, 240, 420, 600, 900, 1200, 1680)
        const val OTHER = "other"
        const val START = 3
        const val TRUST = 3
        const val WEEK = 7 * 86_400_000L
    }
}
