package com.fridmak.maillens;

import android.app.Notification;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;

import java.util.concurrent.atomic.AtomicInteger;

import mobile.Notifier;

/**
 * Implements the Go notifier with Android system notifications.
 *
 * Go calls this from a background goroutine, so the class only touches
 * thread-safe framework APIs and keeps no mutable state besides an atomic
 * notification id.
 */
final class AndroidNotifier implements Notifier {
    private final Context context;
    private final NotificationManager manager;
    private final AtomicInteger nextId = new AtomicInteger(100);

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
            int id = nextId.incrementAndGet();
            Intent open = new Intent(context, MainActivity.class)
                    .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
            if (url != null && !url.trim().isEmpty()) {
                open.setData(Uri.parse(url));
            }
            PendingIntent content = PendingIntent.getActivity(context, id, open,
                    PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
            String text = body;
            if (text != null && text.startsWith("Открыть http")) {
                text = "Нажмите, чтобы открыть дайджест.";
            }
            Notification notification = new Notification.Builder(context, MailLensService.CHANNEL_MAIL)
                    .setSmallIcon(R.drawable.ic_notification)
                    .setContentTitle(title)
                    .setContentText(text)
                    .setStyle(new Notification.BigTextStyle().bigText(text))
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
