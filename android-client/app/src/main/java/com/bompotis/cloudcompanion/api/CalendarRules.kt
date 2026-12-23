// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import java.time.DayOfWeek
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.OffsetDateTime
import java.time.YearMonth
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/**
 * The calendar's arithmetic, by the same rules as the web app (web/src/dates.ts and pages/CalendarPage.vue): which days
 * an event is on, the month's grid, the agenda, and an event's start and end as the fields of its form.
 */
class CalendarRules(private val zone: ZoneId = ZoneId.systemDefault()) {
    /** The form's fields: local dates and times; an all-day event's [endDate] is its last day. */
    data class Fields(val allDay: Boolean, val startDate: LocalDate, val startTime: LocalTime, val endDate: LocalDate, val endTime: LocalTime)

    /** A start or an end as this phone's local time: a date is its midnight, a time with a zone is moved to this one. */
    fun local(iso: String): LocalDateTime? = try {
        when {
            iso.isEmpty() -> null
            iso.length == 10 -> LocalDate.parse(iso).atStartOfDay()
            iso.endsWith("Z") || Regex("[+-]\\d\\d:?\\d\\d$").containsMatchIn(iso) -> OffsetDateTime.parse(iso).atZoneSameInstant(zone).toLocalDateTime()
            else -> LocalDateTime.parse(iso)
        }
    } catch (e: Exception) { null }

    fun start(e: CalEvent): LocalDateTime = local(e.start) ?: LocalDate.MIN.atStartOfDay()
    private fun end(e: CalEvent): LocalDateTime = local(e.end) ?: start(e)

    /** The days an event covers: a multi-day or all-day event is on each of them (an end at midnight is the day before). */
    fun daysOf(e: CalEvent): List<LocalDate> {
        val s = start(e)
        var last = end(e)
        if (e.allDay) last = last.minusDays(1)
        else if (last > s && last.toLocalTime() == LocalTime.MIDNIGHT) last = last.minusDays(1)
        val out = ArrayList<LocalDate>()
        var d = s.toLocalDate()
        while (!d.atStartOfDay().isAfter(last) && out.size < 60) { out += d; d = d.plusDays(1) }
        return out.ifEmpty { listOf(s.toLocalDate()) }
    }

    /** The events by start, and on each of their days. */
    fun byDay(events: List<CalEvent>): Map<LocalDate, List<CalEvent>> {
        val m = LinkedHashMap<LocalDate, MutableList<CalEvent>>()
        for (e in events.sortedBy { start(it) }) for (d in daysOf(e)) m.getOrPut(d) { ArrayList() } += e
        return m
    }

    /** The agenda of [month]: its events by the day they start (one that began before the month is on its first day). */
    fun agenda(events: List<CalEvent>, month: YearMonth): List<Pair<LocalDate, List<CalEvent>>> {
        val m = LinkedHashMap<LocalDate, MutableList<CalEvent>>()
        for (e in events.sortedBy { start(it) }) {
            var d = start(e).toLocalDate()
            if (d < month.atDay(1)) d = month.atDay(1)
            if (d > month.atEndOfMonth()) continue
            m.getOrPut(d) { ArrayList() } += e
        }
        return m.map { it.key to it.value }
    }

    fun toFields(e: CalEvent): Fields {
        val s = start(e)
        var en = end(e)
        if (e.allDay) { // the calendar stores the day after the last; the form shows the last day
            en = en.minusDays(1)
            if (en < s) en = s
            return Fields(true, s.toLocalDate(), LocalTime.of(9, 0), en.toLocalDate(), LocalTime.of(10, 0))
        }
        return Fields(false, s.toLocalDate(), s.toLocalTime().withSecond(0).withNano(0), en.toLocalDate(), en.toLocalTime().withSecond(0).withNano(0))
    }

    /** The start and end an event is saved with: dates for an all-day one, local times otherwise (the zone goes with the event). */
    fun fromFields(f: Fields): Pair<String, String> {
        if (f.allDay) return f.startDate.toString() to f.endDate.plusDays(1).toString()
        val t = DateTimeFormatter.ofPattern("HH:mm")
        return "${f.startDate}T${f.startTime.format(t)}:00" to "${f.endDate}T${f.endTime.format(t)}:00"
    }

    /** What a new event starts as: an hour from nine on [day]. */
    fun fresh(day: LocalDate) = Fields(false, day, LocalTime.of(9, 0), day, LocalTime.of(10, 0))

    companion object {
        /** The 42 days of a month's grid: whole weeks from Monday, with the days of the months beside it. */
        fun gridDays(month: YearMonth): List<LocalDate> {
            val first = month.atDay(1)
            val start = first.minusDays(((first.dayOfWeek.value - DayOfWeek.MONDAY.value + 7) % 7).toLong())
            return List(42) { start.plusDays(it.toLong()) }
        }
    }
}
