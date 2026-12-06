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
import android.os.IBinder;
import android.os.PowerManager;

import java.util.TimeZone;
import java.util.concurrent.atomic.AtomicBoolean;

import mobile.App;
import mobile.Mobile;

/**
 * Keeps the Go server and background digest runs alive while the app is away.
 *
 * The service owns the only MailLens instance in the process. The activity
 * binds to it for the loopback URL and token; closing the activity no longer
 * stops the server, so a manual run finishes and the configured background
 * interval keeps working. Android requires the ongoing notification for a
 * foreground service; its stop action ends the service and the server.
 */
public final class MailLensService extends Service {
    /** Action that stops the service and the Go server. */
    static final String ACTION_STOP = "com.fridmak.maillens.action.STOP";

    /** Channel for the ongoing foreground notification. */
    static final String CHANNEL_BACKGROUND = "maillens_background";

    /** Channel for new-mail notifications. */
    static final String CHANNEL_MAIL = "maillens_mail";

    private static final int ONGOING_ID = 1;

    /** Receives the server instance or a startup error. */
    public interface Listener {
        /** Called when the Go server is listening. */
        void onReady(App app);

        /** Called when the server could not start. */
        void onFailed(Exception error);
    }

    /** Binder that exposes the service to the activity. */
    public final class LocalBinder extends Binder {
        /** Returns the running service. */
        MailLensService service() {
            return MailLensService.this;
        }
    }

    private final IBinder binder = new LocalBinder();
    private final AtomicBoolean starting = new AtomicBoolean();
    private final Object lifecycle = new Object();
    private volatile App app;
    private volatile Listener listener;
    private volatile boolean destroyed;
    private volatile boolean stopping;
    private PowerManager.WakeLock wakeLock;

    @Override
    public void onCreate() {
        super.onCreate();
        acquireWakeLock();
        createChannels();
    }

    /**
     * Keeps the CPU awake while the service runs, so short background intervals
     * are not postponed by the screen turning off.
     *
     * A partial wake lock does not keep the screen on; the ongoing notification
     * still tells the user that collection is active.
     */
    private void acquireWakeLock() {
        PowerManager manager = getSystemService(PowerManager.class);
        if (manager == null) {
            return;
        }
        PowerManager.WakeLock lock = manager.newWakeLock(
                PowerManager.PARTIAL_WAKE_LOCK, "maillens:background");
        lock.setReferenceCounted(false);
        lock.acquire();
        wakeLock = lock;
    }

    /** Releases the wake lock; a missing or already released lock is fine. */
    private void releaseWakeLock() {
        PowerManager.WakeLock lock = wakeLock;
        wakeLock = null;
        if (lock != null && lock.isHeld()) {
            lock.release();
        }
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && ACTION_STOP.equals(intent.getAction())) {
            synchronized (lifecycle) {
                stopping = true;
            }
            stopForeground(STOP_FOREGROUND_REMOVE);
            stopAppAndSelf();
            return START_NOT_STICKY;
        }
        synchronized (lifecycle) {
            stopping = false;
        }
        int text = app == null ? R.string.notification_starting : R.string.notification_running;
        if (!startForegroundNow(getString(text))) {
            stopSelf();
            return START_NOT_STICKY;
        }
        ensureStarted();
        return START_STICKY;
    }

    @Override
    public IBinder onBind(Intent intent) {
        return binder;
    }

    /** Registers the activity listener and delivers an already started app. */
    public void setListener(Listener value) {
        listener = value;
        App current = app;
        if (value != null && current != null) {
            value.onReady(current);
        }
    }

    /** Starts the Go server once, off the main thread. */
    private void ensureStarted() {
        if (app != null || !starting.compareAndSet(false, true)) {
            return;
        }
        new Thread(() -> {
            try {
                App started = Mobile.startVersioned(
                        getFilesDir().getAbsolutePath(),
                        TimeZone.getDefault().getID(),
                        TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000,
                        new AndroidNotifier(this),
                        new AndroidSecretCipher(),
                        BuildConfig.VERSION_NAME);
                synchronized (lifecycle) {
                    if (destroyed || stopping) {
                        started.stop();
                        if (stopping) {
                            stopSelf();
                        }
                        return;
                    }
                    app = started;
                }
                updateOngoing(getString(R.string.notification_running));
                Listener current = listener;
                if (current != null) {
                    current.onReady(started);
                }
            } catch (Exception error) {
                Listener current = listener;
                if (current != null) {
                    current.onFailed(error);
                }
                stopSelf();
            } finally {
                starting.set(false);
            }
        }, "maillens-start").start();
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

    /** Stops the Go server off the main thread and then stops the service. */
    private void stopAppAndSelf() {
        new Thread(() -> {
            App current;
            synchronized (lifecycle) {
                current = app;
                app = null;
            }
            if (current != null) {
                current.stop();
            }
            stopSelf();
        }, "maillens-stop").start();
    }

    /** Replaces the text of the ongoing notification. */
    private void updateOngoing(String text) {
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
        return new Notification.Builder(this, CHANNEL_BACKGROUND)
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(getString(R.string.notification_title))
                .setContentText(text)
                .setContentIntent(content)
                .setOngoing(true)
                .setCategory(Notification.CATEGORY_SERVICE)
                .addAction(R.drawable.ic_notification, getString(R.string.notification_stop), stopIntent)
                .build();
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
            listener = null;
            current = app;
            app = null;
        }
        if (current != null) {
            // Avoid blocking the main thread while a digest run is winding down.
            new Thread(current::stop, "maillens-destroy").start();
        }
        releaseWakeLock();
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }
}
