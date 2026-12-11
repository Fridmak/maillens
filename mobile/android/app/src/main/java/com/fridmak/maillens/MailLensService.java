package com.fridmak.maillens;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Binder;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.PowerManager;

import java.util.TimeZone;

import mobile.App;
import mobile.Mobile;

/**
 * Keeps the Go server and background digest runs alive while the app is away.
 *
 * The service owns the only MailLens instance in the process. The activity
 * binds to it for the loopback URL and token; closing the activity no longer
 * stops the server, so a manual run finishes and the configured background
 * interval keeps working. Android requires the ongoing notification for a
 * foreground service; its stop action ends the server and reports the stopped
 * state to a bound activity, which can start the server again without leaving
 * the screen.
 */
public final class MailLensService extends Service {
    /** Action that stops the service and the Go server. */
    static final String ACTION_STOP = "com.fridmak.maillens.action.STOP";

    /**
     * Action delivered when the user swipes the ongoing notification away.
     *
     * Android 14+ lets users dismiss foreground-service notifications despite
     * {@code setOngoing}; the service reposts its notification at once so the
     * collection state stays visible while the service keeps running.
     */
    static final String ACTION_REPOST_ONGOING = "com.fridmak.maillens.action.REPOST_ONGOING";

    /** Channel for the ongoing foreground notification. */
    static final String CHANNEL_BACKGROUND = "maillens_background";

    /** Channel for new-mail notifications. */
    static final String CHANNEL_MAIL = "maillens_mail";

    private static final int ONGOING_ID = 1;

    /** Persistent state that survives a service recreation. */
    static final String PREFS_NAME = "maillens_lifecycle";

    static final String PREF_FOREGROUND_PENDING = "foreground_pending";

    /** Wake lock expiry; the refresh runnable below renews it while active. */
    private static final long WAKE_LOCK_TIMEOUT_MS = 10 * 60 * 1000L;

    /** Wake lock renewal cadence, half the timeout. */
    private static final long WAKE_LOCK_REFRESH_MS = 5 * 60 * 1000L;

    /** Notification id used when the system refuses the foreground start. */
    private static final int FOREGROUND_BLOCKED_ID = 2;

    /** Receives the server instance or a startup error. */
    public interface Listener {
        /** Called when the Go server is listening. */
        void onReady(App app);

        /** Called when the server could not start. */
        void onFailed(Exception error);

        /** Called after the server stopped while the activity was bound. */
        void onStopped();
    }

    /** Binder that exposes the service to the activity. */
    public final class LocalBinder extends Binder {
        /** Returns the running service. */
        MailLensService service() {
            return MailLensService.this;
        }
    }

    private final IBinder binder = new LocalBinder();
    private final Object lifecycle = new Object();
    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private volatile App app;
    private volatile Listener listener;
    private volatile boolean destroyed;
    private volatile boolean foregroundPending;
    /** Startup failure that a listener connected after the failure must see. */
    private volatile Exception lastFailure;
    private boolean starting;
    private boolean stopping;
    private boolean startWanted;
    /** True while the ongoing notification is posted for a live foreground run. */
    private boolean foregroundActive;
    private long stopEpoch;
    private volatile int lastStartId;
    private PowerManager.WakeLock wakeLock;

    /**
     * Renews the wake lock while the foreground run is alive.
     *
     * The lock is acquired with a timeout so a wedged service cannot hold the
     * CPU forever; this runnable re-acquires before expiry and stops itself
     * when the run ends.
     */
    private final Runnable wakeLockRefresh = new Runnable() {
        @Override
        public void run() {
            synchronized (lifecycle) {
                if (destroyed || stopping || !foregroundActive) {
                    return;
                }
            }
            acquireWakeLock();
            mainHandler.postDelayed(this, WAKE_LOCK_REFRESH_MS);
        }
    };

    @Override
    public void onCreate() {
        super.onCreate();
        foregroundPending = getSharedPreferences(PREFS_NAME, MODE_PRIVATE)
                .getBoolean(PREF_FOREGROUND_PENDING, false);
        acquireWakeLock();
        createChannels();
    }

    /**
     * Keeps the CPU awake while the service runs, so short background intervals
     * are not postponed by the screen turning off.
     *
     * The lock carries a timeout: {@link #wakeLockRefresh} renews it while the
     * foreground run is alive, and a wedged service loses the lock instead of
     * holding the CPU forever. A partial wake lock does not keep the screen
     * on; the ongoing notification still tells the user that collection is
     * active. Repeated calls are harmless, which lets the start paths share
     * the same guard.
     */
    private void acquireWakeLock() {
        synchronized (lifecycle) {
            if (wakeLock != null && wakeLock.isHeld()) {
                return;
            }
            PowerManager manager = getSystemService(PowerManager.class);
            if (manager == null) {
                return;
            }
            PowerManager.WakeLock lock = manager.newWakeLock(
                    PowerManager.PARTIAL_WAKE_LOCK, "maillens:background");
            lock.setReferenceCounted(false);
            lock.acquire(WAKE_LOCK_TIMEOUT_MS);
            wakeLock = lock;
        }
    }

    /** Releases the wake lock; a missing or already released lock is fine. */
    private void releaseWakeLock() {
        PowerManager.WakeLock lock;
        synchronized (lifecycle) {
            lock = wakeLock;
            wakeLock = null;
        }
        if (lock != null && lock.isHeld()) {
            lock.release();
        }
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && ACTION_REPOST_ONGOING.equals(intent.getAction())) {
            // The user swiped the ongoing notification away. Repost it at once
            // while the foreground run is alive; a stopped or destroyed
            // service must never resurrect itself from this signal.
            boolean active;
            synchronized (lifecycle) {
                active = foregroundActive && !destroyed && !stopping;
            }
            if (active) {
                int text = app == null ? R.string.notification_starting : R.string.notification_running;
                if (startForegroundNow(getString(text))) {
                    return START_STICKY;
                }
            }
            return START_NOT_STICKY;
        }
        if (intent != null && ACTION_STOP.equals(intent.getAction())) {
            boolean alreadyStopping;
            synchronized (lifecycle) {
                alreadyStopping = stopping;
                stopping = true;
                startWanted = false;
                foregroundActive = false;
                // A start that is already inside Mobile.startVersioned must
                // notice that this stop was requested after it began.
                stopEpoch++;
            }
            stopForeground(STOP_FOREGROUND_REMOVE);
            mainHandler.removeCallbacks(wakeLockRefresh);
            if (alreadyStopping) {
                // A stop worker is already winding the server down; it owns
                // the lifecycle transition and reports the stopped state.
                stopSelf(startId);
            } else {
                stopAppAndSelf(startId, true);
            }
            return START_NOT_STICKY;
        }
        synchronized (lifecycle) {
            if (destroyed) {
                return START_NOT_STICKY;
            }
            startWanted = true;
            lastFailure = null;
            // Pair the command id with the request it represents: the worker
            // copies it only together with startWanted, so a newer command
            // can never lend its id to an older start attempt.
            lastStartId = startId;
        }
        int text = app == null ? R.string.notification_starting : R.string.notification_running;
        if (!startForegroundNow(getString(text))) {
            // A background start may be forbidden on Android 12+. Persist the
            // state and tell the user instead of silently disabling the
            // background forever; the next start from the activity retries.
            rememberForegroundFailure();
            IllegalStateException error = new IllegalStateException(
                    getString(R.string.error_foreground_blocked));
            boolean alreadyStopping;
            synchronized (lifecycle) {
                alreadyStopping = stopping;
                stopping = true;
                startWanted = false;
                foregroundActive = false;
                stopEpoch++;
                lastFailure = error;
            }
            notifyFailed(error);
            mainHandler.removeCallbacks(wakeLockRefresh);
            if (alreadyStopping) {
                stopSelf(startId);
            } else {
                stopForeground(STOP_FOREGROUND_REMOVE);
                stopAppAndSelf(startId, false);
            }
            return START_NOT_STICKY;
        }
        synchronized (lifecycle) {
            foregroundActive = true;
        }
        clearForegroundFailure();
        acquireWakeLock();
        mainHandler.removeCallbacks(wakeLockRefresh);
        mainHandler.postDelayed(wakeLockRefresh, WAKE_LOCK_REFRESH_MS);
        ensureStarted();
        return START_STICKY;
    }

    @Override
    public IBinder onBind(Intent intent) {
        return binder;
    }

    /**
     * Registers the activity listener and delivers the current outcome.
     *
     * A remembered startup failure is replayed for an activity that connected
     * after the failure, so its screen never stays on the startup message.
     */
    public void setListener(Listener value) {
        App current;
        Exception failure;
        synchronized (lifecycle) {
            listener = value;
            // A stop owns the app while it is winding down; delivering onReady
            // here would show a page for a server that is already closing.
            current = value == null || stopping ? null : app;
            failure = value == null ? null : lastFailure;
        }
        if (value == null) {
            return;
        }
        if (current != null) {
            value.onReady(current);
        } else if (failure != null) {
            value.onFailed(failure);
        }
    }

    /**
     * Starts the Go server once, off the main thread.
     *
     * The worker waits for an in-flight stop before it calls into Go. That
     * ordering is what keeps a quick stop-to-start cycle from running two Go
     * servers and deleting the run lock of the digest that is still winding
     * down. A start request that arrives while the stop is running is kept in
     * startWanted and served after the stop completes.
     */
    private void ensureStarted() {
        synchronized (lifecycle) {
            if (destroyed || starting || app != null) {
                return;
            }
            starting = true;
        }
        startWorker();
    }

    /** Posts the ongoing notification that makes the process foreground. */
    private boolean startForegroundNow(String text) {
        Notification notification = buildOngoing(text);
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                startForeground(ONGOING_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
            } else {
                startForeground(ONGOING_ID, notification);
            }
            return true;
        } catch (RuntimeException error) {
            // A restricted background start must not crash a sticky restart.
            return false;
        }
    }

    /**
     * Remembers that the system refused the foreground start and explains the
     * suspended background in a regular notification.
     *
     * The next start, normally when the user opens the activity, retries and
     * clears the flag. This replaces the previous silent stopSelf().
     */
    private void rememberForegroundFailure() {
        if (foregroundPending) {
            return;
        }
        foregroundPending = true;
        getSharedPreferences(PREFS_NAME, MODE_PRIVATE)
                .edit()
                .putBoolean(PREF_FOREGROUND_PENDING, true)
                .apply();
        NotificationManager manager = getSystemService(NotificationManager.class);
        if (manager == null) {
            return;
        }
        Intent open = new Intent(this, MainActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent content = PendingIntent.getActivity(this, 2, open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        String text = getString(R.string.notification_foreground_blocked);
        Notification notification = new Notification.Builder(this, CHANNEL_BACKGROUND)
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(getString(R.string.notification_title))
                .setContentText(text)
                .setStyle(new Notification.BigTextStyle().bigText(text))
                .setContentIntent(content)
                .setAutoCancel(false)
                .build();
        manager.notify(FOREGROUND_BLOCKED_ID, notification);
    }

    /** Clears a persisted foreground refusal after a successful start. */
    private void clearForegroundFailure() {
        if (!foregroundPending) {
            return;
        }
        foregroundPending = false;
        getSharedPreferences(PREFS_NAME, MODE_PRIVATE)
                .edit()
                .putBoolean(PREF_FOREGROUND_PENDING, false)
                .apply();
        NotificationManager manager = getSystemService(NotificationManager.class);
        if (manager != null) {
            manager.cancel(FOREGROUND_BLOCKED_ID);
        }
    }

    /**
     * Stops the Go server off the main thread and then stops the service.
     *
     * The stop completion is published through the lifecycle monitor before
     * stopSelf: a start request that arrives meanwhile waits for the Go server
     * to finish, then brings up a fresh instance. stopSelf(startId) only stops
     * the service when no newer start command has arrived, so a quick
     * stop-to-start cycle is not torn down by the old stop.
     *
     * The wake lock is released as soon as the server is down. A bound
     * activity keeps the service object alive, so without this release the
     * CPU would stay awake until onDestroy, which may never come.
     */
    private void stopAppAndSelf(int stopId, boolean notifyListener) {
        new Thread(() -> {
            App current;
            synchronized (lifecycle) {
                current = app;
                app = null;
            }
            if (current != null) {
                current.stop();
            }
            boolean restart;
            boolean keepWakeLock;
            synchronized (lifecycle) {
                stopping = false;
                restart = startWanted && !destroyed && app == null && !starting;
                keepWakeLock = startWanted && !destroyed;
                if (restart) {
                    // The stop won the race against a start worker that had
                    // already exited; serve the pending start here. The worker
                    // consumes startWanted itself.
                    starting = true;
                }
                lifecycle.notifyAll();
            }
            if (restart) {
                startWorker();
            }
            if (!keepWakeLock) {
                releaseWakeLock();
            }
            if (notifyListener) {
                notifyStopped();
            }
            stopSelf(stopId);
        }, "maillens-stop").start();
    }

    /** Starts the worker thread for a claimed start slot. */
    private void startWorker() {
        new Thread(() -> {
            try {
                for (;;) {
                    long epoch;
                    int attemptStartId;
                    synchronized (lifecycle) {
                        while (stopping && !destroyed) {
                            try {
                                lifecycle.wait();
                            } catch (InterruptedException interrupted) {
                                Thread.currentThread().interrupt();
                                return;
                            }
                        }
                        if (destroyed || !startWanted) {
                            return;
                        }
                        startWanted = false;
                        epoch = stopEpoch;
                        // A newer start command may replace lastStartId while
                        // Go is starting; this attempt keeps the id it serves.
                        attemptStartId = lastStartId;
                    }
                    acquireWakeLock();
                    App started;
                    try {
                        started = Mobile.startVersioned(
                                getFilesDir().getAbsolutePath(),
                                TimeZone.getDefault().getID(),
                                TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000,
                                new AndroidNotifier(this),
                                new AndroidSecretCipher(),
                                BuildConfig.VERSION_NAME);
                    } catch (Exception error) {
                        boolean reportFailure;
                        synchronized (lifecycle) {
                            // A stop or a newer start owns the lifecycle now;
                            // reporting this attempt would race with it.
                            reportFailure = !destroyed && !stopping
                                    && stopEpoch == epoch && !startWanted;
                            if (reportFailure) {
                                lastFailure = error;
                            }
                        }
                        if (reportFailure) {
                            notifyFailed(error);
                            releaseWakeLock();
                            stopSelf(attemptStartId);
                        }
                        return;
                    }
                    boolean discarded;
                    synchronized (lifecycle) {
                        discarded = destroyed || stopping || stopEpoch != epoch;
                        if (!discarded) {
                            app = started;
                            lastFailure = null;
                        }
                    }
                    if (discarded) {
                        started.stop();
                        continue;
                    }
                    deliverReady(started, epoch);
                    return;
                }
            } finally {
                boolean restart;
                synchronized (lifecycle) {
                    starting = false;
                    restart = startWanted && !destroyed && !stopping && app == null;
                    lifecycle.notifyAll();
                }
                if (restart) {
                    ensureStarted();
                }
            }
        }, "maillens-start").start();
    }

    /**
     * Publishes a started app on the main thread.
     *
     * ACTION_STOP also runs on the main thread, so the check here is ordered
     * after any stop that was requested while Go was starting. A stale publish
     * must neither deliver onReady for a closing app nor re-post the ongoing
     * notification after stopForeground removed it.
     */
    private void deliverReady(App ready, long epoch) {
        mainHandler.post(() -> {
            synchronized (lifecycle) {
                if (destroyed || stopping || stopEpoch != epoch || app != ready) {
                    return;
                }
            }
            updateOngoing(getString(R.string.notification_running));
            Listener current = listener;
            if (current != null) {
                current.onReady(ready);
            }
        });
    }

    /** Delivers a startup failure unless a newer start has replaced it. */
    private void notifyFailed(Exception error) {
        mainHandler.post(() -> {
            synchronized (lifecycle) {
                if (destroyed || lastFailure != error) {
                    return;
                }
            }
            Listener current = listener;
            if (current != null) {
                current.onFailed(error);
            }
        });
    }

    /** Delivers the stopped state unless a start already replaced the stop. */
    private void notifyStopped() {
        mainHandler.post(() -> {
            synchronized (lifecycle) {
                if (destroyed || stopping || startWanted
                        || app != null || lastFailure != null) {
                    return;
                }
            }
            Listener current = listener;
            if (current != null) {
                current.onStopped();
            }
        });
    }

    /** Replaces the text of the ongoing notification. */
    private void updateOngoing(String text) {
        boolean active;
        synchronized (lifecycle) {
            active = foregroundActive;
        }
        if (active) {
            // Re-post through startForeground so the update re-binds to the
            // foreground state instead of looking like a plain notification
            // the user can dismiss for good.
            startForegroundNow(text);
            return;
        }
        NotificationManager manager = getSystemService(NotificationManager.class);
        if (manager != null) {
            manager.notify(ONGOING_ID, buildOngoing(text));
        }
    }

    /** Builds the ongoing notification with an open and a stop action. */
    private Notification buildOngoing(String text) {
        Intent open = new Intent(this, MainActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent content = PendingIntent.getActivity(this, 0, open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Intent stop = new Intent(this, MailLensService.class).setAction(ACTION_STOP);
        PendingIntent stopIntent = PendingIntent.getService(this, 1, stop,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        // Android 14+ allows dismissing even ongoing foreground notifications.
        // The delete intent reposts this notification immediately, so a swipe
        // only flickers it instead of hiding a running collector.
        Intent dismissed = new Intent(this, MailLensService.class).setAction(ACTION_REPOST_ONGOING);
        PendingIntent dismissedIntent = PendingIntent.getService(this, 3, dismissed,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Notification.Builder builder = new Notification.Builder(this, CHANNEL_BACKGROUND)
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(getString(R.string.notification_title))
                .setContentText(text)
                .setContentIntent(content)
                .setOngoing(true)
                .setAutoCancel(false)
                .setOnlyAlertOnce(true)
                .setShowWhen(false)
                .setCategory(Notification.CATEGORY_SERVICE)
                .setDeleteIntent(dismissedIntent)
                .setFlag(Notification.FLAG_NO_CLEAR, true)
                .addAction(R.drawable.ic_notification, getString(R.string.notification_stop), stopIntent);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        }
        return builder.build();
    }

    /** Creates both notification channels; repeated calls are harmless. */
    private void createChannels() {
        NotificationManager manager = getSystemService(NotificationManager.class);
        if (manager == null) {
            return;
        }
        NotificationChannel background = new NotificationChannel(
                CHANNEL_BACKGROUND,
                getString(R.string.notification_channel_background),
                NotificationManager.IMPORTANCE_LOW);
        background.setDescription(getString(R.string.notification_channel_background_hint));
        manager.createNotificationChannel(background);

        NotificationChannel mail = new NotificationChannel(
                CHANNEL_MAIL,
                getString(R.string.notification_channel_mail),
                NotificationManager.IMPORTANCE_DEFAULT);
        mail.setDescription(getString(R.string.notification_channel_mail_hint));
        manager.createNotificationChannel(mail);
    }

    @Override
    public void onDestroy() {
        App current;
        synchronized (lifecycle) {
            destroyed = true;
            foregroundActive = false;
            listener = null;
            current = app;
            app = null;
            lifecycle.notifyAll();
        }
        mainHandler.removeCallbacks(wakeLockRefresh);
        if (current != null) {
            // Avoid blocking the main thread while a digest run is winding down.
            new Thread(current::stop, "maillens-destroy").start();
        }
        releaseWakeLock();
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }
}
