package com.fridmak.maillens;

import android.app.Notification;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;

import mobile.Notifier;

/**
 * Implements the Go notifier with Android system notifications.
 *
 * Go calls this from a background goroutine, so the class only touches
 * thread-safe framework APIs and keeps no mutable state.
 */
final class AndroidNotifier implements Notifier {
    /**
     * One notification slot: a newer batch replaces the previous notification
     * instead of stacking one entry per batch of a long check.
     */
    private static final int MAIL_ID = 100;

    private final Context context;
    private final NotificationManager manager;

    /** Creates a notifier bound to the application context. */
    AndroidNotifier(Context context) {
        this.context = context.getApplicationContext();
        this.manager = context.getSystemService(NotificationManager.class);
    }

    @Override
    public void notify(String title, String body, String url) {
        if (manager == null) {
            return;
        }
        try {
            int id = MAIL_ID;
            Intent open = new Intent(context, MainActivity.class)
                    .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
            if (url != null && !url.trim().isEmpty()) {
                open.setData(Uri.parse(url));
            }
            PendingIntent content = PendingIntent.getActivity(context, id, open,
                    PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
            Notification notification = new Notification.Builder(context, MailLensService.CHANNEL_MAIL)
                    .setSmallIcon(R.drawable.ic_notification)
                    .setContentTitle(title)
                    .setContentText(body)
                    .setStyle(new Notification.BigTextStyle().bigText(body))
                    .setAutoCancel(true)
                    .setContentIntent(content)
                    .setCategory(Notification.CATEGORY_EMAIL)
                    .build();
            manager.notify(id, notification);
        } catch (RuntimeException ignored) {
            // A missing permission or a vendor policy must not kill the run.
        }
    }
}
