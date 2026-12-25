// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Cbor
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Contact
import com.bompotis.cloudcompanion.api.ContactRules
import com.bompotis.cloudcompanion.api.Labeled
import com.bompotis.cloudcompanion.api.maps
import com.bompotis.cloudcompanion.api.str
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A contact's form: what it starts from and what a save sends, with the fields this app does not read kept. */
class ContactsTest {
    private val ada = Fixtures.frame("hubres-contacts").maps("contacts").map(Contact::of)[0]

    @Test fun theFormOfAContactAndOfOneWithOnlyADisplayName() {
        val f = ContactRules.form(ada)
        assertEquals(listOf("Ada", "Lovelace", "Analytical Engines", "Wrote the first programme."), listOf(f.given, f.family, f.org, f.note))
        assertEquals(listOf("cell" to "+44 20 7946 0001", "work" to "+44 20 7946 0002"), f.phones.map { it.type to it.value })
        // only a display name: split at its first space, as the web app's form does
        val only = ContactRules.form(Contact.of(mapOf("name" to "Anna Maria Jones")))
        assertEquals("Anna" to "Maria Jones", only.given to only.family)
        assertEquals("Cher" to "", ContactRules.form(Contact.of(mapOf("name" to "Cher"))).let { it.given to it.family })
        assertEquals(ContactRules.Form(), ContactRules.form(null))
    }

    @Test fun aNewContactIsItsFieldsWithoutAnAddressOrAVersion() {
        val f = ContactRules.Form(" Grace ", "Hopper", " Navy ", "COBOL", listOf(Labeled("cell", " +1 555 0100 "), Labeled("cell", "  ")), listOf(Labeled("home", "")))
        val c = ContactRules.frame(null, f)
        assertEquals(setOf("name", "given", "family", "org", "note", "phones", "emails"), c.keys)
        assertEquals(listOf("Grace Hopper", "Grace", "Hopper", "Navy", "COBOL"), listOf(c["name"], c["given"], c["family"], c["org"], c["note"]))
        // a number or an address left empty is not sent
        assertEquals(listOf(mapOf("type" to "cell", "value" to "+1 555 0100")), c["phones"])
        assertEquals(emptyList<Any>(), c["emails"])
        assertEquals("Hopper", ContactRules.name(ContactRules.Form(family = "Hopper")))
        assertEquals("", ContactRules.name(ContactRules.Form(given = "  ", org = "Navy")))
    }

    @Test fun anEditKeepsTheAddressTheVersionAndWhatThisAppDoesNotRead() {
        // a server newer than this app: fields of the contact and of a number that the app has no place for
        val raw = mapOf(
            "href" to "/dav/card/owner/default/a.vcf", "etag" to "\"7\"", "name" to "Ada Lovelace", "given" to "Ada", "family" to "Lovelace",
            "birthday" to "1815-12-10", "addresses" to listOf(mapOf("type" to "home", "street" to "12 St James's Square")), "photo" to byteArrayOf(1, 2, 3),
            "phones" to listOf(mapOf("type" to "work,fax", "value" to "+44 20 7946 0003", "pref" to true), mapOf("value" to "+44 20 7946 0004")),
        )
        val old = Contact.of(Cbor.decodeMap(Cbor.encode(raw))) // as it travels between the screens
        val form = ContactRules.form(old)
        val sent = ContactRules.frame(old, form.copy(org = "Analytical Engines", phones = form.phones + Labeled("cell", "+44 7700 900001")))
        assertEquals(listOf("/dav/card/owner/default/a.vcf", "\"7\"", "1815-12-10"), listOf(sent["href"], sent["etag"], sent["birthday"]))
        assertEquals(listOf(mapOf("type" to "home", "street" to "12 St James's Square")), sent["addresses"])
        assertTrue(byteArrayOf(1, 2, 3).contentEquals(sent["photo"] as ByteArray))
        assertEquals("Analytical Engines", sent["org"])
        // a label that is none of the usual ones stays, a number without a label stays without one, a number's other fields stay
        assertEquals(listOf(
            mapOf("type" to "work,fax", "value" to "+44 20 7946 0003", "pref" to true),
            mapOf("value" to "+44 20 7946 0004"),
            mapOf("type" to "cell", "value" to "+44 7700 900001"),
        ), sent["phones"])
        assertEquals(listOf("cell", "home", "work", "other", "work,fax"), ContactRules.types(ContactRules.PHONE_TYPES, "work,fax"))
        assertEquals(ContactRules.EMAIL_TYPES, ContactRules.types(ContactRules.EMAIL_TYPES, "work"))
        assertEquals(ContactRules.EMAIL_TYPES, ContactRules.types(ContactRules.EMAIL_TYPES, ""))
    }

    @Test fun aDisplayNameOfItsOwnStaysUntilANameIsChanged() {
        val old = Contact.of(mapOf("href" to "/c/1.vcf", "name" to "Dr Ada, Countess of Lovelace", "given" to "Ada", "family" to "Lovelace"))
        val form = ContactRules.form(old)
        assertEquals("Dr Ada, Countess of Lovelace", ContactRules.frame(old, form.copy(note = "Mathematician"))["name"])
        assertEquals("Ada King", ContactRules.frame(old, form.copy(family = "King"))["name"])
        // one with only a display name: unchanged while the two halves are
        val only = Contact.of(mapOf("href" to "/c/2.vcf", "name" to "Anna Maria Jones"))
        assertEquals("Anna Maria Jones", ContactRules.frame(only, ContactRules.form(only))["name"])
        assertEquals("Anna Smith", ContactRules.frame(only, ContactRules.form(only).copy(family = "Smith"))["name"])
    }

    @Test fun aRefusalForAChangeMadeElsewhereIsToldApartByItsKind() {
        assertEquals(ContactRules.CONFLICT, ContactRules.refusal(ApiException("Anything the server words it as", code = "conflict")))
        assertEquals(ContactRules.GONE, ContactRules.refusal(ApiException("Anything the server words it as", code = "gone")))
        // the hub is away, or refuses for a reason the form has no answer to: only said
        assertEquals("", ContactRules.refusal(ApiException("Mail, contacts and calendar can't be reached right now. Try again in a moment", code = "away")))
        assertEquals("", ContactRules.refusal(ApiException("a contact needs a name")))
        assertEquals("", ContactRules.refusal(ApiException("Could not reach the server. Check the address and your connection.")))
        // a server from before it named the kind: its words for a conflict are known
        assertEquals(ContactRules.CONFLICT, ContactRules.refusal(ApiException("This contact was changed on another device, so this edit wasn't saved. The newer version is shown now")))
        assertEquals(ContactRules.CONFLICT, ContactRules.refusal(ApiException("This was changed on another device, so it wasn't deleted. The newer version is shown now")))
        assertEquals("", Contact.of(emptyMap()).raw.str("href"))
    }

    @Test fun theNewestOfAContactIsTheOneAtItsAddress() {
        val list = listOf(Contact.of(mapOf("href" to "/c/1.vcf", "etag" to "\"4\"", "name" to "Ada")), Contact.of(mapOf("href" to "/c/2.vcf", "name" to "Grace")))
        assertEquals("\"4\"", ContactRules.newest(list, "/c/1.vcf")?.etag)
        assertEquals(null, ContactRules.newest(list, "/c/3.vcf")) // deleted on another device
        assertEquals(null, ContactRules.newest(list, "")) // a new contact has no address yet
    }
}
