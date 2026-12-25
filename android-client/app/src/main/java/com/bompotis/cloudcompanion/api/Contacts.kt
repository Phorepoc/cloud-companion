// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

// A contact's form, as the web app's Contacts page has it (web/src/pages/ContactsPage.vue): what the fields start
// from, and the contact a save sends. The server keeps the lines of a card it has no field for (internal/davhub); here
// the same holds for the frame: a field this app does not read goes back as it came.
object ContactRules {
    val PHONE_TYPES = listOf("cell", "home", "work", "other")
    val EMAIL_TYPES = listOf("home", "work", "other")
    const val NEW_PHONE = "cell"
    const val NEW_EMAIL = "home"

    /** The form's fields: the names, the company, the note, and the numbers and addresses with their labels. */
    data class Form(val given: String = "", val family: String = "", val org: String = "", val note: String = "",
                    val phones: List<Labeled> = emptyList(), val emails: List<Labeled> = emptyList())

    /** The form of [c]; a contact that has only a display name gets it split at its first space. */
    fun form(c: Contact?): Form {
        if (c == null) return Form()
        var given = c.given
        var family = c.family
        if (given.isEmpty() && family.isEmpty()) {
            given = c.name.substringBefore(' ')
            family = c.name.substringAfter(' ', "")
        }
        return Form(given, family, c.org, c.note, c.phones, c.emails)
    }

    /** The name the list shows: first then last. */
    fun name(f: Form): String = (f.given.trim() + " " + f.family.trim()).trim()

    /**
     * The contact a save sends: [old] as the server gave it with the form's fields over it, or a new one. A display name
     * that is more than the two names ("Dr Ada Lovelace") stays while neither name was changed; a number or an address
     * left empty is dropped.
     */
    fun frame(old: Contact?, f: Form): Frame {
        val out = LinkedHashMap<String, Any?>(old?.raw ?: emptyMap())
        val before = form(old)
        val same = old != null && old.name.isNotBlank() && f.given.trim() == before.given.trim() && f.family.trim() == before.family.trim()
        out["name"] = if (same) old!!.name else name(f)
        out["given"] = f.given.trim()
        out["family"] = f.family.trim()
        out["org"] = f.org.trim()
        out["note"] = f.note
        out["phones"] = labeled(f.phones)
        out["emails"] = labeled(f.emails)
        return out
    }

    private fun labeled(list: List<Labeled>): List<Frame> = list.filter { it.value.isNotBlank() }.map {
        val m = LinkedHashMap<String, Any?>(it.raw)
        if (it.type.isEmpty()) m.remove("type") else m["type"] = it.type
        m["value"] = it.value.trim()
        m
    }

    /** The labels to choose from: the usual ones, and the one the entry has when it is none of them ("fax", "work,fax"). */
    fun types(usual: List<String>, current: String): List<String> = if (current.isEmpty() || current in usual) usual else usual + current

    /** A refusal's kind: the contact was changed on another device since it was read, so nothing was saved or deleted. */
    const val CONFLICT = "conflict"
    /** A refusal's kind: the contact was deleted on another device. */
    const val GONE = "gone"

    /**
     * Why a save or a delete was refused, when it is for one of the reasons a screen has an answer to: [CONFLICT], [GONE],
     * or "". The server names the kind; one from before it did says a conflict only in its words.
     */
    fun refusal(e: ApiException): String = when {
        e.code == CONFLICT || e.code == GONE -> e.code
        e.code.isEmpty() && e.message.orEmpty().contains("changed on another device") -> CONFLICT
        else -> ""
    }

    /** The contact at [href] as the server has it now, in its [list]; null when it is not there any more. */
    fun newest(list: List<Contact>, href: String): Contact? = if (href.isEmpty()) null else list.firstOrNull { it.href == href }
}
