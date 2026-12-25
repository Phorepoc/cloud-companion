// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.drawable.Icon
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.media.MediaMetadata
import android.media.MediaPlayer
import android.media.session.MediaSession
import android.media.session.PlaybackState
import android.os.IBinder
import android.os.PowerManager
import android.os.SystemClock
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.MusicLibrary
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.Track
import com.bompotis.cloudcompanion.ui.MusicActivity
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.util.concurrent.CopyOnWriteArraySet

/**
 * What is playing, for the screens. The songs play in [MusicService], which goes on when the app's screens are left;
 * the screens tell it what to do through here.
 */
object Player {
    var queue: List<Track> = emptyList(); private set
    var index = -1; internal set
    var playing = false; internal set
    var loading = false; internal set
    var error = ""; internal set
    /** The device that sent what plays, by its name ("Play on" there); "" for music started here. */
    var from = ""; private set
    /** Whether what plays was sent by another device. */
    var sent = false; private set
    internal var position: () -> Int = { 0 }
    internal var duration: () -> Int = { 0 }

    val current: Track? get() = queue.getOrNull(index)
    /** Where the song is, and how long it is, in seconds. */
    val positionSeconds: Int get() = position() / 1000
    val durationSeconds: Int get() = duration() / 1000

    private val listeners = CopyOnWriteArraySet<() -> Unit>()
    fun listen(l: () -> Unit) { listeners += l }
    fun forget(l: () -> Unit) { listeners -= l }
    internal fun changed() = listeners.forEach { it() }

    /** Plays [songs] from song [i]. */
    fun play(ctx: Context, songs: List<Track>, i: Int) {
        queue = songs.toList()
        index = i
        sent = false
        from = ""
        send(ctx, MusicService.PLAY)
    }

    /** Plays [songs] from song [i] for the device named [sender], which sent them. */
    fun playSent(ctx: Context, songs: List<Track>, i: Int, sender: String) {
        play(ctx, songs, i)
        sent = true
        from = sender
        changed()
    }
    fun toggle(ctx: Context) = send(ctx, MusicService.TOGGLE)
    fun next(ctx: Context) = send(ctx, MusicService.NEXT)
    fun previous(ctx: Context) = send(ctx, MusicService.PREVIOUS)
    fun seek(ctx: Context, seconds: Int) = send(ctx, MusicService.SEEK, seconds)
    fun stop(ctx: Context) = send(ctx, MusicService.STOP)

    internal fun ended() { queue = emptyList(); index = -1; playing = false; loading = false; sent = false; from = ""; position = { 0 }; duration = { 0 }; changed() }

    private fun send(ctx: Context, action: String, value: Int = 0) {
        if (current == null) return
        ctx.startForegroundService(Intent(ctx, MusicService::class.java).setAction(action).putExtra("value", value))
    }
}

/**
 * The music player: a song streams from the owner's files (its file's address, as the web app plays it) and goes on with
 * the screen off or another app in front. The phone's own media controls work it: the notification, the lock screen,
 * a headset's buttons. It pauses when headphones are pulled out or another app takes the sound.
 */
class MusicService : Service() {
    private val scope = MainScope()
    private lateinit var media: MediaSession
    private lateinit var audio: AudioManager
    private var player: MediaPlayer? = null
    private var prepared = false
    private var loadJob: Job? = null
    private var art: Bitmap? = null
    private var resumeOnFocus = false
    private var foreground = false

    private val focus: AudioFocusRequest by lazy {
        AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
            .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build())
            .setOnAudioFocusChangeListener { change ->
                when (change) {
                    AudioManager.AUDIOFOCUS_LOSS -> { resumeOnFocus = false; pause() }
                    AudioManager.AUDIOFOCUS_LOSS_TRANSIENT -> { resumeOnFocus = Player.playing; pause() }
                    AudioManager.AUDIOFOCUS_GAIN -> if (resumeOnFocus) { resumeOnFocus = false; resume() }
                }
            }.build()
    }

    // headphones pulled out: the music does not go on from the speaker
    private val noisy = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) = pause()
    }

    // the app forgot its server (Disconnect, or the server signed this device out): its music ends with it
    private val signedOut = object : Session.Listener {
        override fun onSession() { if ((application as CloudApp).session.status == Session.Status.SIGNED_OUT) end() }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        audio = getSystemService(AudioManager::class.java)
        getSystemService(NotificationManager::class.java).createNotificationChannel(
            NotificationChannel(CHANNEL, getString(R.string.music_channel), NotificationManager.IMPORTANCE_LOW).apply { setShowBadge(false) })
        media = MediaSession(this, "cloud-companion-music").apply {
            setCallback(object : MediaSession.Callback() {
                override fun onPlay() = resume()
                override fun onPause() = pause()
                override fun onSkipToNext() = next()
                override fun onSkipToPrevious() = previous()
                override fun onSeekTo(pos: Long) = seek(pos.toInt())
                override fun onStop() = end()
            })
            setSessionActivity(PendingIntent.getActivity(this@MusicService, 0, Intent(this@MusicService, MusicActivity::class.java), PendingIntent.FLAG_IMMUTABLE))
            isActive = true
        }
        registerReceiver(noisy, IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY))
        (application as CloudApp).session.addListener(signedOut)
        Player.position = { if (prepared) player?.currentPosition ?: 0 else 0 }
        Player.duration = { if (prepared) player?.duration?.coerceAtLeast(0) ?: 0 else 0 }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        show() // a service started to play says so at once
        when (intent?.action) {
            PLAY -> load(Player.index)
            TOGGLE -> if (Player.playing) pause() else resume()
            NEXT -> next()
            PREVIOUS -> previous()
            SEEK -> seek(intent.getIntExtra("value", 0) * 1000)
            STOP -> end()
            else -> if (Player.current == null) end()
        }
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        unregisterReceiver(noisy)
        (application as CloudApp).session.removeListener(signedOut)
        loadJob?.cancel()
        scope.cancel()
        player?.release()
        player = null
        prepared = false
        audio.abandonAudioFocusRequest(focus)
        media.isActive = false
        media.release()
        Player.ended()
        super.onDestroy()
    }

    // ---- the song ----

    private fun load(i: Int) {
        val track = Player.queue.getOrNull(i) ?: return end()
        loadJob?.cancel()
        player?.release()
        player = null
        prepared = false
        art = null
        Player.index = i
        Player.error = ""
        Player.loading = true
        Player.playing = true // it is meant to play: the button shows Pause while it loads
        update()
        val session = (application as CloudApp).session
        loadJob = scope.launch {
            try {
                val address = session.api { rest, c -> rest.absolute(rest.fileTicket(c, track.path)) }
                if (audio.requestAudioFocus(focus) != AudioManager.AUDIOFOCUS_REQUEST_GRANTED) { Player.playing = false; Player.loading = false; update(); return@launch }
                player = MediaPlayer().apply {
                    setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build())
                    setWakeMode(this@MusicService, PowerManager.PARTIAL_WAKE_LOCK) // the song goes on with the screen off
                    setOnPreparedListener {
                        prepared = true
                        Player.loading = false
                        if (Player.playing) it.start()
                        update()
                    }
                    setOnCompletionListener { if (prepared) { if (Player.index < Player.queue.size - 1) load(Player.index + 1) else { Player.playing = false; it.seekTo(0); update() } } }
                    setOnErrorListener { _, _, _ -> failed(getString(R.string.song_cannot_play)); true }
                    setDataSource(address)
                    prepareAsync()
                }
                if (track.cover.isNotEmpty()) {
                    val picture = try {
                        session.api { rest, c -> rest.read(rest.fileTicket(c, track.cover)) { stream, _ -> stream.readBytes() } }.let { b ->
                            withContext(Dispatchers.Default) {
                                val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                                BitmapFactory.decodeByteArray(b, 0, b.size, bounds)
                                var sample = 1
                                while (maxOf(bounds.outWidth, bounds.outHeight) / (sample * 2) >= 512) sample *= 2
                                BitmapFactory.decodeByteArray(b, 0, b.size, BitmapFactory.Options().apply { inSampleSize = sample })
                            }
                        }
                    } catch (e: ApiException) { null } catch (e: java.io.IOException) { null }
                    if (picture != null && Player.current == track) { art = picture; update() }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                failed(e.message.orEmpty())
            } catch (e: Exception) { // an address the player does not take
                failed(getString(R.string.song_cannot_play))
            }
        }
    }

    private fun failed(message: String) {
        prepared = false
        Player.error = message
        Player.playing = false
        Player.loading = false
        update()
    }

    private fun resume() {
        val p = player
        if (Player.current == null) return
        if (p == null || !prepared) { if (!Player.loading) load(Player.index) else { Player.playing = true; update() }; return }
        if (audio.requestAudioFocus(focus) != AudioManager.AUDIOFOCUS_REQUEST_GRANTED) return
        p.start()
        Player.playing = true
        update()
    }

    private fun pause() {
        if (prepared) player?.pause()
        Player.playing = false
        update()
    }

    private fun next() { if (Player.index < Player.queue.size - 1) load(Player.index + 1) }

    private fun previous() {
        val to = MusicLibrary.previous(Player.index, Player.position())
        if (to == Player.index) { if (prepared) seek(0) else load(to) } else load(to)
    }

    private fun seek(ms: Int) {
        if (prepared) player?.seekTo(ms.coerceIn(0, Player.duration()))
        update()
    }

    private fun end() {
        stopForeground(STOP_FOREGROUND_REMOVE)
        foreground = false
        stopSelf()
    }

    // ---- what the phone shows of it ----

    private fun action(name: String) = PendingIntent.getForegroundService(this, name.hashCode(), Intent(this, MusicService::class.java).setAction(name), PendingIntent.FLAG_IMMUTABLE)

    private fun notification(): Notification {
        val t = Player.current
        // the previous, play, pause and next signs are Android's own (the platform's media icons)
        fun button(icon: Int, label: Int, name: String) = Notification.Action.Builder(Icon.createWithResource(this, icon), getString(label), action(name)).build()
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_music)
            .setContentTitle(t?.title ?: getString(R.string.music))
            .setContentText(listOfNotNull(t?.artist, t?.album).filter { it.isNotEmpty() }.joinToString(" · "))
            .setLargeIcon(art)
            .setVisibility(Notification.VISIBILITY_PUBLIC)
            .setOngoing(Player.playing)
            .setContentIntent(PendingIntent.getActivity(this, 0, Intent(this, MusicActivity::class.java), PendingIntent.FLAG_IMMUTABLE))
            .setDeleteIntent(action(STOP))
            .addAction(button(android.R.drawable.ic_media_previous, R.string.previous, PREVIOUS))
            .addAction(if (Player.playing) button(android.R.drawable.ic_media_pause, R.string.pause, TOGGLE) else button(android.R.drawable.ic_media_play, R.string.play, TOGGLE))
            .addAction(button(android.R.drawable.ic_media_next, R.string.next, NEXT))
            .setStyle(Notification.MediaStyle().setMediaSession(media.sessionToken).setShowActionsInCompactView(0, 1, 2))
            .build()
    }

    // The player's notification is its media session's (MediaStyle with the session's token). Android shows such a one as
    // its media controls whether or not the app may post notifications, so the app does not ask for that permission, and
    // lint's NotificationPermission does not apply. Seen on API 37 with the permission never granted: the controls are
    // in the shade, playing and paused.
    @SuppressLint("NotificationPermission")
    private fun show() {
        if (foreground) getSystemService(NotificationManager::class.java).notify(NOTE, notification())
        else { startForeground(NOTE, notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK); foreground = true }
    }

    /** Tells the phone and the screens what is playing now. */
    private fun update() {
        val t = Player.current
        media.setMetadata(MediaMetadata.Builder()
            .putString(MediaMetadata.METADATA_KEY_TITLE, t?.title.orEmpty())
            .putString(MediaMetadata.METADATA_KEY_ARTIST, t?.artist.orEmpty())
            .putString(MediaMetadata.METADATA_KEY_ALBUM, t?.album.orEmpty())
            .putLong(MediaMetadata.METADATA_KEY_DURATION, if (prepared) Player.duration().toLong() else -1L)
            .apply { art?.let { putBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART, it) } }
            .build())
        val state = when { Player.error.isNotEmpty() -> PlaybackState.STATE_ERROR; Player.loading -> PlaybackState.STATE_BUFFERING; Player.playing -> PlaybackState.STATE_PLAYING; else -> PlaybackState.STATE_PAUSED }
        media.setPlaybackState(PlaybackState.Builder()
            .setActions(PlaybackState.ACTION_PLAY or PlaybackState.ACTION_PAUSE or PlaybackState.ACTION_PLAY_PAUSE or PlaybackState.ACTION_SKIP_TO_NEXT or
                PlaybackState.ACTION_SKIP_TO_PREVIOUS or PlaybackState.ACTION_SEEK_TO or PlaybackState.ACTION_STOP)
            .setState(state, Player.position().toLong(), if (Player.playing && prepared) 1f else 0f, SystemClock.elapsedRealtime())
            .apply { if (Player.error.isNotEmpty()) setErrorMessage(Player.error) }
            .build())
        show()
        // paused: the notification may be swiped away, which ends the music; playing, it stays
        if (!Player.playing && !Player.loading && foreground) { stopForeground(STOP_FOREGROUND_DETACH); foreground = false }
        Player.changed()
    }

    companion object {
        const val PLAY = "play"
        const val TOGGLE = "toggle"
        const val NEXT = "next"
        const val PREVIOUS = "previous"
        const val SEEK = "seek"
        const val STOP = "stop"
        private const val CHANNEL = "music"
        private const val NOTE = 7
    }
}
