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
 * A user force-stop suppresses the broadcast until the app is opened again;
 * that rule belongs to Android and cannot be bypassed by the receiver.
 */
public final class BootReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null || !Intent.ACTION_BOOT_COMPLETED.equals(intent.getAction())) {
            return;
        }
        try {
            context.startForegroundService(new Intent(context, MailLensService.class));
        } catch (RuntimeException ignored) {
            // Battery saver or a vendor policy can still refuse the start. The
            // activity retries when the user opens MailLens; crashing a boot
            // receiver would only hide the reason.
        }
    }
}
