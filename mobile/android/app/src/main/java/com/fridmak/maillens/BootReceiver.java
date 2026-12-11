package com.fridmak.maillens;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/**
 * Starts the MailLens foreground service after the device boots.
 *
 * Android delivers {@link Intent#ACTION_BOOT_COMPLETED} only to apps that
 * declare the RECEIVE_BOOT_COMPLETED permission, and this broadcast is one of
 * the exemptions that allow a background foreground-service start. The
 * ongoing notification still explains that collection is active.
 *
 * An APK update kills the running service without a boot broadcast, so
 * {@link Intent#ACTION_PACKAGE_REPLACED} for this package restarts it the
 * same way; a sticky restart does not survive the update.
 *
 * A user force-stop suppresses the broadcasts until the app is opened again;
 * that rule belongs to Android and cannot be bypassed by the receiver.
 */
public final class BootReceiver extends BroadcastReceiver {
    /** Legacy quick-boot broadcast sent by some vendors instead of boot completed. */
    private static final String ACTION_QUICKBOOT_POWERON = "android.intent.action.QUICKBOOT_POWERON";

    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null) {
            return;
        }
        String action = intent.getAction();
        boolean boot = Intent.ACTION_BOOT_COMPLETED.equals(action)
                || ACTION_QUICKBOOT_POWERON.equals(action);
        boolean replaced = Intent.ACTION_PACKAGE_REPLACED.equals(action)
                && intent.getData() != null
                && context.getPackageName().equals(intent.getData().getSchemeSpecificPart());
        if (!boot && !replaced) {
            return;
        }
        try {
            context.startForegroundService(new Intent(context, MailLensService.class));
        } catch (RuntimeException ignored) {
            // Battery saver or a vendor policy can still refuse the start.
            // Persist the same flag the service path uses, so the next open
            // explains the suspended background instead of failing silently;
            // crashing a boot receiver would only hide the reason.
            context.getSharedPreferences(MailLensService.PREFS_NAME, Context.MODE_PRIVATE)
                    .edit()
                    .putBoolean(MailLensService.PREF_FOREGROUND_PENDING, true)
                    .apply();
        }
    }
}
