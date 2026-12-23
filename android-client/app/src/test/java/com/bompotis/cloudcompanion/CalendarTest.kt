// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.CalEvent
import com.bompotis.cloudcompanion.api.CalendarRules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.LocalDate
import java.time.LocalTime
import java.time.YearMonth
import java.time.ZoneId

/** The calendar's arithmetic, in a zone two hours ahead of UTC in winter and three in summer. */
class CalendarTest {
    private val rules = CalendarRules(ZoneId.of("Europe/Athens"))
    private fun ev(title: String, start: String, end: String, allDay: Boolean = false, tz: String = "") = CalEvent("/e/$title.ics", "\"1\"", title, start, end, allDay, "", "", false, tz)
    private fun d(s: String) = LocalDate.parse(s)

    @Test fun theMonthsGridIsSixWeeksFromMonday() {
        val g = CalendarRules.gridDays(YearMonth.of(2026, 3)) // the first is a Sunday
        assertEquals(42, g.size)
        assertEquals(listOf(d("2026-02-23"), d("2026-03-01"), d("2026-04-05")), listOf(g[0], g[6], g[41]))
        assertEquals(d("2026-06-01"), CalendarRules.gridDays(YearMonth.of(2026, 6))[0]) // the first is a Monday
    }

    @Test fun anEventIsOnEachOfItsDays() {
        // a time with a zone comes in UTC: 22:30 UTC is half past midnight the next day here
        val late = ev("Late", "2026-03-10T22:30:00Z", "2026-03-10T23:30:00Z", tz = "Europe/Athens")
        assertEquals(listOf(d("2026-03-11")), rules.daysOf(late))
        assertEquals(LocalTime.of(0, 30), rules.start(late).toLocalTime())
        // a time without a zone is local as it stands
        assertEquals(listOf(d("2026-03-10")), rules.daysOf(ev("Floating", "2026-03-10T22:30:00", "2026-03-10T23:30:00")))
        // all day: the end is the day after the last
        assertEquals(listOf(d("2026-03-10")), rules.daysOf(ev("Day", "2026-03-10", "2026-03-11", allDay = true)))
        assertEquals(listOf(d("2026-03-10"), d("2026-03-11"), d("2026-03-12")), rules.daysOf(ev("Trip", "2026-03-10", "2026-03-13", allDay = true)))
        // over midnight: both days; an end at midnight exactly is the day before
        assertEquals(listOf(d("2026-03-10"), d("2026-03-11")), rules.daysOf(ev("Night", "2026-03-10T23:00:00", "2026-03-11T01:00:00")))
        assertEquals(listOf(d("2026-03-10")), rules.daysOf(ev("Evening", "2026-03-10T20:00:00", "2026-03-11T00:00:00")))
        // no end, or one that cannot be read: its start's day
        assertEquals(listOf(d("2026-03-10")), rules.daysOf(ev("Point", "2026-03-10T08:00:00", "")))
        assertNull(rules.local("soon"))
    }

    @Test fun theDaysAndTheAgendaAreInOrderOfStart() {
        val events = listOf(ev("B", "2026-03-10T12:00:00", "2026-03-10T13:00:00"), ev("A", "2026-03-10T09:00:00", "2026-03-10T10:00:00"),
            ev("Trip", "2026-02-27", "2026-03-03", allDay = true), ev("April", "2026-04-02T09:00:00", "2026-04-02T10:00:00"))
        val by = rules.byDay(events)
        assertEquals(listOf("A", "B"), by.getValue(d("2026-03-10")).map { it.title })
        assertEquals(listOf("Trip"), by.getValue(d("2026-03-02")).map { it.title })
        assertFalse(by.containsKey(d("2026-03-03")))
        // the agenda of March: the trip that began in February is on the first; April's event is not in it
        val agenda = rules.agenda(events, YearMonth.of(2026, 3))
        assertEquals(listOf(d("2026-03-01") to listOf("Trip"), d("2026-03-10") to listOf("A", "B")), agenda.map { it.first to it.second.map { e -> e.title } })
    }

    @Test fun theFormsFieldsAndWhatIsSaved() {
        val f = rules.toFields(ev("Late", "2026-03-10T22:30:00Z", "2026-03-10T23:30:00Z", tz = "Europe/Athens"))
        assertEquals(CalendarRules.Fields(false, d("2026-03-11"), LocalTime.of(0, 30), d("2026-03-11"), LocalTime.of(1, 30)), f)
        // saved as local times: the zone goes with the event
        assertEquals("2026-03-11T00:30:00" to "2026-03-11T01:30:00", rules.fromFields(f))
        val trip = rules.toFields(ev("Trip", "2026-03-10", "2026-03-13", allDay = true))
        assertEquals(listOf(true, d("2026-03-10"), d("2026-03-12")), listOf(trip.allDay, trip.startDate, trip.endDate))
        assertEquals("2026-03-10" to "2026-03-13", rules.fromFields(trip))
        assertEquals("2026-05-04T09:00:00" to "2026-05-04T10:00:00", rules.fromFields(rules.fresh(d("2026-05-04"))))
        // what is sent: no href for a new event, the zone only with times
        val sent = CalEvent("", "", "Lunch", "2026-05-04T12:00:00", "2026-05-04T13:00:00", false, "Cafe", "", false, "").toFrame("Europe/Athens")
        assertEquals(mapOf("title" to "Lunch", "start" to "2026-05-04T12:00:00", "end" to "2026-05-04T13:00:00", "tz" to "Europe/Athens", "location" to "Cafe", "notes" to ""), sent)
        val day = CalEvent("/e/1.ics", "\"2\"", "Fair", "2026-05-04", "2026-05-05", true, "", "", false, "").toFrame("Europe/Athens")
        assertTrue(day["allday"] == true && "tz" !in day && day["href"] == "/e/1.ics" && day["etag"] == "\"2\"")
    }
}
